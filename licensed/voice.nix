# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# Voice assistant: a wake word heard on the device, the request answered by
# Home Assistant's Assist pipeline, the reply played on the device
# (docs/adr/0018).
#
# da-voice-agent (licensed/da-voice-agent/) records from PipeWire's default
# source, feeds da-wakeword (licensed/da-wakeword/), and speaks the Wyoming
# satellite protocol on a Unix socket only. The daemon tunnels that socket to
# Home Assistant over the device API (daemon/voice.go), so the microphone is
# out of reach without the device API token and the agent itself needs no
# network at all.
#
# Like the Sendspin player, the agent is a system service that no target wants:
# the daemon starts and stops it on behalf of Home Assistant's "Voice assistant"
# switch, and keeps the choice, which is off until someone switches it on. A
# microphone is never on because of a default.
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.dashboardAssistant.voice;

  da-wakeword = pkgs.callPackage ./da-wakeword/da-wakeword.nix { };
  da-voice-agent = pkgs.callPackage ./da-voice-agent/da-voice-agent.nix { };
  models = "${da-wakeword}/${da-wakeword.modelsDir}";
  pipewire = config.services.pipewire.package;

  # What the daemon offers Home Assistant, read from the manifests so it is
  # there while the agent is off: [{"id","phrase","languages"}], in the order
  # of `wakeWords`.
  wakeWordsJSON = pkgs.runCommand "da-voice-wake-words.json" { nativeBuildInputs = [ pkgs.jq ]; } ''
    for id in ${lib.escapeShellArgs cfg.wakeWords}; do
      jq --arg id "$id" '{id: $id, phrase: .wake_word, languages: (.trained_languages // [])}' ${models}/$id.json
    done | jq -s . > $out
  '';

  # The daemon's copy of the settings Home Assistant chose (daemon/voice.go),
  # read at every start. Missing until they are first changed; the agent then
  # falls back to the default wake word and sensitivity 0.
  settingsFile = "/var/lib/dashboard-assistant/voice.env";
