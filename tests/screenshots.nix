# Screenshots for the website, taken in a VM so they can be retaken whenever a
# feature changes: `just screenshots` builds this and copies the PNGs into
# website/static/img/screenshots/{en,de}/.
#
# Not a check: it photographs rather than asserts, takes several minutes and
# needs ~6 GB of RAM, so it is a package (`nix build .#screenshots`) and stays
# out of `nix flake check` and the PR matrix.
#
# Two nodes, the real journey between them:
#
#   * `ha`: Home Assistant from nixpkgs, onboarded over its API, with the
#     integration installed at the version pinned by the
#     dashboard-assistant-integration flake input. Playwright's Chromium
#     photographs its pages (tests/screenshots/ha.py, PAGES).
#   * `device`: the image's own configuration. It is paired by address,
#     Home Assistant provisions its kiosk login, and the real kiosk session
#     (greetd, Sway, the bar, Chromium) signs in by itself. The one change is
#     Sway's backend: headless with the pixman renderer, because a VM has no GPU
#     to drive a display with. grim photographs that output.
#
# Hardware a VM does not have is faked where the daemon looks for it, so Home
# Assistant shows the entities a real device has (see `fakes` below).
#
# German: the device's region is switched to de-DE, which relaunches the kiosk
# with the German keyboard and a German browser, and Playwright runs with a
# de-DE locale. The integration ships English strings only, so its entity names
# stay English in both; everything around them follows the language.
{
  pkgs,
  version,
  integrationSrc,
  ...
}:
let
  lib = pkgs.lib;

  integration = pkgs.buildHomeAssistantComponent {
    owner = "ajfriesen";
    domain = "dashboard_assistant";
    version =
      (lib.importJSON "${integrationSrc}/custom_components/dashboard_assistant/manifest.json").version;
    src = integrationSrc;
  };

  haPython = pkgs.python3.withPackages (ps: [
    ps.playwright
    ps.websockets
  ]);
  haShots = pkgs.writeShellScriptBin "ha-shots" ''
    export PLAYWRIGHT_BROWSERS_PATH=${pkgs.playwright-driver.browsers}
    export PLAYWRIGHT_SKIP_VALIDATE_HOST_REQUIREMENTS=true
    exec ${haPython.interpreter} ${./screenshots/ha.py} "$@"
  '';

  # The device's screen, in logical pixels: a 7" 1024x600 panel, the size of
  # the website's other screenshots and of its tablet frame
  # (website/assets/css/custom.css, .da-tablet__screen).
  screen = "1024x600";

  # The faked btrfs root's filesystem id; any UUID does.
  fsid = "5c2b7f0e-9d1a-4c3e-8f6b-2a4d1e7c9b30";
