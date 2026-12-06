# VM test for the voice overlay (packages/da-voice-overlay, ADR 0019): a
# layer-shell surface over the whole screen that shows the voice assistant's
# avatar while a request is under way.
#
# A headless Sway (pixman renderer) runs as the kiosk user, with the fake
# touchscreen of touch-rotation.nix to tap with (tests/touchscreen.nix).
# A fake agent serves the control socket the overlay watches: the test sets its
# state and reads back the commands it got. Everything is judged from grim
# screenshots:
#
# - idle: nothing is drawn, and a tap goes through (the agent gets no ptt)
# - listening: the screen dims, and the avatar sits in the middle in the mark's
#   white and amber; a tap is a ptt, the bar button's "I'm done talking"
# - error: shown as well; back to idle: gone again
#
# And the kiosk's own Sway config starts the overlay on a voice build.
{
  pkgs,
  version,
  ...
}:
let
  overlay = pkgs.callPackage ../packages/da-voice-overlay/da-voice-overlay.nix { };
  touchscreen = import ./touchscreen.nix { inherit pkgs; };

  # The agent's control protocol (packages/da-voice-agent/agent.go, ServeControl)
  # with a state the test sets: "watch" streams `state <s>` from
  # /run/fake-agent/state, and every other command is logged and answered ok.
  fakeAgent = pkgs.writers.writePython3 "fake-voice-agent" { } ''
    import os
    import socket
    import threading
    import time

    SOCK = "/run/fake-agent/control.sock"
    STATE = "/run/fake-agent/state"
    LOG = "/run/fake-agent/commands"


    def state():
        try:
            with open(STATE) as f:
                return f.read().strip() or "idle"
        except FileNotFoundError:
            return "idle"


    def serve(conn):
        f = conn.makefile("rw")
        for line in f:
            cmd = line.strip()
            if cmd == "watch":
                last = None
                while True:
                    s = state()
                    if s != last:
                        f.write(f"state {s}\n")
                        f.flush()
                        last = s
                    time.sleep(0.05)
            with open(LOG, "a") as log:
                log.write(cmd + "\n")
            f.write("ok\n")
            f.flush()


    if os.path.exists(SOCK):
        os.unlink(SOCK)
    srv = socket.socket(socket.AF_UNIX)
    srv.bind(SOCK)
    os.chmod(SOCK, 0o666)
    srv.listen()
    while True:
        c, _ = srv.accept()
        threading.Thread(target=serve, args=(c,), daemon=True).start()
  '';

  # What a screenshot shows: the corner (the backdrop), and how much of the
  # middle is the mark's white and amber. Prints JSON.
  look = pkgs.writers.writePython3 "overlay-look" { libraries = [ pkgs.python3Packages.pillow ]; } ''
    import json
    import sys

    from PIL import Image

    img = Image.open(sys.argv[1]).convert("RGB")
    w, h = img.size


    def near(p, c, d=40):
        return all(abs(a - b) <= d for a, b in zip(p, c))


    white = amber = 0
    for y in range(h // 4, 3 * h // 4, 2):
        for x in range(w // 4, 3 * w // 4, 2):
            p = img.getpixel((x, y))
            white += near(p, (0xFF, 0xFF, 0xFF))
            amber += near(p, (0xE8, 0xA3, 0x3D))
    print(json.dumps({
        "corner": img.getpixel((5, 5)),
        "bottom": img.getpixel((w // 2, h - 3)),
        "white": white,
        "amber": amber,
    }))
  '';

  bg = "101520";
in
pkgs.testers.runNixOSTest {
  name = "voice-overlay";

  node.specialArgs = {
    inherit version;
    impermanence = null;
  };

  nodes.machine =
    { config, lib, ... }:
    {
      imports = [ ../modules/core/default.nix ];

      dashboardAssistant.voice.enable = true;
      systemd.services.greetd.enable = lib.mkForce false;
      virtualisation.memorySize = 2048;
      environment.systemPackages = [ pkgs.grim ];
      environment.etc."voice-overlay-test/sway.conf".source = config.dashboardAssistant.kiosk.swayConfig;

      systemd.services.fake-agent = {
        wantedBy = [ "multi-user.target" ];
        serviceConfig = {
          RuntimeDirectory = "fake-agent";
          RuntimeDirectoryMode = "0755";
          ExecStart = fakeAgent;
        };
      };

      services.seatd.enable = true;
      users.users.kiosk.extraGroups = [ "seat" ];

      systemd.services.fake-touchscreen = {
        wantedBy = [ "multi-user.target" ];
        before = [ "headless-kiosk.service" ];
        preStart = "rm -f /run/touch.fifo; mkfifo /run/touch.fifo";
        serviceConfig.ExecStart = touchscreen;
      };

      # Started by the test script once the touchscreen is in udev, as in
      # touch-rotation.nix: libinput aborts Sway if it finds no input device.
      systemd.services.headless-kiosk = {
        after = [
          "seatd.service"
          "fake-touchscreen.service"
        ];
        path = [ pkgs.dbus ];
        environment = {
          WLR_BACKENDS = "headless,libinput";
          WLR_RENDERER = "pixman";
          LIBSEAT_BACKEND = "seatd";
          XDG_RUNTIME_DIR = "/run/headless-kiosk";
        };
        serviceConfig = {
          User = "kiosk";
          RuntimeDirectory = "headless-kiosk";
          RuntimeDirectoryMode = "0700";
          ExecStart = "${pkgs.sway}/bin/sway --config ${pkgs.writeText "voice-overlay-test-sway.conf" ''
            output HEADLESS-1 mode 1920x1080 scale 1
            output * bg #${bg} solid_color
          ''}";
        };
      };
    };

  testScript = ''
    import json
    import time

    run = "/run/headless-kiosk"
    bg = tuple(int("${bg}"[i:i + 2], 16) for i in (0, 2, 4))

    machine.start()
    machine.wait_for_unit("fake-agent.service")
    machine.wait_for_unit("fake-touchscreen.service")
    machine.wait_until_succeeds("grep -q 'Fake USB Touchscreen' /proc/bus/input/devices")
    machine.succeed("udevadm settle")
    machine.succeed("systemctl start headless-kiosk.service")
    machine.wait_for_unit("headless-kiosk.service")
    machine.wait_until_succeeds(f"ls {run}/sway-ipc.*.sock")

    def as_kiosk(cmd, background=False):
        env = (
            f"XDG_RUNTIME_DIR={run} WAYLAND_DISPLAY=wayland-1 "
            f"SWAYSOCK=$(ls {run}/sway-ipc.*.sock)"
        )
        if background:
            machine.succeed(f"runuser -u kiosk -- sh -c '{env} {cmd} >/tmp/overlay.log 2>&1 &'")
            return ""
        return machine.succeed(f"runuser -u kiosk -- env {env} {cmd}")

    as_kiosk("sh -c 'until swaymsg -t get_inputs | grep -q \"Fake USB Touchscreen\"; do sleep 1; done'")

    def set_state(s):
        machine.succeed(f"echo {s} > /run/fake-agent/state")

    def look():
        as_kiosk("grim /tmp/shot.png")
        return json.loads(machine.succeed("${look} /tmp/shot.png"))

    def keep(name):
        # The last screenshot, in the test's output, to look at the avatar.
        machine.succeed(f"cp /tmp/shot.png /tmp/{name}.png")
        machine.copy_from_machine(f"/tmp/{name}.png", "")

    def shown(v):
        return v["white"] > 200 and v["amber"] > 50 and sum(v["corner"]) < sum(bg) - 12

    def hidden(v):
        return tuple(v["corner"]) == bg and tuple(v["bottom"]) == bg

    def until(pred, what):
        # Screenshots until pred holds: the overlay fades in and out.
        v = look()
        for _ in range(40):
            if pred(v):
                return v
            time.sleep(0.25)
            v = look()
        log = machine.succeed("cat /tmp/overlay.log")
        raise AssertionError(f"{what}: {v}\noverlay log:\n{log}")

    def tap():
        # A finger in the middle of the screen.
        machine.succeed("echo '960 540' > /run/touch.fifo")

    def commands():
        return machine.succeed("cat /run/fake-agent/commands 2>/dev/null || true").split()

    with subtest("the kiosk session starts the overlay on a voice build"):
        machine.succeed("grep -q '${overlay.pname}' /etc/voice-overlay-test/sway.conf")

    as_kiosk("${overlay}/bin/da-voice-overlay --control=/run/fake-agent/control.sock", background=True)

    with subtest("idle: nothing is drawn, and a tap goes through"):
        machine.sleep(2)
        v = look()
        assert hidden(v), v
        tap()
        machine.sleep(1)
        assert "ptt" not in commands(), commands()

    with subtest("listening: the screen dims and the avatar shows"):
        set_state("listening")
        v = until(shown, "the avatar never showed")
        machine.log(f"overlay at listening: {v}")
        keep("listening")
        assert sum(v["bottom"]) < sum(bg) - 12, f"the overlay should cover the bar's strip too: {v}"

    with subtest("a tap while listening is the bar button's ptt"):
        tap()
        try:
            machine.wait_until_succeeds("grep -qx ptt /run/fake-agent/commands", timeout=10)
        except Exception:
            machine.log("overlay log:\n" + machine.succeed("cat /tmp/overlay.log"))
            raise
        machine.sleep(1)
        assert commands().count("ptt") == 1, f"one tap, {commands()}"

    for state in ["processing", "responding"]:
        with subtest(f"{state}: the avatar stays"):
            set_state(state)
            time.sleep(1)
            until(shown, f"the avatar went at {state}")
            keep(state)

    with subtest("back to idle: gone again"):
        set_state("idle")
        until(hidden, "the overlay stayed")

    with subtest("an error shows too, and goes with idle"):
        set_state("error")
        until(shown, "the error never showed")
        keep("error")
        set_state("idle")
        until(hidden, "the overlay stayed after the error")

    machine.log(machine.succeed("cat /tmp/overlay.log"))
  '';
}
