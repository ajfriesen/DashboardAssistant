# VM test for the intercom (licensed/intercom.nix, daemon/intercom.go,
# docs/adr/0023): switched on and set up from Home Assistant, the device
# registers with its registrar, a door station rings it, and Home Assistant
# answers, opens the door and hangs up.
#
# `door` is Asterisk, as registrar and door station at once, as a Fritz!Box
# with a door station behind it would be: the device registers with it, and
# its dialplan rings the device as "Haustür", reads the door code as DTMF once
# answered, and writes what it read to /tmp/door-code. It rings as "Garage"
# too, someone else on the same registrar, whose call the device answers but
# never sends the door code to. `stranger` is anyone
# else on the LAN ringing the device directly (intercom/invite.py), which the
# device must refuse.
#
# The device's speaker and microphone are a PipeWire loopback, as in voice.nix,
# so the echo canceller has real devices to follow and the test can check that
# it never becomes the default or shows up in Home Assistant's lists.
#
# Also checked here, without booting anything: an image built without the
# intercom has no agent, no polkit rule, no open SIP port and no ctrl_tcp
# fence (`withoutIntercom` is the shipped x86 configuration with
# dashboardAssistant.intercom.enable = false).
#
# greetd stays off, as in first-boot.nix.
{
  pkgs,
  version,
  withoutIntercom,
  ...
}:
let
  inherit (pkgs) lib;

  # The bar configs each configuration ships: labelled, labelled-de, compact.
  count = lib.length (lib.attrNames withoutIntercom.dashboardAssistant.kiosk.waybarConfigs);

  # How many streams record for a call: baresip's capture stream is the only
  # one with the Communication role.
  capturing = pkgs.writeText "capturing.jq" ''
    [.[] | select(.type == "PipeWire:Interface:Node") | .info.props
      | select(.["media.class"] == "Stream/Input/Audio" and .["media.role"] == "Communication")]
    | length
  '';
