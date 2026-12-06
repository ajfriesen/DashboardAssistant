# VM test for the voice assistant (licensed/voice.nix, daemon/voice.go,
# docs/adr/0018): switched on from Home Assistant, the wake word said into the
# device's microphone starts a request in the Wyoming tunnel, and nothing else
# does.
#
# The microphone is a PipeWire loopback: whatever plays into its sink half
# comes out of its source half, which is the only source and so the default
# one. A fake Home Assistant (voice/client.py) opens the daemon's tunnel on the
# TLS port, as the integration does, and prints what the agent sends. The clip is "Okay Nabu" from the same Piper
# voice tests/wakeword.nix uses.
#
# Also checked here, without booting anything: an image built without voice
# has no agent and no polkit rule for one (`withoutVoice` is the shipped x86
# configuration with dashboardAssistant.voice.enable = false).
#
# greetd stays off, as in first-boot.nix.
{
  pkgs,
  version,
  withoutVoice,
  ...
}:
let
  inherit (pkgs) lib;
  inherit (import ./wakeword/piper.nix { inherit pkgs; }) piper voice;

  # 16 kHz mono with 1.5 s of silence in front: a model only fires after it
  # has seen a second of audio.
  okayNabu =
    pkgs.runCommand "okay-nabu.wav"
      {
        nativeBuildInputs = [
          piper
          pkgs.sox
        ];
      }
      ''
        export HOME=$TMPDIR
        echo "Okay Nabu." | piper -m ${voice}/voice.onnx -s 0 --noise-scale 0 --noise-w-scale 0 -f clip.wav
        sox clip.wav -r 16000 -c 1 -b 16 $out pad 1.5 1
      '';

  client = "TOKEN_FILE=/var/lib/dashboard-assistant/api-token ${pkgs.python3}/bin/python3 -I ${./voice/client.py} https://localhost:8443";
