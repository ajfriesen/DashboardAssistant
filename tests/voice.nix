# VM test for the voice assistant (modules/core/voice.nix, docs/adr/0018):
# the wake word, said into the device's microphone, starts a request on the
# Wyoming socket, and nothing else does.
#
# The microphone is a PipeWire loopback: whatever plays into its sink half
# comes out of its source half, which is the only source and so the default
# one. A fake Home Assistant (voice/client.py) connects to the agent's socket
# and prints what the agent sends. The clip is "Okay Nabu" from the same Piper
# voice tests/wakeword.nix uses.
#
# Also checked here, without booting anything: an image built without voice
# has no agent and no polkit rule for one (`withoutVoice` is the shipped x86
# configuration).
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

  client = "${pkgs.python3}/bin/python3 -I ${./voice/client.py} /run/da-voice/wyoming.sock";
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
pkgs.testers.runNixOSTest {
  name = "voice";

  node.specialArgs = {
    inherit version;
    impermanence = null;
  };

  nodes.machine =
    { lib, ... }:
    {
      imports = [ ../modules/core/default.nix ];

      dashboardAssistant.voice.enable = true;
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
    machine.start()
    machine.wait_for_unit("dashboard-assistant-daemon.service")

    with subtest("nothing starts the agent but the daemon"):
        machine.sleep(5)
        machine.fail("systemctl is-active da-voice-agent.service")

    machine.succeed("systemctl start da-voice-agent.service")
    machine.wait_for_file("/run/da-voice/wyoming.sock")

    with subtest("only the voice group can reach the agent"):
        for sock in ["wyoming", "control"]:
            mode = machine.succeed(f"stat -c '%a %U:%G' /run/da-voice/{sock}.sock").strip()
            assert mode == "660 voice:voice", f"{sock}.sock is {mode}"
        mode = machine.succeed("stat -c '%a' /run/da-voice").strip()
        assert mode == "750", f"/run/da-voice is {mode}"
        machine.succeed("id -nG dashboard-assistant | grep -qw voice")
        machine.fail("su -s /bin/sh nobody -c 'stat /run/da-voice/wyoming.sock'")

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
        machine.succeed("systemd-run --unit=fake-ha -p StandardOutput=file:/tmp/events ${client} 10")
        machine.sleep(2)
        machine.succeed(
            "XDG_RUNTIME_DIR=/run/pipewire pw-play --target test-speaker ${okayNabu}"
        )
        machine.wait_until_fails("systemctl is-active fake-ha.service", timeout=20)
        machine.succeed("systemctl show -P Result fake-ha.service | grep -qx success")
        out = machine.succeed("cat /tmp/events").splitlines()
        machine.log(f"events: {out[:6]} … {len(out)} in all")
        assert out[1:4] == ["detection okay_nabu", "run-pipeline asr", "audio-start"], out
        chunks = out.count("audio-chunk")
        assert chunks >= 20, f"only {chunks} audio chunks"

    with subtest("the agent stays up"):
        restarts = machine.succeed("systemctl show -P NRestarts da-voice-agent.service").strip()
        assert restarts == "0", f"the agent restarted {restarts} times"
  '';
}
