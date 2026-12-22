# The dev VM as a device that calls out, with no Home Assistant and no license: its own
# Asterisk is the registrar, and a unit of its own runs the intercom agent with
# a fixed account. The daemon stops da-intercom.service while nothing is set up
# or licensed, so this is a second unit with the same sandbox. Imported by
# modules/vm.nix, so only `just vm` and `just vm-lan` have it, never an image.
#
# Asterisk's extensions:
#   600  echo: what you say comes back
#   601  a 1 kHz tone
#   602  rings for 5 seconds, then echo: to see "Calling…"
#   700  hangs up, then rings the device as the door station "Haustür" <100>
#        3 seconds later (door code 1234)
{
  config,
  lib,
  pkgs,
  ...
}:
let
  agent = config.systemd.services.da-intercom;
  # Outside the dialplan: Asterisk reads a ";" there as a comment.
  ringBack = pkgs.writeShellScript "dev-ring-back" ''
    ${pkgs.coreutils}/bin/sleep 3
    ${pkgs.asterisk}/bin/asterisk -rx 'channel originate Local/ring@door-out application Echo'
  '';
in
{
  services.asterisk = {
    enable = true;
    confFiles = {
      "pjsip.conf" = ''
        [udp]
        type=transport
        protocol=udp
        bind=192.168.250.1:5070

        [dashboard-vm]
        type=endpoint
        context=from-device
        disallow=all
        allow=g722,ulaw,alaw
        auth=dashboard-vm
        aors=dashboard-vm
        dtmf_mode=rfc4733
        direct_media=no

        [dashboard-vm]
        type=auth
        auth_type=userpass
        username=dashboard-vm
        password=dev

        [dashboard-vm]
        type=aor
        max_contacts=1
        remove_existing=yes
      '';
      # baresip has 10000-10099.
      "rtp.conf" = ''
        [general]
        rtpstart=20000
        rtpend=20100
      '';
      "extensions.conf" = ''
        [from-device]
        exten => 600,1,Answer()
         same => n,Echo()
        exten => 601,1,Answer()
         same => n,Milliwatt()
        exten => 602,1,Ringing()
         same => n,Wait(5)
         same => n,Answer()
         same => n,Echo()
        exten => 700,1,System(${ringBack} &)
         same => n,Hangup()
        [door-out]
        exten => ring,1,Set(CALLERID(all)="Haustür" <100>)
         same => n,Dial(PJSIP/dashboard-vm,60)
      '';
      "modules.conf" = ''
        [modules]
        autoload=yes
        noload=chan_sip.so
      '';
    };
  };

  # baresip will not place a call to a loopback registrar ("ua: no laddr for
  # 127.0.0.1"): it wants an interface address for the call's media. A dummy
  # interface stands in for the LAN, in both `just vm` and `just vm-lan`.
  systemd.services.dev-sip-net = {
    wantedBy = [ "multi-user.target" ];
    before = [ "asterisk.service" ];
    requiredBy = [ "asterisk.service" ];
    path = [ pkgs.iproute2 ];
    serviceConfig = {
      Type = "oneshot";
      RemainAfterExit = true;
    };
    script = ''
      ip link add dev-sip0 type dummy 2>/dev/null || true
      ip addr replace 192.168.250.1/24 dev dev-sip0
      ip link set dev-sip0 up
    '';
  };

  # The quick-dial list the dialer shows, seeded while there is none: the
  # daemon keeps it once the user edits it.
  systemd.services.dev-quick-dial = {
    wantedBy = [ "multi-user.target" ];
    path = [ pkgs.coreutils ];
    serviceConfig = {
      Type = "oneshot";
      RemainAfterExit = true;
    };
    script = ''
      f=/var/lib/dashboard-assistant/quick-dial.json
      if [ ! -e "$f" ]; then
        install -d -m 0755 /var/lib/dashboard-assistant
        cat > "$f" <<'EOF'
      [
        {"name": "Echo test", "number": "600"},
        {"name": "Rings, then echo", "number": "602"},
        {"name": "Door rings back", "number": "700"}
      ]
      EOF
        chown dashboard-assistant:intercom-control "$f"
        chmod 0640 "$f"
      fi
    '';
  };

  systemd.services.da-intercom-dev = {
    description = "Dashboard Assistant intercom, dev VM account";
    wantedBy = [ "multi-user.target" ];
    after = agent.after ++ [
      "asterisk.service"
      "dev-sip-net.service"
    ];
    inherit (agent) requires wants;
    environment = {
      inherit (agent.environment) XDG_RUNTIME_DIR DA_INTERCOM_DECODER;
      DA_INTERCOM_REGISTRAR = "192.168.250.1:5070";
      DA_INTERCOM_USERNAME = "dashboard-vm";
      DA_INTERCOM_PASSWORD = "dev";
      DA_INTERCOM_DOOR_STATION = "100";
      DA_INTERCOM_DOOR_CODE = "1234";
    };
    serviceConfig = builtins.removeAttrs agent.serviceConfig [ "EnvironmentFile" ];
  };
}