in
assert lib.assertMsg (
  !withoutVoice.systemd.services ? da-voice-agent
) "an image without voice has a da-voice-agent unit";
assert lib.assertMsg (
  !lib.hasInfix "da-voice-agent" withoutVoice.security.polkit.extraConfig
) "an image without voice has a polkit rule for da-voice-agent";
assert lib.assertMsg (
  !withoutVoice.systemd.services.dashboard-assistant-daemon.environment ? DASHBOARD_ASSISTANT_VOICE
) "an image without voice tells the daemon it has one";
assert lib.assertMsg (lib.all (bar: !(lib.hasInfix "custom/voice" (builtins.readFile bar))) (
  lib.attrValues withoutVoice.dashboardAssistant.kiosk.waybarConfigs
)) "an image without voice has a voice button";
pkgs.testers.runNixOSTest {
  name = "voice";

  node.specialArgs = {
    inherit version;
    impermanence = null;
  };

  nodes.machine =
    { config, lib, ... }:
    {
      imports = [ ../modules/core/default.nix ];

      # The bars as the kiosk session would start them, to read the voice
      # button's commands from.
      environment.etc."voice-test/bar.json".source =
        config.dashboardAssistant.kiosk.waybarConfigs.labelled;
      environment.etc."voice-test/bar-compact.json".source =
        config.dashboardAssistant.kiosk.waybarConfigs.compact;

      dashboardAssistant.voice.enable = true;
      # A stand-in license server (voice/license-server.py) and its test-only keys.
      dashboardAssistant.license = {
        server = "http://127.0.0.1:8099/v1/check";
        publicKeys = {
          ed25519 = lib.fileContents ./voice/license-test-ed25519.pub;
          mldsa65 = lib.fileContents ./voice/license-test-mldsa65.pub;
        };
      };
      systemd.services.fake-license-server = {
        wantedBy = [ "multi-user.target" ];
        serviceConfig.ExecStart = lib.escapeShellArgs [
          "${pkgs.python3}/bin/python3"
          "-I"
          "${./voice/license-server.py}"
          "8099"
          "${pkgs.openssl}/bin/openssl"
          "${./voice/license-test-ed25519.pem}"
          "${./voice/license-test-mldsa65.pem}"
        ];
      };
      systemd.services.greetd.enable = lib.mkForce false;
      virtualisation.memorySize = 2048;
      environment.systemPackages = [ pkgs.iproute2 ];

      services.pipewire.extraConfig.pipewire."90-test-microphone" = {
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

    machine.start()
    machine.wait_for_unit("dashboard-assistant-daemon.service")
    # The unit is active before the daemon has written its token.
    token = machine.wait_until_succeeds("cat /var/lib/dashboard-assistant/api-token").strip()

    def voice(body=None):
        # Over TLS, as the integration sends it: the voice settings are refused
        # on the cleartext listener.
        cmd = f"curl -fsSk -H 'Authorization: Bearer {token}' https://localhost:8443/api/ha/"
        if body is None:
            cmd += "state"
        else:
            cmd += f"voice -X POST -H 'Content-Type: application/json' -d '{json.dumps(body)}'"
        return json.loads(machine.succeed(cmd))["voice"]

    def fake_ha(seconds):
        machine.succeed("rm -f /tmp/events; systemctl reset-failed fake-ha.service || true")
        machine.succeed(f"systemd-run --unit=fake-ha -p StandardOutput=file:/tmp/events sh -c '${client} {seconds}'")

    def fake_ha_ended(timeout):
        machine.wait_until_fails("systemctl is-active fake-ha.service", timeout=timeout)
        ok = machine.succeed("systemctl show -P Result fake-ha.service").strip() == "success"
        return ok, machine.succeed("cat /tmp/events").splitlines()

    with subtest("the voice assistant is off until Home Assistant switches it on"):
        machine.sleep(5)
        machine.fail("systemctl is-active da-voice-agent.service")
        v = voice()
        assert v["on"] is False and v["state"] == "off" and v["wake_word"] == "okay_nabu", v
        assert [w["id"] for w in v["wake_words"]] == ["okay_nabu", "hey_jarvis", "alexa"], v

    with subtest("the tunnel is refused while it is off"):
        out = machine.fail("${client} 1")
        assert "503" in out, out

    with subtest("voice cannot be switched on over the cleartext listener"):
        code = machine.succeed(
            f"curl -s -o /dev/null -w '%{{http_code}}' -H 'Authorization: Bearer {token}' "
            "-H 'Content-Type: application/json' -d '{\"on\": true}' http://localhost:8081/api/ha/voice"
        ).strip()
        assert code == "403", f"cleartext POST = {code}"
        assert voice()["on"] is False

    def license(key):
        return machine.succeed(
            f"curl -sSk -w '\\n%{{http_code}}' -H 'Authorization: Bearer {token}' "
            f"-H 'Content-Type: application/json' -d '{json.dumps({'key': key})}' "
            "https://localhost:8443/api/ha/license"
        ).rsplit("\n", 1)

    with subtest("voice cannot be switched on without a license, and nothing calls out"):
        code = machine.succeed(
            f"curl -sk -o /dev/null -w '%{{http_code}}' -H 'Authorization: Bearer {token}' "
            "-H 'Content-Type: application/json' -d '{\"on\": true}' https://localhost:8443/api/ha/voice"
        ).strip()
        assert code == "403", f"POST on without a license = {code}"
        machine.fail("systemctl is-active da-voice-agent.service")
        machine.wait_for_unit("fake-license-server.service")
        asked = machine.succeed("journalctl -u fake-license-server.service -o cat | grep -c device || true").strip()
        assert asked == "0", f"the license server was asked {asked} times before a key was set"

    with subtest("Home Assistant sets a license key, and the license server is asked"):
        body, code = license("DA-NOPE")
        assert code == "400" and "unknown license key" in body, (code, body)
        body, code = license("DA-TEST")
        assert code == "200", (code, body)
        lic = json.loads(body)["license"]
        assert lic["key_set"] is True and lic["features"] == ["voice"], lic
        assert "DA-TEST" not in body, "the snapshot shows the whole key"
        machine_id = machine.succeed("cat /etc/machine-id").strip()
        asked = machine.succeed("journalctl -u fake-license-server.service -o cat")
        assert machine_id not in asked, "the license server was sent the machine-id"

    with subtest("Home Assistant's switch starts the agent"):
        assert voice({"on": True})["on"] is True
        machine.wait_for_unit("da-voice-agent.service")
        machine.wait_for_file("/run/da-voice/wyoming.sock")
        retry(lambda _: voice()["state"] == "idle", timeout_seconds=30)

    with subtest("only the daemon reaches the microphone, the kiosk only the controls"):
        mode = machine.succeed("stat -c '%a %U:%G' /run/da-voice/wyoming.sock").strip()
        assert mode == "660 voice:voice", f"wyoming.sock is {mode}"
        mode = machine.succeed("stat -c '%a %U:%G' /run/da-voice/control.sock").strip()
        assert mode == "660 voice:voice-control", f"control.sock is {mode}"
        for sock in ["wyoming", "control"]:
            machine.succeed(f"runuser -u dashboard-assistant -- test -w /run/da-voice/{sock}.sock")
            machine.fail(f"runuser -u nobody -- test -w /run/da-voice/{sock}.sock")
        machine.succeed("runuser -u kiosk -- test -w /run/da-voice/control.sock")
        machine.fail("runuser -u kiosk -- test -w /run/da-voice/wyoming.sock")

    with subtest("the agent has no network"):
        pid = machine.succeed("systemctl show -P MainPID da-voice-agent.service").strip()
        links = machine.succeed(f"nsenter -t {pid} -n ip -o link").splitlines()
        assert len(links) == 1 and ": lo:" in links[0], links

    with subtest("the agent describes itself as a satellite with a local wake word"):
        out = machine.succeed("${client} 2").split()
        assert out[0] == "info" and out[1] == "okay_nabu", out

    with subtest("silence starts nothing"):
        out = machine.succeed("${client} 8").splitlines()
        assert out == ["info okay_nabu"], out

    with subtest("the wake word starts a request"):
        fake_ha(10)
        machine.sleep(2)
        machine.succeed("XDG_RUNTIME_DIR=/run/pipewire pw-play --target test-speaker ${okayNabu}")
        ok, out = fake_ha_ended(20)
        machine.log(f"events: {out[:6]} … {len(out)} in all")
        assert ok, out
        assert out[1:4] == ["detection okay_nabu", "run-pipeline asr", "audio-start"], out
        chunks = out.count("audio-chunk")
        assert chunks >= 20, f"only {chunks} audio chunks"

    with subtest("one tunnel at a time"):
        fake_ha(10)
        machine.wait_until_succeeds("grep -q info /tmp/events")
        out = machine.fail("${client} 1")
        assert "409" in out, out
        fake_ha_ended(20)

    with subtest("both bars have the voice button"):
        bars = [json.loads(machine.succeed(f"cat /etc/voice-test/{b}.json")) for b in ["bar", "bar-compact"]]
        for bar in bars:
            assert "custom/voice" in bar["modules-right"], bar["modules-right"]
            button = bar["custom/voice"]
            assert button["return-type"] == "json", button
            # Hidden by an empty text while voice is off (kiosk-bar counts the
            # pills with it off), so the text while on must never be empty.
            assert button.get("hide-empty-text") is True, button
        button = bars[0]["custom/voice"]

    with subtest("the voice button shows the state"):
        # It runs until Waybar stops it, so stop it here.
        machine.succeed(f"runuser -u kiosk -- timeout 3 {button['exec']} > /tmp/bar || [ $? = 124 ]")
        line = machine.succeed("grep -m1 idle /tmp/bar")
        state = json.loads(line)
        assert state["class"] == "idle" and state["alt"] == "idle", state
        assert state["text"], f"voice is on but the button's text is empty, so Waybar hides it: {state}"

    with subtest("a tap on the voice button starts a request without the wake word"):
        fake_ha(8)
        machine.wait_until_succeeds("grep -q info /tmp/events")
        machine.succeed(f"runuser -u kiosk -- {button['on-click']}")
        ok, out = fake_ha_ended(20)
        assert ok, out
        assert out[1:3] == ["run-pipeline asr", "audio-start"], out

    with subtest("a wake word picked in Home Assistant reaches the running agent"):
        v = voice({"wake_word": "alexa", "sensitivity": -0.05})
        assert v["wake_word"] == "alexa" and v["sensitivity"] == -0.05, v
        machine.wait_until_succeeds("journalctl -u da-voice-agent.service | grep -q 'loaded alexa'")
        machine.succeed("grep -qx DA_VOICE_WAKE_WORD=alexa /var/lib/dashboard-assistant/voice.env")

    with subtest("switching off closes the tunnel and stops the agent"):
        fake_ha(60)
        machine.wait_until_succeeds("grep -q info /tmp/events")
        assert voice({"on": False})["state"] == "off"
        ok, out = fake_ha_ended(15)
        assert not ok, "the tunnel outlived the switch"
        machine.wait_until_fails("systemctl is-active da-voice-agent.service")

    with subtest("the agent never restarted"):
        restarts = machine.succeed("systemctl show -P NRestarts da-voice-agent.service").strip()
        assert restarts == "0", f"the agent restarted {restarts} times"
  '';
}