in
assert lib.assertMsg (
  !withoutIntercom.systemd.services ? da-intercom
) "an image without the intercom has a da-intercom unit";
assert lib.assertMsg (
  !lib.hasInfix "da-intercom" withoutIntercom.security.polkit.extraConfig
) "an image without the intercom has a polkit rule for da-intercom";
assert lib.assertMsg (
  !withoutIntercom.systemd.services.dashboard-assistant-daemon.environment
    ? DASHBOARD_ASSISTANT_INTERCOM
) "an image without the intercom tells the daemon it has one";
assert lib.assertMsg (
  !lib.elem 5060 withoutIntercom.networking.firewall.allowedUDPPorts
) "an image without the intercom opens the SIP port";
pkgs.testers.runNixOSTest {
  name = "intercom";

  node.specialArgs = {
    inherit version;
    impermanence = null;
  };

  nodes.door = {
    # A local H.264 RTSP door camera, independent of the SIP audio call.
    systemd.services.camera = {
      wantedBy = [ "multi-user.target" ];
      serviceConfig.ExecStart = "${pkgs.mediamtx}/bin/mediamtx ${pkgs.writeText "door.yml" ''
        paths:
          front: {}
      ''}";
    };
    systemd.services.publish = {
      wantedBy = [ "multi-user.target" ];
      after = [ "camera.service" ];
      serviceConfig = {
        Restart = "always";
        ExecStart = "${pkgs.ffmpeg}/bin/ffmpeg -re -f lavfi -i color=red:size=320x180:rate=5 -c:v libx264 -threads 1 -g 5 -tune zerolatency -f rtsp -rtsp_transport tcp rtsp://127.0.0.1:8554/front";
      };
    };
    networking.firewall.enable = false;
    services.asterisk = {
      enable = true;
      confFiles = {
        "pjsip.conf" = ''
          [udp]
          type=transport
          protocol=udp
          bind=0.0.0.0:5060

          [dashboard-kitchen]
          type=endpoint
          context=from-device
          disallow=all
          allow=g722,ulaw,alaw
          auth=dashboard-kitchen
          aors=dashboard-kitchen
          dtmf_mode=rfc4733

          [dashboard-kitchen]
          type=auth
          auth_type=userpass
          username=dashboard-kitchen
          password=s3cret!

          [dashboard-kitchen]
          type=aor
          max_contacts=1
        '';
        "extensions.conf" = ''
          [door-out]
          exten => ring,1,Set(CALLERID(all)="Haustür" <100>)
           same => n,Dial(PJSIP/dashboard-kitchen,60)
          [door-in]
          exten => listen,1,Answer()
           same => n,Read(code,,4,,,30)
           same => n,System(echo "''${code}" > /tmp/door-code)
           same => n,Wait(60)
          ; Someone else on the same registrar: a phone in the garage.
          [other-out]
          exten => ring,1,Set(CALLERID(all)="Garage" <200>)
           same => n,Dial(PJSIP/dashboard-kitchen,60)
          [other-in]
          exten => listen,1,Answer()
           same => n,Read(code,,4,,,30)
           same => n,System(echo "''${code}" > /tmp/other-code)
           same => n,Wait(60)
          [from-device]
          ; One that answers, and one that rings until the caller gives up.
          exten => 600,1,Answer()
           same => n,Wait(60)
          exten => 601,1,Ringing()
           same => n,Wait(30)
        '';
        "modules.conf" = ''
          [modules]
          autoload=yes
          noload=chan_sip.so
        '';
      };
    };
  };

  nodes.stranger = {
    environment.systemPackages = [ pkgs.python3 ];
  };

  nodes.device =
    { config, lib, ... }:
    {
      imports = [ ../modules/core/default.nix ];

      # The bars as the kiosk session would start them, and the same bars of
      # an image without the intercom, to read the Call button from.
      environment.etc =
        lib.concatMapAttrs
          (name: bar: {
            "intercom-test/bar-${name}.json".source = bar;
          })
          config.dashboardAssistant.kiosk.waybarConfigs
        // lib.concatMapAttrs (name: bar: {
          "intercom-test/without-${name}.json".source = bar;
        }) withoutIntercom.dashboardAssistant.kiosk.waybarConfigs;

      dashboardAssistant.intercom.enable = true;
      # A stand-in license server (license/license-server.py) and its test-only keys.
      dashboardAssistant.license = {
        server = "http://127.0.0.1:8099/v1/check";
        publicKeys = {
          ed25519 = lib.fileContents ./license/license-test-ed25519.pub;
          mldsa65 = lib.fileContents ./license/license-test-mldsa65.pub;
        };
      };
      systemd.services.fake-license-server = {
        wantedBy = [ "multi-user.target" ];
        serviceConfig.ExecStart = lib.escapeShellArgs [
          "${pkgs.python3}/bin/python3"
          "-I"
          "${./license/license-server.py}"
          "8099"
          "${pkgs.openssl}/bin/openssl"
          "${./license/license-test-ed25519.pem}"
          "${./license/license-test-mldsa65.pem}"
        ];
      };
      systemd.services.greetd.enable = lib.mkForce false;
      virtualisation.memorySize = 2048;

      services.pipewire.extraConfig.pipewire."90-test-audio" = {
        "context.modules" = [
          {
            name = "libpipewire-module-loopback";
            args = {
              "audio.position" = [ "MONO" ];
              "capture.props" = {
                "node.name" = "test-speaker";
                "media.class" = "Audio/Sink";
              };
              "playback.props" = {
                "node.name" = "test-microphone";
                "media.class" = "Audio/Source";
              };
            };
          }
        ];
      };
    };

  testScript = ''
    import json

    start_all()
    device.wait_for_unit("dashboard-assistant-daemon.service")
    token = device.wait_until_succeeds("cat /var/lib/dashboard-assistant/api-token").strip()
    door.wait_for_unit("asterisk.service")
    # The registrar by address: baresip looks a host name up in DNS (NAPTR, SRV,
    # then A) and the test network has no DNS server, so a call to a name
    # waits for those lookups to time out.
    door_ip = door.succeed("ip -4 -o addr show eth1 | awk '{print $4}' | cut -d/ -f1").strip()

    with subtest("the bar has a Call button on an intercom build and none without"):
        device.succeed("ls /etc/intercom-test/bar-*.json | wc -l | grep -qx ${toString count}")
        device.succeed("ls /etc/intercom-test/without-*.json | wc -l | grep -qx ${toString count}")
        for name in [${lib.concatMapStringsSep ", " (n: ''"${n}"'') (lib.attrNames withoutIntercom.dashboardAssistant.kiosk.waybarConfigs)}]:
            device.succeed(f"grep -q custom/call /etc/intercom-test/bar-{name}.json")
        device.fail("grep -l custom/call /etc/intercom-test/without-*.json")

    def state():
        return json.loads(device.succeed(
            f"curl -fsSk -H 'Authorization: Bearer {token}' https://localhost:8443/api/ha/state"
        ))

    def post(path, body, tls=True):
        url = f"https://localhost:8443{path}" if tls else f"http://localhost:8081{path}"
        out = device.succeed(
            f"curl -sSk -w '\\n%{{http_code}}' -H 'Authorization: Bearer {token}' "
            f"-H 'Content-Type: application/json' -d '{json.dumps(body)}' {url}"
        )
        body, code = out.rsplit("\n", 1)
        return code, body

    def intercom(body):
        code, out = post("/api/ha/intercom", body)
        assert code == "200", (code, out)
        return json.loads(out)["intercom"]

    def call(action):
        code, out = post("/api/ha/intercom/call", {"action": action})
        assert code == "200", (action, code, out)
        return json.loads(out)["intercom"]

    def capturing():
        return int(device.succeed("XDG_RUNTIME_DIR=/run/pipewire pw-dump | ${lib.getExe pkgs.jq} -f ${capturing}"))

    def wait_state(want, timeout=60):
        def ok(_):
            ic = state()["intercom"]
            return ic["state"] == want
        retry(ok, timeout_seconds=timeout)
        return state()["intercom"]

    def agent(cmd):
        # One line over the control socket, as root: the agent's reply.
        return device.succeed(
            "${pkgs.python3}/bin/python3 -c '"
            "import socket,sys; s=socket.socket(socket.AF_UNIX); s.settimeout(10); "
            's.connect("/run/da-intercom/control.sock"); s.sendall(sys.argv[1].encode()+bytes([10])); '
            'print(s.makefile("rb").readline().decode().strip())'
            f"' {json.dumps(cmd)}"
        ).strip()

    def agent_state():
        return json.loads(agent("state"))

    def wait_agent(want, timeout=30):
        retry(lambda _: agent_state()["state"] == want, timeout_seconds=timeout)
        return agent_state()

    with subtest("the intercom is off until Home Assistant switches it on"):
        device.sleep(5)
        device.fail("systemctl is-active da-intercom.service")
        ic = state()["intercom"]
        assert ic["on"] is False and ic["state"] == "off" and ic["rings"] == 0, ic

    with subtest("it is only set over TLS"):
        code, _ = post("/api/ha/intercom", {"on": True}, tls=False)
        assert code == "403", code
        code, _ = post("/api/ha/intercom/call", {"action": "answer"}, tls=False)
        assert code == "403", code

    with subtest("it cannot be switched on without a license"):
        code, out = post("/api/ha/intercom", {"on": True})
        assert code == "403", (code, out)
        device.fail("systemctl is-active da-intercom.service")
        device.wait_for_unit("fake-license-server.service")
        asked = device.succeed("journalctl -u fake-license-server.service -o cat | grep -c device || true").strip()
        assert asked == "0", f"the license server was asked {asked} times before a key was set"

    with subtest("Home Assistant sets a license key, and the license server is asked"):
        code, out = post("/api/ha/license", {"key": "DA-NOPE"})
        assert code == "400" and "unknown license key" in out, (code, out)
        code, out = post("/api/ha/license", {"key": "DA-TEST"})
        assert code == "200", (code, out)
        lic = json.loads(out)["license"]
        assert lic["key_set"] is True and lic["licensed"] is True, lic
        assert "DA-TEST" not in out, "the snapshot shows the whole key"
        machine_id = device.succeed("cat /etc/machine-id").strip()
        asked = device.succeed("journalctl -u fake-license-server.service -o cat")
        assert machine_id not in asked, "the license server was sent the machine-id"

    with subtest("Home Assistant sets the account, and the device registers"):
        ic = intercom({
            "registrar": door_ip,
            "username": "dashboard-kitchen",
            "password": "s3cret!",
            "door_code": "1234",
            "door_station": "100",
            "camera": "rtsp://door:8554/front",
            "on": True,
        })
        assert ic["on"] is True and ic["door_code_set"] is True and ic["door_station"] == "100", ic
        device.wait_for_unit("da-intercom.service")
        ic = wait_state("idle", timeout=120)
        door.succeed("asterisk -rx 'pjsip show contacts' | grep -q dashboard-kitchen")

    with subtest("the password and the door code stay on the device"):
        snapshot = device.succeed(
            f"curl -fsSk -H 'Authorization: Bearer {token}' https://localhost:8443/api/ha/state"
        )
        assert "rtsp://" not in snapshot
        assert "s3cret!" not in snapshot, "the password is in the snapshot"
        # The door code is digits, which the rest of the snapshot is full of
        # (the host name ends in 123456): only the intercom section could leak it.
        section = json.dumps(json.loads(snapshot)["intercom"])
        assert "1234" not in section, f"the door code is in the snapshot: {section}"
        for f in ["intercom.json", "intercom.env"]:
            mode = device.succeed(f"stat -c '%a %U' /var/lib/dashboard-assistant/{f}").strip()
            assert mode == "600 dashboard-assistant", f"{f} is {mode}"

    with subtest("only the daemon and the kiosk reach the agent, and only the agent reaches baresip"):
        mode = device.succeed("stat -c '%a %U:%G' /run/da-intercom/control.sock").strip()
        assert mode == "660 intercom:intercom-control", f"control.sock is {mode}"
        device.succeed("runuser -u dashboard-assistant -- test -w /run/da-intercom/control.sock")
        device.succeed("runuser -u kiosk -- test -w /run/da-intercom/control.sock")
        device.fail("runuser -u nobody -- test -w /run/da-intercom/control.sock")
        device.fail("runuser -u nobody -- ls /run/da-intercom/baresip")
        connect = "${pkgs.python3}/bin/python3 -c 'import socket; socket.create_connection((\"127.0.0.1\", 4444), timeout=3)'"
        device.fail(connect)
        device.fail(f"runuser -u dashboard-assistant -- {connect}")
        device.fail(f"runuser -u kiosk -- {connect}")

    with subtest("the agent is kept to the LAN"):
        # systemd keeps these in a hash set, so the order changes from boot to boot.
        deny = sorted(device.succeed("systemctl show -P IPAddressDeny da-intercom.service").split())
        assert deny in [["0.0.0.0/0", "::/0"], ["any"]], deny
        allow = device.succeed("systemctl show -P IPAddressAllow da-intercom.service").split()
        assert "192.168.0.0/16" in allow and "0.0.0.0/0" not in allow, allow

    with subtest("the echo canceller is neither a default device nor in Home Assistant's lists"):
        def audio_listed(_):
            a = state().get("audio")
            return a is not None and a["output"]["current"] != ""
        retry(audio_listed, timeout_seconds=30)
        audio = state()["audio"]
        assert audio["output"]["current"] == "test-speaker", audio
        assert audio["input"]["current"] == "test-microphone", audio
        names = [d["name"] for side in ["output", "input"] for d in audio[side]["options"]]
        assert not any(n.startswith("intercom-aec") for n in names), names

    with subtest("the door station rings the device"):
        door.succeed("asterisk -rx 'channel originate Local/ring@door-out extension listen@door-in'")
        ic = wait_state("ringing", timeout=30)
        assert ic["caller"] == "Haustür" and ic["number"] == "100" and ic["ring"] is True, ic
        assert ic["rings"] == 1 and ic["calls"] == 0, ic

    def preview():
        # Read exactly one RGB frame, the same request as the overlay.
        return device.succeed(
            "runuser -u kiosk -- ${pkgs.python3}/bin/python3 -c '"
            "import socket; s=socket.socket(socket.AF_UNIX); s.settimeout(12); "
            's.connect("/run/da-intercom/control.sock"); s.sendall(b"video\\n"); '
            'frame=s.makefile("rb").read(640*360*3); print(len(frame), list(frame[:3]))'
            "'"
        ).strip()

    with subtest("the camera sends a red frame before the door is answered"):
        frame = preview()
        assert frame.startswith("691200 [25"), frame

    with subtest("the microphone is closed while it rings"):
        device.sleep(2)
        assert capturing() == 0, "the device records while it rings"

    with subtest("Home Assistant answers and opens the door"):
        ic = call("answer")
        ic = wait_state("in_call", timeout=15)
        assert ic["caller"] == "Haustür", ic
        retry(lambda _: capturing() == 1, timeout_seconds=10)
        call("door")
        door.wait_until_succeeds("test -s /tmp/door-code", timeout=30)
        code = door.succeed("cat /tmp/door-code").strip()
        assert code == "1234", f"the door read {code!r}"

    with subtest("Home Assistant hangs up"):
        call("hangup")
        ic = wait_state("idle", timeout=15)
        assert ic["caller"] == "" and ic["rings"] == 1, ic
        retry(lambda _: capturing() == 0, timeout_seconds=10)
        code, out = post("/api/ha/intercom/call", {"action": "door"})
        assert code == "409", (code, out)

    with subtest("a call from anyone else is a call, and the door code never goes to it"):
        door.succeed("asterisk -rx 'channel originate Local/ring@other-out extension listen@other-in'")
        ic = wait_state("ringing", timeout=30)
        assert ic["caller"] == "Garage" and ic["number"] == "200" and ic["ring"] is False, ic
        assert ic["rings"] == 1 and ic["calls"] == 1, ic
        assert preview() == "0 []", "a phone call got the door camera"
        call("answer")
        wait_state("in_call", timeout=15)
        code, out = post("/api/ha/intercom/call", {"action": "door"})
        assert code == "409" and "not from the door station" in out, (code, out)
        # The other end listens for 30 s; whatever it heard, it writes down
        # when the call ends.
        call("hangup")
        wait_state("idle", timeout=15)
        door.sleep(2)
        heard = door.succeed("cat /tmp/other-code 2>/dev/null || true").strip()
        assert heard == "", f"the door code went to a call from someone else: {heard!r}"

    with subtest("an outgoing call rings, then talks"):
        before = state()["intercom"]
        assert agent("dial 601") == "ok"
        line = wait_agent("calling")
        assert line["outgoing"] is True, line
        ic = wait_state("in_call", timeout=15)
        assert ic["caller"] == "" and ic["number"] == "", ic
        assert ic["rings"] == before["rings"] and ic["calls"] == before["calls"], (before, ic)
        door.succeed("rm -f /tmp/door-code")
        code, out = post("/api/ha/intercom/call", {"action": "door"})
        assert code == "409", (code, out)
        door.fail("test -e /tmp/door-code")
        call("hangup")
        wait_agent("idle", timeout=15)
        ic = wait_state("idle", timeout=15)
        assert ic["rings"] == before["rings"] and ic["calls"] == before["calls"], ic

    with subtest("an answered outgoing call"):
        assert agent("dial 600") == "ok"
        line = wait_agent("in_call", timeout=30)
        assert line["outgoing"] is True, line
        door.succeed("asterisk -rx 'core show channels' | grep -q dashboard-kitchen")
        retry(lambda _: capturing() == 1, timeout_seconds=10)
        assert agent("hangup") == "ok"
        wait_agent("idle", timeout=15)
        retry(lambda _: capturing() == 0, timeout_seconds=10)

    with subtest("dial refuses what is not a number"):
        assert agent("dial sip:600@door").startswith("error"), "a SIP address was dialled"
        assert agent("dial 600;x").startswith("error")
        assert agent_state()["state"] == "idle"

    with subtest("quick dial from Home Assistant"):
        entries = [{"name": "Garage", "number": "600"}, {"name": "Door", "number": "100"}]
        ic = intercom({"quick_dial": entries})
        assert ic["quick_dial"] == entries, ic
        assert state()["intercom"]["quick_dial"] == entries
        mode = device.succeed("stat -c '%a %G' /var/lib/dashboard-assistant/quick-dial.json").strip()
        assert mode == "640 intercom-control", mode
        shown = device.succeed("runuser -u kiosk -- cat /var/lib/dashboard-assistant/quick-dial.json")
        assert json.loads(shown) == entries, shown
        too_many = [{"name": f"n{i}", "number": "600"} for i in range(21)]
        code, out = post("/api/ha/intercom", {"quick_dial": too_many})
        assert code == "400", (code, out)
        assert state()["intercom"]["quick_dial"] == entries
        code, _ = post("/api/ha/intercom", {"quick_dial": entries}, tls=False)
        assert code == "403", code

    with subtest("nobody but the registrar can ring the device"):
        # By address: the device names itself (modules/core), not after its node.
        ip = device.succeed("ip -4 -o addr show eth1 | awk '{print $4}' | cut -d/ -f1").strip()
        out = stranger.succeed(f"python3 -I ${./intercom/invite.py} {ip} dashboard-kitchen").strip()
        assert out == "SIP/2.0 403 Forbidden", out
        ic = state()["intercom"]
        assert ic["state"] == "idle" and ic["rings"] == 1, ic

    with subtest("switching off stops the agent, and the account stays"):
        ic = intercom({"on": False})
        assert ic["state"] == "off" and ic["registrar"] == door_ip, ic
        device.wait_until_fails("systemctl is-active da-intercom.service")

    with subtest("the agent never restarted"):
        restarts = device.succeed("systemctl show -P NRestarts da-intercom.service").strip()
        assert restarts == "0", f"the agent restarted {restarts} times"
  '';
}
