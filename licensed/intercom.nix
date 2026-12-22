# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# Intercom: the device is the indoor station of a SIP door intercom
# (docs/adr/0023). A door station rings, the screen wakes, and whoever is at
# the device answers, talks and opens the door.
#
# da-intercom-agent (licensed/da-intercom-agent/) runs baresip as its child and
# drives it over ctrl_tcp on loopback. baresip registers with the home's
# registrar (usually the Fritz!Box) and plays and records through the echo
# canceller's PipeWire nodes below. The daemon serves the switch, the account
# and the call actions to Home Assistant (daemon/intercom.go) and starts and
# stops the agent; the ring overlay (licensed/da-intercom-overlay/) shows the
# call on the screen.
#
# The agent holds the network and the microphone, which no other process does.
# So it is fenced in: LAN addresses only, calls only through its registrar,
# never answered by itself, the microphone open only during a call, and its
# ctrl_tcp port out of reach of every other user.
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.dashboardAssistant.intercom;

  camera = pkgs.runCommandCC "da-door-camera" {
    nativeBuildInputs = [ pkgs.pkg-config ];
    buildInputs = [ pkgs.ffmpeg ];
  } ''
    mkdir -p "$out/bin"
    $CC -O2 -Wall -Werror ${./door-camera.c} -o "$out/bin/da-door-camera" \
      $(pkg-config --cflags --libs libavformat libavcodec libavutil libswscale)
  '';

  baresip = pkgs.callPackage ./da-intercom-agent/baresip.nix {
    pipewire = config.services.pipewire.package;
  };
  da-intercom-agent = pkgs.callPackage ./da-intercom-agent/da-intercom-agent.nix { };

  # The daemon's copy of the account Home Assistant set (daemon/intercom.go),
  # 0600: it holds the SIP password. Missing until one is set, and the daemon
  # only starts the agent once it is.
  settingsFile = "/var/lib/dashboard-assistant/intercom.env";

  # Where baresip's ctrl_tcp listens. Loopback TCP is open to every local
  # user, and ctrl_tcp takes whoever connects last, so the firewall rejects
  # every connection to it that is not the agent's own user's.
  ctrlPort = 4444;
  ctrlRule = "OUTPUT -o lo -p tcp --dport ${toString ctrlPort} -m owner ! --uid-owner intercom -j REJECT";

  # baresip's SIP port and its RTP ports (licensed/da-intercom-agent/baresip.go).
  sipPort = 5060;
  rtpPorts = {
    from = 10000;
    to = 10099;
  };
