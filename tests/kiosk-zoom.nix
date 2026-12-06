# VM test for the kiosk's zoom (the Home Assistant Zoom number entity).
#
# Zoom has to be the browser's own page zoom, the one Ctrl +/- gives, not CSS
# `zoom` on the page. CSS zoom scales the content but leaves the viewport the
# size of the screen, so whatever sizes itself to the viewport (100vh, 100vw,
# a fixed dialog capped at the viewport height) is scaled a second time: at
# 150 % a Home Assistant dialog's buttons end up below the screen with no way
# to scroll to them, and at 80 % a fullscreen card fills only part of it
# (discussions #162 and #132).
#
# The page here is built the way those are: a dialog capped at the viewport
# with its button row (red) outside the scrolling body, and a card sized
# 100vw x 100vh (green). The test counts their pixels in a screenshot of the
# real kiosk session (Sway, headless with the pixman renderer, since a VM has
# no GPU) and drives zoom the way Home Assistant does, through the device API.
{
  pkgs,
  version,
  ...
}:
let
  page = ''
    <!doctype html>
    <meta name="viewport" content="width=device-width">
    <style>
      html, body { margin: 0; background: #fff; }
      #card { position: fixed; top: 0; left: 0; width: 100vw; height: 100vh; background: #00ff00; display: none; }
      #dialog { position: fixed; top: 50%; left: 50%; transform: translate(-50%, -50%);
                width: min(560px, 100vw); max-height: calc(100dvh - 32px);
                display: none; flex-direction: column; background: #ddd; }
      #dialog .body { overflow: auto; flex: 1; }
      #dialog .body div { height: 3000px; }
      #dialog .buttons { height: 48px; background: #ff0000; flex: none; }
    </style>
    <div id="card"></div>
    <div id="dialog"><div class="body"><div></div></div><div class="buttons"></div></div>
    <script>
      function show() {
        const m = location.hash.slice(1);
        card.style.display = m == "card" ? "block" : "none";
        dialog.style.display = m == "dialog" ? "flex" : "none";
      }
      addEventListener("hashchange", show);
      show();
    </script>
  '';
  site = pkgs.runCommand "kiosk-zoom-site" { inherit page; } ''
    mkdir $out
    echo "$page" > $out/index.html
    echo "$page" > $out/other.html
  '';

  # Counts the card's and the button row's pixels in a screenshot.
  count = pkgs.writeScript "count-pixels" ''
    #!${pkgs.python3.withPackages (ps: [ ps.pillow ])}/bin/python3
    import json, sys
    from PIL import Image
    im = Image.open(sys.argv[1]).convert("RGB")
    green = red = 0
    for r, g, b in im.get_flattened_data() if hasattr(im, "get_flattened_data") else im.getdata():
        if g > 240 and r < 20 and b < 20:
            green += 1
        elif r > 240 and g < 20 and b < 20:
            red += 1
    print(json.dumps({"card": green, "buttons": red}))
  '';
in
pkgs.testers.runNixOSTest {
  name = "kiosk-zoom";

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
      environment.etc."kiosk-zoom-test/count".source = count;

      # Two origins, the way a page list mixes Home Assistant with another site.
      systemd.services.site = {
        wantedBy = [ "multi-user.target" ];
        serviceConfig.ExecStart = "${pkgs.python3}/bin/python3 -m http.server 8000 --bind 127.0.0.1 --directory ${site}";
      };
      systemd.services.other-site = {
        wantedBy = [ "multi-user.target" ];
        serviceConfig.ExecStart = "${pkgs.python3}/bin/python3 -m http.server 8001 --bind 127.0.0.1 --directory ${site}";
      };

      services.greetd.settings =
        let
          command = lib.mkForce "env WLR_BACKENDS=headless WLR_RENDERER=pixman WLR_LIBINPUT_NO_DEVICES=1 ${config.dashboardAssistant.kiosk.session}";
        in
        {
          initial_session.command = command;
          default_session.command = command;
        };
    };

  testScript = ''
    import json

    machine.start()
    machine.wait_for_unit("site.service")
    machine.wait_for_unit("other-site.service")
    machine.wait_for_unit("dashboard-assistant-daemon.service")
    api = machine.wait_until_succeeds("cat /var/lib/dashboard-assistant/api-token").strip()

    uid = machine.wait_until_succeeds("id -u kiosk").strip()
    run = f"/run/user/{uid}"

    def as_kiosk(cmd):
        return machine.succeed(
            f"runuser -u kiosk -- env XDG_RUNTIME_DIR={run} WAYLAND_DISPLAY=wayland-1 "
            f"SWAYSOCK=$(ls -t {run}/sway-ipc.*.sock | head -1) {cmd}"
        )

    def cdp(expr):
        """Evaluate JS on the kiosk's page; None until there is one."""
        out = machine.succeed(
            "ws=$(curl -fsS http://127.0.0.1:9222/json 2>/dev/null | jq -r "
            "'[.[] | select(.type==\"page\" and (.url | test(\"^(chrome|devtools)\") | not))][0].webSocketDebuggerUrl // empty') || true; "
            "[ -n \"$ws\" ] || exit 0; "
            f"jq -cn --arg e {json.dumps(expr)} "
            "'{id:1,method:\"Runtime.evaluate\",params:{expression:$e,returnByValue:true}}' "
            "| timeout 5 websocat \"$ws\" | jq -c 'select(.id==1) | .result.result.value' | head -1 || true"
        ).strip()
        return json.loads(out) if out else None

    def kiosk_up():
        # Until a Sway answers: after a restart the old session's socket can
        # still be the newest one for a moment.
        machine.wait_until_succeeds(
            f"runuser -u kiosk -- env XDG_RUNTIME_DIR={run} "
            f"SWAYSOCK=$(ls -t {run}/sway-ipc.*.sock | head -1) swaymsg output HEADLESS-1 mode 1024x600 scale 1",
            timeout=180,
        )
        machine.wait_until_succeeds("curl -fsS http://127.0.0.1:9222/json | grep -q '\"page\"'", timeout=180)

    def zoom(percent):
        """Set the zoom the way Home Assistant does, through the device API."""
        machine.succeed(
            f"curl -fsS -X POST -H 'Authorization: Bearer {api}' -H 'Content-Type: application/json' "
            f"-d '{{\"percent\": {percent}}}' http://localhost:8081/api/ha/zoom"
        )

    def navigate(url):
        """Go to a page the way the daemon does, through the nav agent."""
        # Again until it lands: early on, the kiosk can still be starting or
        # relaunching, and a line written then goes nowhere.
        def there(_):
            if cdp("location.href") == url:
                return True
            machine.execute(f"timeout 2 sh -c 'echo {url} > /var/lib/dashboard-assistant/nav.fifo'")
            machine.sleep(2)
            return cdp("location.href") == url
        retry(there, timeout_seconds=120)

    def show(what):
        cdp(f"location.hash = '{what}'")

    def viewport_width():
        return cdp("innerWidth")

    def pixels(what):
        """The card's or the button row's pixels on screen, once they settle."""
        show("dialog" if what == "buttons" else what)
        machine.sleep(2)
        as_kiosk("grim /tmp/screen.png")
        return json.loads(machine.succeed("/etc/kiosk-zoom-test/count /tmp/screen.png"))[what]

    def at_zoom(percent):
        """Wait until the page has been zoomed: real zoom narrows the viewport."""
        want = round(1024 * 100 / percent)
        retry(lambda _: abs((viewport_width() or 0) - want) <= 2, timeout_seconds=30)

    kiosk_up()
    navigate("http://127.0.0.1:8000/index.html")
    card_unzoomed = pixels("card")
    buttons_unzoomed = pixels("buttons")
    assert card_unzoomed > 0 and buttons_unzoomed > 0, (
        f"the test page does not show: card {card_unzoomed}, buttons {buttons_unzoomed} pixels"
    )

    with subtest("at 150 % a dialog's buttons are still on screen"):
        zoom(150)
        # The whole row, at 1.5 times the size in both directions.
        want = 0.9 * buttons_unzoomed * 1.5 * 1.5
        seen = []
        def buttons_shown(_):
            seen.append(pixels("buttons"))
            return seen[-1] >= want
        try:
            retry(buttons_shown, timeout_seconds=30)
        except Exception:
            raise AssertionError(f"{seen[-1]} button pixels on screen, want {want:.0f}")

    with subtest("at 80 % a fullscreen card still fills the screen"):
        zoom(80)
        seen = []
        def card_fills(_):
            seen.append(pixels("card"))
            return seen[-1] >= 0.98 * card_unzoomed
        try:
            retry(card_fills, timeout_seconds=30)
        except Exception:
            raise AssertionError(f"the card covers {seen[-1]} pixels, {card_unzoomed} unzoomed")

    with subtest("the zoom follows to the next page"):
        navigate("http://127.0.0.1:8000/other.html")
        at_zoom(80)

    with subtest("and to another site"):
        navigate("http://127.0.0.1:8001/index.html")
        at_zoom(80)
        assert pixels("card") >= 0.98 * card_unzoomed

    with subtest("a change after the kiosk has sat idle still applies"):
        machine.sleep(60)
        zoom(125)
        at_zoom(125)

    with subtest("back to 100 %"):
        zoom(100)
        at_zoom(100)

    with subtest("the zoom comes back after the kiosk restarts"):
        zoom(150)
        at_zoom(150)
        machine.succeed("systemctl restart greetd")
        kiosk_up()
        at_zoom(150)
  '';
}
