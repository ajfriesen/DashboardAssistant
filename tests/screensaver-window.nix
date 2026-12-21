# VM test for the screen saver as its own browser window (docs/adr/0022,
# modules/core/kiosk.nix: saverWindow, screensaverAgent; daemon/screensaver.go,
# daemon/web/screensaver.js).
#
# The real kiosk session runs on a test dashboard (red) with a uinput
# touchscreen. The saver is started through the device API, the way Home
# Assistant does, and the test checks that it:
#   - opens as a window of the running kiosk browser and covers the whole
#     screen, the bar included
#   - keeps showing on a swipe: swipes are the saver page's own (photos)
#   - stops on a tap and on a swipe up from the bottom edge, and leaves the
#     dashboard as it was: not reloaded, focused, getting the next tap
#   - is never the page the CDP agents act on: a page pushed while it shows
#     goes to the dashboard
#   - never gets stuck: a failed stop request, a window that came up out of
#     sight, a stop while the window is opened again, a window that cannot
#     open at all
{
  pkgs,
  version,
  weatherOnly ? false,
  doorbellOnly ? false,
  ...
}:
let
  dashboard = ''
    <!doctype html>
    <title>dashboard</title>
    <style>html,body{margin:0;height:100%;background:#ff0000}</style>
    <script>
      window.loadedAt = Date.now();
      window.taps = 0;
      addEventListener("pointerdown", () => window.taps++);
    </script>
  '';
  site = pkgs.runCommand "screensaver-window-site" { inherit dashboard; } ''
    mkdir $out
    echo "$dashboard" > $out/index.html
  '';

  # As in modules/core/kiosk.nix.
  saverWorkspace = "screensaver";
  saverAppIds = "__screensaver_";

  W = 1280;
  H = 800;
  # A touchscreen the size of the output. Each FIFO line is "x1 y1 x2 y2":
  # a finger down at the first point, moved in steps to the second, lifted.
  # A tap is a line with both points the same.
  touchscreen =
    pkgs.writers.writePython3 "swipe-touchscreen"
      {
        libraries = [ pkgs.python3Packages.evdev ];
      }
      ''
        import time

        from evdev import AbsInfo, UInput
        from evdev import ecodes as e

        W, H = ${toString W}, ${toString H}
        caps = {
            e.EV_KEY: [e.BTN_TOUCH],
            e.EV_ABS: [
                (e.ABS_X, AbsInfo(0, 0, W - 1, 0, 0, 10)),
                (e.ABS_Y, AbsInfo(0, 0, H - 1, 0, 0, 10)),
                (e.ABS_MT_SLOT, AbsInfo(0, 0, 9, 0, 0, 0)),
                (e.ABS_MT_TRACKING_ID, AbsInfo(0, 0, 65535, 0, 0, 0)),
                (e.ABS_MT_POSITION_X, AbsInfo(0, 0, W - 1, 0, 0, 10)),
                (e.ABS_MT_POSITION_Y, AbsInfo(0, 0, H - 1, 0, 0, 10)),
            ],
        }
        ui = UInput(caps, name="Swipe Touchscreen", input_props=[e.INPUT_PROP_DIRECT])


        def at(x, y):
            ui.write(e.EV_ABS, e.ABS_MT_POSITION_X, x)
            ui.write(e.EV_ABS, e.ABS_MT_POSITION_Y, y)
            ui.write(e.EV_ABS, e.ABS_X, x)
            ui.write(e.EV_ABS, e.ABS_Y, y)


        tid = 0
        while True:
            with open("/run/touch.fifo") as f:
                for line in f:
                    x1, y1, x2, y2 = (int(v) for v in line.split())
                    tid += 1
                    ui.write(e.EV_ABS, e.ABS_MT_SLOT, 0)
                    ui.write(e.EV_ABS, e.ABS_MT_TRACKING_ID, tid)
                    at(x1, y1)
                    ui.write(e.EV_KEY, e.BTN_TOUCH, 1)
                    ui.syn()
                    steps = 10
                    for i in range(1, steps + 1):
                        time.sleep(0.02)
                        at(x1 + (x2 - x1) * i // steps, y1 + (y2 - y1) * i // steps)
                        ui.syn()
                    time.sleep(0.05)
                    ui.write(e.EV_ABS, e.ABS_MT_TRACKING_ID, -1)
                    ui.write(e.EV_KEY, e.BTN_TOUCH, 0)
                    ui.syn()
      '';

  count = pkgs.writeScript "count-red" ''
    #!${pkgs.python3.withPackages (ps: [ ps.pillow ])}/bin/python3
    import sys
    from PIL import Image
    im = Image.open(sys.argv[1]).convert("RGB")
    print(sum(1 for r, g, b in im.getdata() if r > 240 and g < 20 and b < 20))
  '';
in
pkgs.testers.runNixOSTest {
  name = if doorbellOnly then "doorbell" else if weatherOnly then "screensaver-weather" else "screensaver-window";

  node.specialArgs = {
    inherit version;
    impermanence = null;
  };

  nodes.machine =
    { config, lib, ... }:
    {
      imports = [ ../modules/core/default.nix ];

      virtualisation.memorySize = 3072;
      virtualisation.cores = 2;
      environment.systemPackages = [
        pkgs.grim
        pkgs.jq
        pkgs.websocat
      ];
      environment.etc."screensaver-window-test/count".source = count;

      systemd.services.dash = {
        wantedBy = [ "multi-user.target" ];
        serviceConfig.ExecStart = "${pkgs.python3}/bin/python3 -m http.server 8000 --bind 127.0.0.1 --directory ${site}";
      };

      systemd.services.swipe-touchscreen = {
        wantedBy = [ "multi-user.target" ];
        before = [ "greetd.service" ];
        preStart = "rm -f /run/touch.fifo; mkfifo /run/touch.fifo";
        serviceConfig.ExecStart = touchscreen;
      };

      services.greetd.settings =
        let
          command = lib.mkForce "env WLR_BACKENDS=headless,libinput WLR_RENDERER=pixman WLR_LIBINPUT_NO_DEVICES=1 ${config.dashboardAssistant.kiosk.session}";
        in
        {
          initial_session.command = command;
          default_session.command = command;
        };
    };

  testScript = ''
    import json

    machine.start()
    machine.wait_for_unit("dash.service")
    machine.wait_for_unit("swipe-touchscreen.service")
    machine.wait_for_unit("dashboard-assistant-daemon.service")
    api = machine.wait_until_succeeds("cat /var/lib/dashboard-assistant/api-token").strip()

    uid = machine.wait_until_succeeds("id -u kiosk").strip()
    run = f"/run/user/{uid}"
    env = f"XDG_RUNTIME_DIR={run} WAYLAND_DISPLAY=wayland-1 SWAYSOCK=$(ls -t {run}/sway-ipc.*.sock | head -1)"

    def sway(cmd):
        return machine.succeed(f"runuser -u kiosk -- env {env} {cmd}")

    def cdp(url_part, expr):
        """Evaluate JS on the page whose URL contains url_part; None if none."""
        out = machine.succeed(
            "ws=$(curl -fsS http://127.0.0.1:9222/json 2>/dev/null | jq -r "
            f"'[.[] | select(.type==\"page\" and (.url | contains(\"{url_part}\")))][0].webSocketDebuggerUrl // empty') || true; "
            "[ -n \"$ws\" ] || exit 0; "
            f"jq -cn --arg e {json.dumps(expr)} "
            "'{id:1,method:\"Runtime.evaluate\",params:{expression:$e,returnByValue:true}}' "
            "| timeout 5 websocat \"$ws\" | jq -c 'select(.id==1) | .result.result.value' | head -1 || true"
        ).strip()
        return json.loads(out) if out else None

    def device(path, body=None):
        method = f"-X POST -H 'Content-Type: application/json' -d '{json.dumps(body)}'" if body is not None else ""
        return json.loads(machine.succeed(
            f"curl -fsS {method} -H 'Authorization: Bearer {api}' http://localhost:8081{path}"
        ))

    def saver_active():
        return device("/api/ha/state")["screensaver"]["active"]

    def windows():
        tree = json.loads(sway("swaymsg -t get_tree"))
        out = []
        def walk(n, ws):
            if n.get("type") == "workspace":
                ws = n.get("name")
            if n.get("app_id"):
                out.append({"app_id": n["app_id"], "workspace": ws, "focused": n.get("focused"), "rect": n.get("rect")})
            for c in n.get("nodes", []) + n.get("floating_nodes", []):
                walk(c, ws)
        walk(tree, None)
        return out

    def saver_windows():
        return [w for w in windows() if "screensaver" in w["app_id"]]

    def focused_workspace():
        return [w["name"] for w in json.loads(sway("swaymsg -t get_workspaces")) if w["focused"]][0]

    def red():
        sway("grim /tmp/screen.png")
        return int(machine.succeed("/etc/screensaver-window-test/count /tmp/screen.png"))

    def touch(x1, y1, x2=None, y2=None):
        x2 = x1 if x2 is None else x2
        y2 = y1 if y2 is None else y2
        machine.succeed(f"echo '{x1} {y1} {x2} {y2}' > /run/touch.fifo")
        machine.sleep(1)

    def start_saver():
        device("/api/ha/screensaver", {"active": True})
        retry(lambda _: saver_windows() != [] and focused_workspace() != "1", timeout_seconds=30)
        machine.sleep(2)

    def stopped():
        return not saver_active() and saver_windows() == [] and focused_workspace() == "1"

    # The kiosk up, on the test dashboard.
    machine.wait_until_succeeds(f"runuser -u kiosk -- env {env} swaymsg output HEADLESS-1 mode ${toString W}x${toString H} scale 1", timeout=180)
    machine.wait_until_succeeds(f"runuser -u kiosk -- env {env} swaymsg -t get_inputs | grep -q 'Swipe Touchscreen'", timeout=60)
    machine.wait_until_succeeds("curl -fsS http://127.0.0.1:9222/json | grep -q '\"page\"'", timeout=180)
    def on_dashboard(_):
        if cdp("127.0.0.1:8000", "location.href"):
            return True
        machine.execute("timeout 2 sh -c 'echo http://127.0.0.1:8000/index.html > /var/lib/dashboard-assistant/nav.fifo'")
        machine.sleep(3)
        return bool(cdp("127.0.0.1:8000", "location.href"))
    retry(on_dashboard, timeout_seconds=120)
    machine.sleep(3)
    loaded_at = cdp("8000", "window.loadedAt")
    dashboard_red = red()
    assert dashboard_red > 0.8 * ${toString W} * ${toString H}, f"the dashboard does not show: {dashboard_red} red pixels"

  '' + (if doorbellOnly then ''
    def ring(session=None):
        path = "/api/ha/doorbell"
        args = ""
        if session:
            path += "?session=" + session
            args = "--data-binary @/tmp/front.jpg"
        return json.loads(machine.succeed(
            f"curl -kfsS -X POST -H 'Authorization: Bearer {api}' {args} https://localhost:8443{path}"
        ))["session"]

    with subtest("an automation can interrupt the clock without a SIP account"):
        sway("grim -t jpeg /tmp/front.jpg")
        start_saver()
        session = ring()
        assert session and ring(session) == session
        retry(lambda _: cdp("/screensaver/doorbell", "document.querySelector('img')?.naturalWidth") == ${toString W}, timeout_seconds=20)
        retry(lambda _: red() > dashboard_red * 0.5, timeout_seconds=10)
        assert device("/api/ha/state")["screensaver"]["current"] == "clock"
        sway("grim /tmp/doorbell.png")
        machine.copy_from_machine("/tmp/doorbell.png", "")

    with subtest("dismissal discards the frame and late updates cannot reopen it"):
        touch(640, 400)
        retry(lambda _: stopped(), timeout_seconds=10)
        assert not ring(session)
        assert cdp("8000", "window.loadedAt") == loaded_at
        assert machine.succeed("curl -s -o /dev/null -w '%{http_code}' http://localhost:8080/api/doorbell/frame") == "204"

    with subtest("a lost camera or Home Assistant cannot leave the preview up"):
        session = ring()
        retry(lambda _: cdp("/screensaver/doorbell", "document.querySelector('img')?.hidden"), timeout_seconds=15)
        retry(lambda _: stopped(), timeout_seconds=40)
        assert not ring(session)
  '' else if weatherOnly then ''
    endpoint = "/api/ha/screensaver"
    weather_page = "/screensaver/weather"
    clock_visible = "Boolean(document.querySelector('#time')?.innerText && document.querySelector('#date')?.innerText)"
    row_visible = "Boolean(document.querySelector('#weather')?.getClientRects().length)"

    with subtest("the weather style starts as a clock without a reading"):
        assert "weather" in device("/api/ha/state")["screensaver"]["options"]
        device(endpoint, {"name": "weather"})
        start_saver()
        retry(lambda _: cdp(weather_page, clock_visible), timeout_seconds=30)
        assert cdp(weather_page, row_visible) is False
        opened = cdp(weather_page, "performance.timeOrigin")

    with subtest("Home Assistant sends freezing conditions to the open clock"):
        device(endpoint, {"weather": {"condition": "snowy", "temperature": 0, "unit": "°C"}})
        retry(lambda _: cdp(weather_page, row_visible), timeout_seconds=40)
        assert cdp(weather_page, "document.querySelector('#temperature').innerText") == "0°C"
        assert cdp(weather_page, "document.querySelector('#condition').innerText") in ("Snow", "Schnee")
        assert cdp(weather_page, "document.querySelector('#icon').getAttribute('href')") == "#snow"
        sway("grim /tmp/weather.png")
        machine.copy_from_machine("/tmp/weather.png", "")

    with subtest("an unavailable source hides the reading without reloading"):
        device(endpoint, {"weather": {}})
        retry(lambda _: cdp(weather_page, row_visible) is False, timeout_seconds=40)
        assert cdp(weather_page, clock_visible)
        assert cdp(weather_page, "performance.timeOrigin") == opened
        touch(640, 400)
        retry(lambda _: stopped(), timeout_seconds=15)

    with subtest("the plain clock ignores available weather"):
        device(endpoint, {"name": "clock", "weather": {"condition": "sunny", "temperature": 71, "unit": "°F"}})
        start_saver()
        retry(lambda _: cdp("/screensaver/clock", clock_visible), timeout_seconds=30)
        assert cdp("/screensaver/clock", row_visible) is False
        touch(640, 400)
        retry(lambda _: stopped(), timeout_seconds=15)
        assert cdp("8000", "window.loadedAt") == loaded_at
  '' else ''
    with subtest("the saver opens as its own window and covers the whole screen"):
        start_saver()
        wins = saver_windows()
        machine.log(f"windows with the saver up: {windows()}")
        assert len(wins) == 1, wins
        assert wins[0]["rect"]["width"] == ${toString W} and wins[0]["rect"]["height"] == ${toString H}, (
            f"the saver window is {wins[0]['rect']}, want the whole ${toString W}x${toString H} output"
        )
        assert red() == 0, "the dashboard still shows through the saver"

    with subtest("the CDP agents act on the dashboard, not the saver"):
        # The newest window is the first page Chromium lists, so an agent
        # that took the first page would navigate the saver.
        machine.succeed("timeout 5 sh -c 'echo http://127.0.0.1:8000/index.html#pushed > /var/lib/dashboard-assistant/nav.fifo'")
        retry(lambda _: (cdp("8000", "location.hash") or "") == "#pushed", timeout_seconds=30)
        assert "/screensaver/" in (cdp("/screensaver/", "location.href") or ""), "the saver window was navigated"

    with subtest("swipes are the saver's own and keep it showing"):
        touch(900, 400, 300, 400)   # left
        touch(300, 400, 900, 400)   # right
        touch(640, 400, 640, 100)   # up, but not from the bottom edge
        assert saver_active() and len(saver_windows()) == 1, "a swipe stopped the saver"
        assert cdp("8000", "window.taps") == 0, "the dashboard got a touch through the saver"

    with subtest("a tap stops it and leaves the dashboard as it was"):
        touch(640, 400)
        retry(lambda _: stopped(), timeout_seconds=15)
        machine.sleep(2)
        assert cdp("8000", "window.loadedAt") == loaded_at, "the dashboard was reloaded"
        assert red() >= dashboard_red, "the dashboard is not back in full"
        touch(640, 400)
        assert cdp("8000", "window.taps") == 1, "the next tap did not reach the dashboard"

    with subtest("a swipe up from the bottom edge stops it"):
        start_saver()
        touch(640, ${toString (H - 10)}, 640, 300)
        retry(lambda _: stopped(), timeout_seconds=15)

    with subtest("a tap after a failed stop request stops it"):
        start_saver()
        # The next stop request gets a 500, as when the agent is restarting.
        cdp("/screensaver/", "window._fetch = fetch; window.fetch = () => { window.fetch = window._fetch; return Promise.resolve(new Response(null, {status: 500})); }; true")
        touch(640, 400)
        assert saver_active(), "the failed stop request stopped the saver"
        touch(640, 400)
        retry(lambda _: stopped(), timeout_seconds=15)

    with subtest("a saver window out of sight is brought to the front"):
        # As when it took longer to come up than the agent waits: it lands on
        # its workspace with the dashboard in front, dimmed and without a bar.
        start_saver()
        sway("swaymsg workspace 1")
        retry(lambda _: focused_workspace() == "${saverWorkspace}", timeout_seconds=10)
        device("/api/ha/screensaver", {"active": False})
        retry(lambda _: stopped(), timeout_seconds=15)

    with subtest("a stop while the window is opened again leaves no window"):
        start_saver()
        # The window goes (the kiosk browser relaunched, say) and the agent
        # opens it again. The stop comes while it does.
        sway("swaymsg '[app_id=\"${saverAppIds}\"] kill'")
        machine.succeed("timeout 10 sh -c 'until pgrep -f \"saver-windo[w] open\" >/dev/null; do sleep 0.05; done'")
        device("/api/ha/screensaver", {"active": False})
        machine.sleep(8)
        assert stopped(), f"a saver came back after the stop: {windows()}, on {focused_workspace()}"

    with subtest("a saver whose window cannot open is counted off, and taps reach the dashboard"):
        # The kiosk browser does not answer, so there is nothing to open the
        # window in. Last: it stops the browser for a moment.
        taps = cdp("8000", "window.taps")
        machine.succeed("pkill -STOP -u kiosk -f chromium")
        device("/api/ha/screensaver", {"active": True})
        try:
            retry(lambda _: not saver_active(), timeout_seconds=20)
        finally:
            machine.succeed("pkill -CONT -u kiosk -f chromium")
        machine.sleep(5)
        assert stopped(), f"a saver showed: {windows()}, on {focused_workspace()}"
        touch(640, 400)
        assert cdp("8000", "window.taps") == taps + 1, "the tap did not reach the dashboard"
  '');
}