in
{
  options.dashboardAssistant.intercom = {
    enable = lib.mkOption {
      type = lib.types.bool;
      default = config.dashboardAssistant.sendspin.enable;
      defaultText = lib.literalExpression "config.dashboardAssistant.sendspin.enable";
      description = ''
        Ship the intercom: the device answers a SIP door station through the
        home's registrar. Needs the audio stack
        (`dashboardAssistant.sendspin.enable`), a speaker and a microphone. On
        wherever the audio stack is (the boards-ship-intercom check holds
        this): about 9 MiB on top of what the image already has, and a device
        that lacks it can only gain it by reflashing.

        This is the build-time switch: it decides whether the agent exists at
        all. Home Assistant's "Intercom" switch starts and stops it at runtime,
        and is off until someone switches it on.
      '';
    };

    baresip = lib.mkOption {
      type = lib.types.package;
      default = baresip;
      defaultText = lib.literalMD "baresip with only the intercom's modules";
      internal = true;
      readOnly = true;
      description = "The baresip the agent runs, for the boards-ship-intercom check.";
    };

    agent = lib.mkOption {
      type = lib.types.package;
      default = da-intercom-agent;
      internal = true;
      readOnly = true;
      description = "da-intercom-agent.";
    };

    overlay = lib.mkOption {
      type = lib.types.package;
      default = pkgs.callPackage ./da-intercom-overlay/da-intercom-overlay.nix { };
      defaultText = lib.literalMD "`licensed/da-intercom-overlay`";
      internal = true;
      readOnly = true;
      description = "da-intercom-overlay, the ring screen the kiosk session shows (modules/core/kiosk.nix).";
    };

    dialer = lib.mkOption {
      type = lib.types.package;
      default = pkgs.callPackage ./da-dialer/da-dialer.nix { };
      defaultText = lib.literalMD "`licensed/da-dialer`";
      internal = true;
      readOnly = true;
      description = "da-dialer, the keypad the bar's Call button opens (modules/core/kiosk.nix).";
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [
      {
        assertion = config.dashboardAssistant.sendspin.enable;
        message = "dashboardAssistant.intercom.enable needs the audio stack, which comes with dashboardAssistant.sendspin.enable.";
      }
    ];

    # The control socket (answer, hang up, open the door, the state) is 0660
    # intercom:intercom-control, for the daemon and the kiosk user's ring
    # overlay. The directory is 0751, so both reach the socket by name without
    # listing it; baresip's configuration below it is the agent's alone.
    users.groups.intercom = { };
    users.groups.intercom-control = { };
    users.users.intercom = {
      isSystemUser = true;
      group = "intercom";
      # pipewire for the speaker and microphone; intercom-control to hand its
      # socket over.
      extraGroups = [
        "pipewire"
        "intercom-control"
      ];
      description = "Intercom";
    };
    users.users.dashboard-assistant.extraGroups = [ "intercom-control" ];
    users.users.kiosk.extraGroups = [ "intercom-control" ];

    # The echo canceller: the call plays to intercom-aec-sink and records from
    # intercom-aec-source, so WebRTC's canceller knows what to take out of the
    # microphone. Its capture and playback follow the default source and sink
    # (Home Assistant's "Audio input" and "Audio output"). Passive, so the
    # microphone stays suspended until a call records from the source.
    #
    # Priority -1, below any device (WirePlumber ranks an unset priority as
    # 0), so it never picks the canceller's own nodes as the default source or
    # sink over a real one: 0 tied with a device that sets none, and the newer
    # node won. Marked so the audio agent (modules/core/audio.nix) leaves them
    # out of Home Assistant's lists.
    services.pipewire.extraConfig.pipewire."60-intercom-aec" = {
      "context.modules" = [
        {
          name = "libpipewire-module-echo-cancel";
          args = {
            "library.name" = "aec/libspa-aec-webrtc";
            "capture.props" = {
              "node.name" = "intercom-aec-capture";
              "node.passive" = true;
            };
            "source.props" = {
              "node.name" = "intercom-aec-source";
              "node.description" = "Intercom microphone (echo cancelled)";
              "priority.session" = -1;
              "dashboard-assistant.hidden" = true;
            };
            "sink.props" = {
              "node.name" = "intercom-aec-sink";
              "node.description" = "Intercom speaker (echo cancelled)";
              "priority.session" = -1;
              "dashboard-assistant.hidden" = true;
            };
            "playback.props" = {
              "node.name" = "intercom-aec-playback";
              "node.passive" = true;
            };
          };
        }
      ];
    };

    # SIP and RTP from the registrar and the door station. The agent's
    # IPAddressAllow keeps it to the LAN whatever the firewall lets in.
    networking.firewall = {
      allowedUDPPorts = [ sipPort ];
      allowedUDPPortRanges = [ rtpPorts ];
      extraCommands = "iptables -A ${ctrlRule}";
      extraStopCommands = "iptables -D ${ctrlRule} 2>/dev/null || true";
    };

    systemd.services.da-intercom = {
      description = "Dashboard Assistant intercom";
      # Not wantedBy anything: the daemon owns the on/off state and starts the
      # unit on boot when the kept choice says on, as for da-voice-agent.
      after = [
        "pipewire.service"
        "network-online.target"
        "firewall.service"
      ];
      requires = [ "pipewire.service" ];
      wants = [ "network-online.target" ];

      # The system PipeWire's socket is /run/pipewire/pipewire-0; libpipewire
      # looks for it under XDG_RUNTIME_DIR.
      environment.XDG_RUNTIME_DIR = "/run/pipewire";
      environment.DA_INTERCOM_DECODER = "${camera}/bin/da-door-camera";

      serviceConfig = {
        ExecStart = lib.escapeShellArgs [
          (lib.getExe da-intercom-agent)
          "--baresip=${lib.getExe baresip}"
          "--modules=${baresip}/${baresip.modulesDir}"
          "--dir=/run/da-intercom/baresip"
          "--ctrl=127.0.0.1:${toString ctrlPort}"
          "--control=/run/da-intercom/control.sock"
          "--control-group=intercom-control"
        ];
        # DA_INTERCOM_REGISTRAR, _USERNAME, _PASSWORD, _DOOR_CODE and
        # _DOOR_STATION. Read by
        # systemd before the sandbox below applies, so the agent needs no
        # access to the daemon's state directory.
        EnvironmentFile = "-${settingsFile}";
        User = "intercom";
        Group = "intercom";
        Restart = "on-failure";
        RestartSec = 5;

        RuntimeDirectory = "da-intercom";
        RuntimeDirectoryMode = "0751";
        UMask = "0007";

        MemoryAccounting = true;
        MemoryMax = "128M";
        LogRateLimitIntervalSec = 30;
        LogRateLimitBurst = 100;

        # The LAN and nothing else: the registrar and the door station are on
        # it, as Home Assistant is (docs/adr/0002). IPv4 only, as baresip is
        # set up (net_af ipv4): a home's global IPv6 prefix cannot be named
        # here.
        IPAddressDeny = "any";
        IPAddressAllow = [
          "localhost"
          "link-local"
          "10.0.0.0/8"
          "172.16.0.0/12"
          "192.168.0.0/16"
        ];
        # netroam follows the network's addresses over netlink.
        RestrictAddressFamilies = [
          "AF_UNIX"
          "AF_INET"
          "AF_INET6"
          "AF_NETLINK"
        ];

        ProtectSystem = "strict";
        ProtectHome = true;
        PrivateTmp = true;
        PrivateDevices = true;
        NoNewPrivileges = true;
        CapabilityBoundingSet = "";
        RestrictSUIDSGID = true;
        ProtectProc = "invisible";
        ProtectKernelTunables = true;
        ProtectKernelModules = true;
        ProtectKernelLogs = true;
        ProtectControlGroups = true;
        ProtectClock = true;
        ProtectHostname = true;
        RestrictNamespaces = true;
        LockPersonality = true;
        MemoryDenyWriteExecute = true;
        RestrictRealtime = false; # audio scheduling
        SystemCallArchitectures = "native";
        SystemCallFilter = "@system-service";
      };
    };

    # Tell the daemon the app exists: it exposes the intercom to Home
    # Assistant only then.
    systemd.services.dashboard-assistant-daemon.environment.DASHBOARD_ASSISTANT_INTERCOM = "1";

    # The daemon starts and stops the agent over systemd's D-Bus API: this one
    # unit, this one user, as for da-voice-agent.
    security.polkit.extraConfig = ''
      polkit.addRule(function(action, subject) {
        if (subject.user == "dashboard-assistant") {
          if (action.id == "org.freedesktop.systemd1.manage-units") {
            if (action.lookup("unit") == "da-intercom.service") return polkit.Result.YES;
          }
        }
      });
    '';
  };
}
