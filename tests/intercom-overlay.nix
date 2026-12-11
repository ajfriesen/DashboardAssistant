# VM test for the intercom's ring screen (licensed/da-intercom-overlay,
# docs/adr/0023): a layer-shell surface over the whole screen while a call
# rings or is under way.
#
# Built as voice-overlay.nix is: a headless Sway (pixman renderer) as the
# kiosk user, the fake touchscreen of touch-rotation.nix (tests/touchscreen.nix),
# and a fake agent serving the control socket, whose state the test sets and
# whose commands it reads back. Everything is judged from grim screenshots,
# by the buttons' colours: Answer green, Hang up red, Open door amber. Each tap
# goes where the screenshot shows that colour.
#
# - idle: nothing is drawn, and a tap goes through
# - ringing: Answer and Decline, and a tap on Answer answers
# - in a call: Open door and Hang up, Open door only with a door code
# - stuck: a tap the agent refuses, a line it cannot read, a ring that never
#   ends and an agent that goes away all take it off the screen; a refused
#   Open door does not, as the call goes on
#
# And the kiosk's own Sway config starts the overlay on an intercom build.
{
  pkgs,
  version,
  ...
}:
let
  overlay = pkgs.callPackage ../licensed/da-intercom-overlay/da-intercom-overlay.nix { };
  touchscreen = import ./touchscreen.nix { inherit pkgs; };

  # The agent's control protocol (licensed/da-intercom-agent/agent.go,
  # ServeControl): "watch" streams the line in /run/fake-agent/state each time
  # it changes, and every other command is logged and answered ok, or with
  # an error while /run/fake-agent/refuse exists.
  fakeAgent = pkgs.writers.writePython3 "fake-intercom-agent" { } ''
    import os
    import socket
    import threading
    import time

    SOCK = "/run/fake-agent/control.sock"
    STATE = "/run/fake-agent/state"
    LOG = "/run/fake-agent/commands"
    REFUSE = "/run/fake-agent/refuse"
    IDLE = '{"state": "idle", "caller": "", "door": false}'


    def state():
        try:
            with open(STATE) as f:
                return f.read().strip() or IDLE
        except FileNotFoundError:
            return IDLE


    def serve(conn):
        f = conn.makefile("rw")
        for line in f:
            cmd = line.strip()
            if cmd == "watch":
                last = None
                while True:
                    s = state()
                    if s != last:
                        f.write(s + "\n")
                        f.flush()
                        last = s
                    time.sleep(0.05)
            with open(LOG, "a") as log:
                log.write(cmd + "\n")
            refused = os.path.exists(REFUSE)
            f.write("error the call has ended\n" if refused else "ok\n")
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

  # What a screenshot shows: the corner and the bottom edge (the backdrop),
  # and for each button colour how many pixels have it and where their
  # middle is. Prints JSON.
  look = pkgs.writers.writePython3 "overlay-look" { libraries = [ pkgs.python3Packages.pillow ]; } ''
    import json
    import sys

    from PIL import Image

    img = Image.open(sys.argv[1]).convert("RGB")
    w, h = img.size
    COLOURS = {
        "answer": (0x2E, 0x9E, 0x5B),
        "hangup": (0xC8, 0x42, 0x3A),
        "door": (0xE8, 0xA3, 0x3D),
    }


    def near(p, c, d=24):
        return all(abs(a - b) <= d for a, b in zip(p, c))


    found = {name: [0, 0, 0] for name in COLOURS}
    for y in range(0, h, 4):
        for x in range(0, w, 4):
            p = img.getpixel((x, y))
            for name, c in COLOURS.items():
                if near(p, c):
                    found[name][0] += 1
                    found[name][1] += x
                    found[name][2] += y
    out = {"corner": img.getpixel((5, 5)), "bottom": img.getpixel((w // 2, h - 3))}
    for name, (n, sx, sy) in found.items():
        out[name] = {"pixels": n, "at": [sx // n, sy // n] if n else None}
    print(json.dumps(out))
  '';

  bg = "101520";
in
pkgs.testers.runNixOSTest {
  name = "intercom-overlay";

  node.specialArgs = {
    inherit version;
    impermanence = null;
  };

  nodes.machine =
    { config, lib, ... }:
    {
      imports = [ ../modules/core/default.nix ];

      dashboardAssistant.intercom.enable = true;
      systemd.services.greetd.enable = lib.mkForce false;
      virtualisation.memorySize = 2048;
      environment.systemPackages = [ pkgs.grim ];
      environment.etc."intercom-overlay-test/sway.conf".source =
        config.dashboardAssistant.kiosk.swayConfig;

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
          ExecStart = "${pkgs.sway}/bin/sway --config ${pkgs.writeText "intercom-overlay-test-sway.conf" ''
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

    def set_state(state, caller="Haustür", door=True):
        line = json.dumps({"state": state, "caller": caller, "door": door})
        machine.succeed(f"echo '{line}' > /run/fake-agent/state")

    def set_raw(line):
        machine.succeed(f"echo '{line}' > /run/fake-agent/state")

    def look():
        as_kiosk("grim /tmp/shot.png")
        return json.loads(machine.succeed("${look} /tmp/shot.png"))

    def keep(name):
        machine.succeed(f"cp /tmp/shot.png /tmp/{name}.png")
        machine.copy_from_machine(f"/tmp/{name}.png", "")

    def overlay_log():
        return machine.succeed("cat /tmp/overlay.log")

    def has(v, button):
        return v[button]["pixels"] > 500

    def buttons(*want):
        # Exactly these buttons, over a dimmed screen.
        def pred(v):
            dimmed = sum(v["corner"]) < sum(bg) - 12 and sum(v["bottom"]) < sum(bg) - 12
            return dimmed and all(has(v, b) == (b in want) for b in ["answer", "hangup", "door"])
        return pred

    def hidden(v):
        return tuple(v["corner"]) == bg and tuple(v["bottom"]) == bg

    def until(pred, what, tries=40):
        v = look()
        for _ in range(tries):
            if pred(v):
                return v
            time.sleep(0.25)
            v = look()
        raise AssertionError(f"{what}: {v}\noverlay log:\n{overlay_log()}")

    def tap_at(x, y):
        machine.succeed(f"echo '{x} {y}' > /run/touch.fifo")

    def tap(v, button):
        tap_at(*v[button]["at"])

    def commands():
        return machine.succeed("cat /run/fake-agent/commands 2>/dev/null || true").split()

    def taps_seen():
        return overlay_log().count("tapped ")

    def expect_command(cmd):
        try:
            machine.wait_until_succeeds(f"grep -qx {cmd} /run/fake-agent/commands", timeout=10)
        except Exception:
            machine.log("overlay log:\n" + overlay_log())
            raise

    with subtest("the kiosk session starts the overlay on an intercom build"):
        machine.succeed("grep -q '${overlay.pname}' /etc/intercom-overlay-test/sway.conf")

    as_kiosk("${overlay}/bin/da-intercom-overlay --control=/run/fake-agent/control.sock", background=True)

    with subtest("idle: nothing is drawn, and a tap goes through"):
        machine.sleep(2)
        assert hidden(look()), look()
        tap_at(960, 540)
        machine.sleep(1)
        assert taps_seen() == 0, f"the overlay caught a tap while idle:\n{overlay_log()}"

    with subtest("a ring: Answer and Decline over the whole screen"):
        set_state("ringing")
        v = until(buttons("answer", "hangup"), "the ring screen never showed")
        keep("ringing")

    with subtest("a tap on Answer answers"):
        tap(v, "answer")
        expect_command("answer")

    with subtest("in a call: Open door and Hang up"):
        set_state("in_call")
        v = until(buttons("door", "hangup"), "the call screen never showed")
        keep("in-call")
        tap(v, "door")
        expect_command("door")
        machine.sleep(1)
        tap(v, "hangup")
        expect_command("hangup")
        assert commands() == ["answer", "door", "hangup"], commands()

    with subtest("no door code, no Open door"):
        set_state("in_call", door=False)
        until(buttons("hangup"), "Open door showed without a door code")

    with subtest("back to idle: gone again, and taps reach the dashboard"):
        set_state("idle")
        until(hidden, "the overlay stayed")
        machine.sleep(1)
        before = taps_seen()
        tap_at(960, 540)
        machine.sleep(1)
        assert taps_seen() == before, f"the overlay caught a tap after it went:\n{overlay_log()}"

    with subtest("a tap the agent refuses clears the screen"):
        machine.succeed("touch /run/fake-agent/refuse")
        set_state("ringing", caller="")
        v = until(buttons("answer", "hangup"), "the ring screen never showed")
        tap(v, "answer")
        until(hidden, "a refused tap kept the overlay up")
        machine.succeed("rm /run/fake-agent/refuse")
        set_state("idle")
        machine.sleep(1)

    with subtest("a refused Open door keeps the call screen and its Hang up"):
        # The call goes on, and with it the microphone: Hang up must stay.
        set_state("in_call")
        v = until(buttons("door", "hangup"), "the call screen never showed")
        machine.succeed("touch /run/fake-agent/refuse")
        doors = commands().count("door")
        tap(v, "door")
        machine.wait_until_succeeds(f"[ $(grep -cx door /run/fake-agent/commands) -gt {doors} ]", timeout=10)
        machine.sleep(2)
        assert buttons("door", "hangup")(look()), f"a refused Open door took the call screen away:\n{overlay_log()}"
        machine.succeed("rm /run/fake-agent/refuse")
        set_state("idle")
        until(hidden, "the overlay stayed")

    with subtest("a line it cannot read clears the screen"):
        set_state("ringing")
        until(buttons("answer", "hangup"), "the ring screen never showed")
        set_raw("garbage")
        until(hidden, "an unreadable line kept the overlay up")
        set_state("idle")
        machine.sleep(3)

    with subtest("a ring that never ends does not hold the screen"):
        set_state("ringing")
        until(buttons("answer", "hangup"), "the ring screen never showed")
        machine.sleep(122)
        until(hidden, "the overlay stayed up past two minutes of ringing")
        set_state("idle")
        machine.sleep(1)

    with subtest("the agent going away clears the screen, and is logged once"):
        set_state("in_call")
        until(buttons("door", "hangup"), "the call screen never showed")
        lines = overlay_log().count("control socket")
        machine.succeed("systemctl stop fake-agent.service")
        until(hidden, "the overlay stayed after the agent went")
        machine.sleep(7)
        logged = overlay_log().count("control socket") - lines
        assert logged <= 1, f"{logged} lines about the missing agent in 7 s:\n{overlay_log()}"

    machine.log(overlay_log())
  '';
}