in
pkgs.testers.runNixOSTest {
  name = "screenshots";

  node.specialArgs = {
    inherit version;
    impermanence = null;
  };

  nodes.ha = {
    virtualisation.memorySize = 3072;
    virtualisation.cores = 2;
    environment.systemPackages = [ haShots ];
    networking.firewall.allowedTCPPorts = [ 8123 ];

    services.home-assistant = {
      enable = true;
      customComponents = [ integration ];
      config = {
        homeassistant = {
          name = "Home";
          country = "DE";
          time_zone = "Europe/Berlin";
          unit_system = "metric";
          latitude = 52.52;
          longitude = 13.405;
          elevation = 34;
          # What the integration hands the device as Home Assistant's address,
          # so the kiosk signs in to a name the device can resolve.
          internal_url = "http://ha:8123";
        };
        # default_config without the parts that reach the internet or need
        # hardware; the screenshots need the frontend and the config panels.
        frontend = { };
        config = { };
        history = { };
        logbook = { };
        energy = { };
        sun = { };
      };
    };
  };

  nodes.device =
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
      environment.etc."screenshots/display-restore".source =
        config.dashboardAssistant.kiosk.displayRestore;
      environment.etc."screenshots/osk".source = config.dashboardAssistant.kiosk.osk;

      # Hardware a VM does not have, faked where the daemon looks for it
      # (daemon/sysstats.go, daemon/btrfs.go), so its entities appear:
      #   * a battery: the kernel's own test_power module, a Battery supply
      #     at 50 % under /sys/class/power_supply;
      #   * a sound card: snd-dummy, as in audio.nix;
      #   * a CPU temperature: a thermal zone, bound over /sys/class/thermal;
      #   * a btrfs root: the mount table and the filesystem's sysfs entry,
      #     bound over /proc/1/mounts and /sys/fs/btrfs.
      # The binds are in the daemon's mount namespace only; nothing else on the
      # node sees them. Sendspin and VNC need nothing: both are on by default.
      boot.kernelModules = [
        "test_power"
        "snd-dummy" # a sound card, for the audio output and input selects
        "btrfs" # so /sys/fs/btrfs exists to bind over
      ];
      # A board name and serial for Device info instead of QEMU's: the x86
      # board the hardware bench runs on.
      virtualisation.qemu.options = [
        "-smbios type=1,manufacturer=HARDKERNEL,product=ODROID-H2,serial=DA0123456789"
      ];
      environment.etc = {
        "screenshots/fake/thermal/thermal_zone0/type".text = "x86_pkg_temp\n";
        "screenshots/fake/thermal/thermal_zone0/temp".text = "47000\n";
        "screenshots/fake/mounts".text = "/dev/vda / btrfs rw,noatime,compress=zstd:1 0 0\n";
        "screenshots/fake/btrfs/${fsid}/devinfo/1/error_stats".text = ''
          write_errs 0
          read_errs 0
          flush_errs 0
          corruption_errs 0
          generation_errs 0
        '';
        "screenshots/fake/btrfs/${fsid}/devices/vda".text = "";
      };
      systemd.services.dashboard-assistant-daemon.serviceConfig.BindReadOnlyPaths = [
        "/etc/screenshots/fake/thermal:/sys/class/thermal"
        "/etc/screenshots/fake/mounts:/proc/1/mounts"
        "/etc/screenshots/fake/btrfs:/sys/fs/btrfs"
      ];

      # The real kiosk session, on a headless Sway: no GPU in a VM.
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

    start_all()

    # ------------------------------------------------------------------
    # The device's API, for the checks and the region switch below.
    # ------------------------------------------------------------------
    device.wait_for_unit("dashboard-assistant-daemon.service")
    api = device.wait_until_succeeds("cat /var/lib/dashboard-assistant/api-token").strip()

    def daemon(method, path, body=None):
        data = f"-H 'Content-Type: application/json' -d '{json.dumps(body)}'" if body is not None else ""
        return json.loads(device.succeed(
            f"curl -fsS -X {method} -H 'Authorization: Bearer {api}' {data} http://localhost:8081{path}"
        ))


    # ------------------------------------------------------------------
    # Home Assistant: onboarded, then the device paired by address.
    # ------------------------------------------------------------------
    ha.wait_for_unit("home-assistant.service")
    ha.wait_until_succeeds("curl -fsS http://localhost:8123/manifest.json", timeout=300)
    token = ha.succeed("ha-shots onboard").strip()

    ip = device.succeed("ip -4 -o addr show eth1 | awk '{print $4}' | cut -d/ -f1").strip()
    ha.succeed(f"ha-shots pair {token} {ip}")

    # Only now: the device closes pairing on the first use of its token, so
    # asking it anything before Home Assistant has paired would lock it out.
    with subtest("the device reports all its hardware"):
        info = daemon("GET", "/api/ha/info")
        missing = [k for k in ("has_battery", "has_temperature", "has_btrfs", "has_sendspin", "has_vnc") if not info.get(k)]
        assert not missing, f"Home Assistant would not show the entities for {missing}: {info}"

    # ------------------------------------------------------------------
    # The kiosk, signed in by the login Home Assistant provisioned.
    # ------------------------------------------------------------------
    uid = device.succeed("id -u kiosk").strip()
    run = f"/run/user/{uid}"

    def as_kiosk(cmd):
        return device.succeed(
            f"runuser -u kiosk -- env XDG_RUNTIME_DIR={run} WAYLAND_DISPLAY=wayland-1 "
            f"SWAYSOCK=$(ls -t {run}/sway-ipc.*.sock | head -1) {cmd}"
        )

    def cdp(expr):
        """Evaluate JS on the kiosk's Home Assistant page; None until there is one."""
        out = device.succeed(
            "ws=$(curl -fsS http://localhost:9222/json 2>/dev/null | jq -r "
            "'[.[] | select(.type==\"page\" and (.url | startswith(\"http://ha:8123/\")))][0].webSocketDebuggerUrl // empty') || true; "
            "[ -n \"$ws\" ] || exit 0; "
            f"jq -cn --arg e {json.dumps(expr)} "
            "'{id:1,method:\"Runtime.evaluate\",params:{expression:$e,returnByValue:true}}' "
            "| timeout 5 websocat -n1 \"$ws\" | jq -c '.result.result.value' || true"
        ).strip()
        return json.loads(out) if out else None

    def dashboard_ready(lang):
        """The dashboard is up, signed in, connected, and in this language."""
        def ready(_):
            state = cdp(
                "(() => { const h = document.querySelector('home-assistant')?.hass;"
                " return h && h.connection && h.connection.connected"
                " && !location.pathname.startsWith('/auth') ? h.language : null })()"
            )
            return state is not None and state.startswith(lang)
        try:
            retry(ready, timeout_seconds=300)
        except Exception:
            # What the screen shows instead, to see why: kept in the test's
            # output under debug/.
            device.succeed("install -d -m 0777 /tmp/shots /tmp/shots/debug")
            device.execute(
                f"runuser -u kiosk -- env XDG_RUNTIME_DIR={run} WAYLAND_DISPLAY=wayland-1 "
                f"grim /tmp/shots/debug/not-ready-{lang}.png"
            )
            device.execute("curl -s http://localhost:9222/json > /tmp/shots/debug/cdp-{lang}.json")
            device.copy_from_machine("/tmp/shots/debug", "")
            raise

    def settled(lang):
        """The dashboard is ready in a session that has stopped relaunching.

        Signing in relaunches the kiosk more than once (the login staged, the
        device rising into READY), and a relaunch is a new Sway that forgets
        the output mode set below. So wait until a session has lasted.
        """
        def started():
            return device.succeed("systemctl show greetd -p ActiveEnterTimestampMonotonic").strip()

        for _ in range(10):
            before = started()
            dashboard_ready(lang)
            device.sleep(20)
            if started() == before:
                return
        raise Exception("the kiosk keeps relaunching")

    def kiosk_screen():
        """Pin the output to the panel we photograph, and restart the bar for it."""
        device.wait_until_succeeds(f"ls {run}/sway-ipc.*.sock", timeout=120)
        as_kiosk("swaymsg output HEADLESS-1 mode ${screen} scale 1")
        as_kiosk("swaymsg exec /etc/screenshots/display-restore")
        device.sleep(10)  # the bar, then the dashboard re-laying itself out

    def shoot_device(lang):
        # grim runs as the kiosk user.
        device.succeed(f"install -d -m 0777 /tmp/shots /tmp/shots/{lang}")
        as_kiosk(f"grim /tmp/shots/{lang}/device-dashboard.png")
        as_kiosk("swaymsg exec /etc/screenshots/osk")
        device.wait_until_succeeds(
            f"runuser -u kiosk -- env SWAYSOCK=$(ls -t {run}/sway-ipc.*.sock | head -1) "
            "swaymsg -t get_tree | grep -q vboard"
        )
        device.sleep(5)  # the toggle docks and re-centres it
        as_kiosk(f"grim /tmp/shots/{lang}/device-keyboard.png")
        as_kiosk("swaymsg exec /etc/screenshots/osk")
        for name in ("device-dashboard", "device-keyboard"):
            device.copy_from_machine(f"/tmp/shots/{lang}/{name}.png", lang)

    def shoot_ha(lang, locale):
        ha.succeed(f"mkdir -p /tmp/shots/{lang}")
        # Copy whatever was written, a not-ready capture included, then fail.
        status, out = ha.execute(f"ha-shots shoot {token} {locale} /tmp/shots/{lang}")
        for path in out.split():
            ha.copy_from_machine(path, lang)
        assert status == 0, f"Home Assistant screenshots failed in {lang}, see the log"

    with subtest("English"):
        settled("en")
        kiosk_screen()
        shoot_device("en")
        shoot_ha("en", "en-US")

    with subtest("German"):
        # Relaunches the kiosk: the German keyboard, a German browser.
        daemon("POST", "/api/ha/region", {"timezone": "Europe/Berlin", "locale": "de-DE"})
        settled("de")
        kiosk_screen()
        shoot_device("de")
        shoot_ha("de", "de-DE")
  '';
}