in
{
  options.dashboardAssistant.voice = {
    enable = lib.mkOption {
      type = lib.types.bool;
      default = config.dashboardAssistant.sendspin.enable;
      defaultText = lib.literalExpression "config.dashboardAssistant.sendspin.enable";
      description = ''
        Ship the voice assistant: wake word detection on the device, requests
        answered by Home Assistant's Assist pipeline. Needs the audio stack
        (`dashboardAssistant.sendspin.enable`) and a microphone. On wherever the
        audio stack is (the boards-ship-voice check holds this): about 4 MiB on
        top of what the image already has, and a device that lacks it can only
        gain it by reflashing.

        This is the build-time switch: it decides whether the agent exists at
        all. Home Assistant's "Voice assistant" switch starts and stops it at
        runtime, and is off until someone switches it on.
      '';
    };

    wakeWords = lib.mkOption {
      type = lib.types.nonEmptyListOf (lib.types.enum da-wakeword.wakeWords);
      default = da-wakeword.wakeWords;
      description = "Wake words offered in Home Assistant, by model id.";
    };

    defaultWakeWord = lib.mkOption {
      type = lib.types.enum da-wakeword.wakeWords;
      default = "okay_nabu";
      description = "Wake word until one is picked in Home Assistant.";
    };

    agent = lib.mkOption {
      type = lib.types.package;
      default = da-voice-agent;
      internal = true;
      readOnly = true;
      description = "da-voice-agent, for the bar's voice button (modules/core/kiosk.nix).";
    };

    overlay = lib.mkOption {
      type = lib.types.package;
      default = pkgs.callPackage ./da-voice-overlay/da-voice-overlay.nix { };
      defaultText = lib.literalMD "`licensed/da-voice-overlay`";
      internal = true;
      readOnly = true;
      description = "da-voice-overlay, the avatar the kiosk session shows during a request (modules/core/kiosk.nix).";
    };

    extraArgs = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [ ];
      example = [ "--pre-roll=500ms" ];
      description = "Extra flags appended to the `da-voice-agent run` command line.";
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [
      {
        assertion = config.dashboardAssistant.sendspin.enable;
        message = "dashboardAssistant.voice.enable needs the audio stack, which comes with dashboardAssistant.sendspin.enable.";
      }
      {
        assertion = lib.elem cfg.defaultWakeWord cfg.wakeWords;
        message = "dashboardAssistant.voice.defaultWakeWord (${cfg.defaultWakeWord}) is not one of dashboardAssistant.voice.wakeWords.";
      }
    ];

    # Two sockets, two groups. The Wyoming socket is the microphone, so it is
    # 0660 voice:voice and only the daemon is in `voice`: it reaches Home
    # Assistant through the tunnel, behind the device API token. The control
    # socket (state, push-to-talk, settings) is 0660 voice:voice-control, for
    # the daemon and the kiosk user's Waybar module. The directory is 0751, so
    # both can reach a socket by name without listing it.
    users.groups.voice = { };
    users.groups.voice-control = { };
    users.users.voice = {
      isSystemUser = true;
      group = "voice";
      # pipewire for the microphone; voice-control to hand its socket over.
      extraGroups = [
        "pipewire"
        "voice-control"
      ];
      description = "Voice assistant";
    };
    users.users.dashboard-assistant.extraGroups = [
      "voice"
      "voice-control"
    ];
    users.users.kiosk.extraGroups = [ "voice-control" ];

    systemd.services.da-voice-agent = {
      description = "Dashboard Assistant voice assistant";
      # Not wantedBy anything: the daemon owns the on/off state and starts the
      # unit on boot when the persisted choice says on, as for sendspin-player.
      after = [ "pipewire.service" ];
      requires = [ "pipewire.service" ];

      # The system PipeWire's socket is /run/pipewire/pipewire-0; libpipewire
      # looks for it under XDG_RUNTIME_DIR.
      environment.XDG_RUNTIME_DIR = "/run/pipewire";

      serviceConfig = {
        ExecStart = lib.escapeShellArgs (
          [
            (lib.getExe da-voice-agent)
            "run"
            "--models-dir=${models}"
            "--wake-words=${lib.concatStringsSep "," cfg.wakeWords}"
            "--default-wake-word=${cfg.defaultWakeWord}"
            "--da-wakeword=${lib.getExe da-wakeword}"
            "--pw-record=${pipewire}/bin/pw-record"
            "--pw-play=${pipewire}/bin/pw-play"
            "--socket=/run/da-voice/wyoming.sock"
            "--control=/run/da-voice/control.sock"
            "--control-group=voice-control"
          ]
          ++ cfg.extraArgs
        );
        # DA_VOICE_WAKE_WORD and DA_VOICE_SENSITIVITY. Read by systemd before
        # the sandbox below applies, so the agent needs no access to the
        # daemon's state directory.
        EnvironmentFile = "-${settingsFile}";
        User = "voice";
        Group = "voice";
        Restart = "on-failure";
        RestartSec = 5;

        RuntimeDirectory = "da-voice";
        RuntimeDirectoryMode = "0751";
        UMask = "0007";

        # da-wakeword's tensor arena is ~20 KB and the agent buffers a few
        # seconds of audio, so this is far above need: a leak takes the agent,
        # not the kiosk's Chromium, and Restart=on-failure brings it back.
        MemoryAccounting = true;
        MemoryMax = "128M";
        LogRateLimitIntervalSec = 30;
        LogRateLimitBurst = 100;

        # The Sendspin player's hardening, with no network at all: PipeWire
        # and the agent's own sockets are Unix sockets.
        PrivateNetwork = true;
        RestrictAddressFamilies = [ "AF_UNIX" ];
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

    # Tell the daemon the app exists (it exposes the voice entities to Home
    # Assistant only then) and what it offers.
    systemd.services.dashboard-assistant-daemon.environment = {
      DASHBOARD_ASSISTANT_VOICE = "1";
      DASHBOARD_ASSISTANT_VOICE_WAKE_WORDS = "${wakeWordsJSON}";
      DASHBOARD_ASSISTANT_VOICE_DEFAULT_WAKE_WORD = cfg.defaultWakeWord;
    };

    # The daemon starts and stops the agent over systemd's D-Bus API: this one
    # unit, this one user, as for sendspin-player.
    security.polkit.extraConfig = ''
      polkit.addRule(function(action, subject) {
        if (subject.user == "dashboard-assistant") {
          if (action.id == "org.freedesktop.systemd1.manage-units") {
            if (action.lookup("unit") == "da-voice-agent.service") return polkit.Result.YES;
          }
        }
      });
    '';
  };
}
