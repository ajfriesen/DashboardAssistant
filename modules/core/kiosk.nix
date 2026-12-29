# Wayland kiosk: Sway locked to a single fullscreen Chromium, autostarted by
# greetd. Sway (not Cage) because we need wlr-layer-shell (the waybar button
# bar), floating + no_focus window rules (the vboard on-screen keyboard) and
# output power control — none of which Cage exposes.
#
# The launcher is state-aware: it asks the daemon (/api/state) which view to
# show — the waiting splash or the live dashboard.
{
  pkgs,
  lib,
  config,
  ...
}:
let
  autoLogin = config.dashboardAssistant.kiosk.autoLogin;
  vnc = config.dashboardAssistant.vnc;
  voice = config.dashboardAssistant.voice;
  intercom = config.dashboardAssistant.intercom;
  # On-screen keyboard, packaged from source (not in nixpkgs). See packages/vboard/.
  vboard = pkgs.callPackage ../../packages/vboard/vboard.nix { };
  # Fallback dashboard target if runtime.env is somehow missing. Normal config
  # lives in /var/lib/dashboard-assistant/runtime.env (HA_URL=...), written by
  # the daemon; see kioskUrls.
  # The .local name, matching defaultPages in daemon/pages.go — the bare
  # `homeassistant` this used to be resolves only where the LAN hands out a
  # search domain, while .local is answered by mDNS (services.avahi.nssmdns4,
  # modules/core/ha-api.nix). The flake's one-home-assistant-fallback check
  # keeps the two from drifting apart again.
  defaultUrl = "http://homeassistant.local:8123/";
  daemonBase = "http://localhost:8080";
  # Long-lived HA token staged by the daemon (config import / seed).
  tokenPath = "/var/lib/dashboard-assistant/token";
  # Set by the Off button after it DPMS-blanks the display; the wake agent
  # clears it and powers the display back on when input (e.g. a touch) arrives.
  displayOffFlag = "/var/lib/dashboard-assistant/display-off";
  # Reverse status channel: the daemon can only track power changes it commands
  # over its HA API, so anything that changes the panel in-session (Off button, wake-on-
  # touch, a session restart) must report the *actual* state here for the daemon
  # to republish — otherwise HA drifts out of sync. Best-effort, non-blocking:
  # timeout guards the rare window where the daemon isn't holding the FIFO open,
  # so reporting never wedges the caller. Read by watchDisplayState in the daemon.
  displayStateFifo = "/var/lib/dashboard-assistant/display-state.fifo";
  # Browser zoom: the daemon writes "zoom <pct>" to this FIFO (backing the HA
  # "Zoom" number entity) and persists the chosen level to zoomFile so the kiosk
  # can restore it after a session restart. See zoomAgent below.
  zoomFifo = "/var/lib/dashboard-assistant/zoom.fifo";
  zoomFile = "/var/lib/dashboard-assistant/zoom";
  # Dark/light mode: the daemon writes "theme <dark|light>" to this FIFO (backing
  # the HA "Dark mode" switch) and persists the choice to themeFile so the kiosk
  # can re-assert it after a navigation or a session restart. See themeAgent below.
  themeFifo = "/var/lib/dashboard-assistant/theme.fifo";
  themeFile = "/var/lib/dashboard-assistant/theme";
  # Display rotation: the daemon writes "rotate <deg>" to this FIFO (backing the
  # HA "Rotation" select) and persists the angle to rotationFile so the kiosk can
  # re-assert it at session start. Unlike zoom/theme (browser-level, over CDP),
  # rotation is a compositor-level Sway output transform. See rotationAgent below.
  rotationFifo = "/var/lib/dashboard-assistant/rotation.fifo";
  rotationFile = "/var/lib/dashboard-assistant/rotation";
  # Button bar: the daemon creates barHiddenFile while the HA "Button bar"
  # switch is off, then writes "restart" to the FIFO so barAgent relaunches the
  # bar, which reads the marker. Paths must match daemon/config.go.
  barFifo = "/var/lib/dashboard-assistant/bar.fifo";
  barHiddenFile = "/var/lib/dashboard-assistant/bar-hidden";
  # Screenshot: the daemon pokes the FIFO (it has no Wayland access of its own)
  # and the in-session grim agent answers with a frame at screenshotFile.
  #
  # The FIFO stays in the state dir — it is a tmpfiles-created pipe, so it costs
  # no writes. The FRAME does not: it is on tmpfs, because the daemon reads each
  # one once into memory (daemon/ha.go) and never needs it again, while the
  # capture rate belongs to a Home Assistant automation rather than to us. One
  # grab per 30s is ~860 MB/day, which would make the OS the biggest writer on
  # the device for a file a factory reset does not even bother deleting.
  # screenshotFile must match daemon/config.go's runtimeDir; the directory is
  # created by the daemon's RuntimeDirectory= (modules/core/daemon.nix).
  screenshotFifo = "/var/lib/dashboard-assistant/screenshot.fifo";
  screenshotFile = "/run/dashboard-assistant/screenshot.jpg";

  # Screen saver: the daemon writes "start <name>" / "stop" to this FIFO (idle
  # timeout, or the HA "Screen saver" switch). See screensaverAgent below.
  screensaverFifo = "/var/lib/dashboard-assistant/screensaver.fifo";
  reportDisplayState = pkgs.writeShellScript "ha-report-display-state" ''
    ${pkgs.coreutils}/bin/printf '%s\n' "$*" \
      | ${pkgs.coreutils}/bin/timeout 1 ${pkgs.coreutils}/bin/tee ${displayStateFifo} >/dev/null 2>&1 || true
  '';
  # Chromium's CDP endpoint; the port binds to loopback (127.0.0.1) by default.
  # Used both by the dev remote-debug flag and by token auto-login.
  cdpArgs = "--remote-debugging-port=9222 --remote-allow-origins=*";

  # The kiosk's two URLs, sourced by the launcher and the token injector so they
  # cannot drift apart:
  #   HA_URL     where Home Assistant lives. The token injector signs the browser
  #              in only on this origin, so the token never reaches another site.
  #   FIRST_PAGE the first page, the device's home: where it starts and where the
  #              Home button goes. Read from the page list Home Assistant sent
  #              (urls.json); before it sent one, Home Assistant itself, as in
  #              defaultPages (daemon/pages.go).
  # The daemon writes runtime.env when Home Assistant pairs; a seeded image bakes
  # HA_URL alone (seed.nix). DA_RUNTIME_ENV and DA_PAGES exist for the
  # kiosk-urls check.
  kioskUrls = pkgs.writeText "ha-kiosk-urls.sh" ''
    HA_URL="${defaultUrl}"
    if [ -r "''${DA_RUNTIME_ENV:-/var/lib/dashboard-assistant/runtime.env}" ]; then
      # shellcheck disable=SC1090
      . "''${DA_RUNTIME_ENV:-/var/lib/dashboard-assistant/runtime.env}"
    fi
    FIRST_PAGE=$(${lib.getExe pkgs.jq} -r '.[0].url // empty' \
      "''${DA_PAGES:-/var/lib/dashboard-assistant/urls.json}" 2>/dev/null || true)
    : "''${FIRST_PAGE:=$HA_URL}"
  '';

  # The locale Home Assistant set (daemon/region.go writes region.json), and
  # what follows from it. Sourced by the session (sessionStart), so Sway and the
  # on-screen keyboard start in the matching layout, and by the launcher, which
  # starts Chromium in it. A locale change restarts the whole session, so both
  # re-read it. Without a region.json the device is on en-US, which also undoes
  # an earlier locale after a factory reset.
  #   LOCALE              BCP 47 tag, e.g. de-DE
  #   LANGUAGE            the same for Chromium, which on Linux takes its UI
  #                       language from this (underscores, like gettext)
  #   XKB_DEFAULT_LAYOUT  Sway's keyboard layout; vboard injects physical
  #                       keycodes, so this is what decides the typed character
  #   VBOARD_LAYOUT       vboard's key labels, which assume that layout; the
  #                       vboard-layouts check (flake.nix) holds them to it
  # Only languages vboard has a layout for get one; the rest stay on US. So does
  # Russian, deliberately: the ru layout has no Latin letters, so URLs and
  # passwords could no longer be typed. DA_REGION exists for the kiosk-region
  # check.
  # Writes the device locale into Chromium's profile: $1 is its Preferences
  # file, LOCALE comes from regionEnv. Run by the launcher while the browser is
  # down; a profile not created yet is left for Chromium to seed.
  #
  # Both keys, because selected_languages is the one Chromium keeps: at startup
  # it rebuilds accept_languages from it, so writing accept_languages alone is
  # undone before the first page loads. Together they are navigator.language
  # and the Accept-Language header, which is what Home Assistant's frontend
  # picks its language from (the kiosk-region check).
  languagePrefs = pkgs.writeShellScript "ha-kiosk-language-prefs" ''
    prefs=$1
    [ -f "$prefs" ] || exit 0
    ${lib.getExe pkgs.jq} --arg l "$LOCALE" '.intl.accept_languages = $l | .intl.selected_languages = $l' \
      "$prefs" > "$prefs.tmp" && ${pkgs.coreutils}/bin/mv "$prefs.tmp" "$prefs" \
      || ${pkgs.coreutils}/bin/rm -f "$prefs.tmp"
  '';

  regionEnv = pkgs.writeText "ha-kiosk-region.sh" ''
    LOCALE=$(${lib.getExe pkgs.jq} -r '.locale // empty' \
      "''${DA_REGION:-/var/lib/dashboard-assistant/region.json}" 2>/dev/null || true)
    : "''${LOCALE:=en-US}"
    LANGUAGE=$(echo "$LOCALE" | ${pkgs.coreutils}/bin/tr - _)
    case "''${LOCALE%%-*}" in
      de) XKB_DEFAULT_LAYOUT=de VBOARD_LAYOUT=de ;;
      fr) XKB_DEFAULT_LAYOUT=fr VBOARD_LAYOUT=fr ;;
      sv) XKB_DEFAULT_LAYOUT=se VBOARD_LAYOUT=sv ;;
      *) XKB_DEFAULT_LAYOUT=us VBOARD_LAYOUT=en ;;
    esac
    export LOCALE LANGUAGE XKB_DEFAULT_LAYOUT VBOARD_LAYOUT
  '';

  kioskLauncher = pkgs.writeShellScript "ha-kiosk-launch" ''
    set -eu
    . ${kioskUrls}

    # Ask the daemon what to display. Fall back to SETUP if it is slow to start,
    # so a race never lands us on a blank screen.
    STATE=$(${lib.getExe pkgs.curl} -s --max-time 2 ${daemonBase}/api/state \
      | ${lib.getExe pkgs.jq} -r '.state' 2>/dev/null || echo SETUP)

    # Provisioning is seed-only (no on-screen wizard): an unprovisioned or
    # offline device shows the waiting splash until a seed file configures it.
    # Nothing on screen recovers the device either — that runs from Home Assistant.
    # The kiosk always starts on the first page. Asking the daemon also makes it
    # the current page, so Home Assistant's Page select agrees with the screen;
    # if the daemon does not answer, read the first page straight from the list.
    case "$STATE" in
      READY)
        URL=$(${lib.getExe pkgs.curl} -s --max-time 2 -X POST ${daemonBase}/api/nav \
          -H 'Content-Type: application/json' -d '{"dir":"start"}' \
          | ${lib.getExe pkgs.jq} -r '.url // empty' 2>/dev/null || true)
        : "''${URL:=$FIRST_PAGE}"
        ;;
      *) URL="${daemonBase}/waiting" ;;
    esac

    # Host<->guest clipboard when running under QEMU/SPICE: the vdagent virtio
    # port only exists in a VM, so this is a no-op on real hardware.
    if [ -e /dev/virtio-ports/com.redhat.spice.0 ]; then
      ${pkgs.spice-vdagent}/bin/spice-vdagent || true
    fi

    # Always open Chromium's CDP port. It binds to 127.0.0.1 only (loopback, not a
    # network exposure), and every waybar button (Config, Home, Prev/Next) plus the
    # auto-login token injector drives the running browser over it — so the on-screen
    # controls work even on a stable, unprovisioned device. set -f keeps the `*` in
    # --remote-allow-origins from glob-expanding during word splitting.
    set -f
    DEBUG_FLAGS="${cdpArgs}"

    # Chromium refuses to launch when its SingletonLock names a different host
    # ("profile in use by another computer") — which happens once the MAC-derived
    # hostname is assigned, or after an unclean shutdown leaves a stale lock. A
    # kiosk only ever runs one instance, so clearing the guard first is safe —
    # but only once that one instance is really gone. A kiosk relaunch restarts
    # greetd, which does not wait for the old session's browser to exit; one
    # slow to let go (seconds old, mid-autologin) still holds the profile's
    # databases and 127.0.0.1:9222, and a second browser on the same profile
    # tiles a "Profile error occurred" window per locked database beside the
    # dashboard. So: ask it to quit, give it a few seconds, then kill it.
    uid=$(${pkgs.coreutils}/bin/id -u)
    if ${pkgs.procps}/bin/pkill -TERM -u "$uid" -x chromium; then
      for _ in 1 2 3 4 5 6 7 8 9 10; do
        ${pkgs.procps}/bin/pgrep -u "$uid" -x chromium >/dev/null || break
        ${pkgs.coreutils}/bin/sleep 0.5
      done
      ${pkgs.procps}/bin/pkill -KILL -u "$uid" -x chromium || true
      # Bounded even after SIGKILL: a browser stuck in the kernel must not keep
      # the dashboard from coming back at all.
      for _ in 1 2 3 4 5 6 7 8 9 10; do
        ${pkgs.procps}/bin/pgrep -u "$uid" -x chromium >/dev/null || break
        ${pkgs.coreutils}/bin/sleep 0.5
      done
    fi

    # Explicit names (not a glob): `set -f` above disables pathname expansion.
    chromeProfile="''${XDG_CONFIG_HOME:-$HOME/.config}/chromium"
    rm -f "$chromeProfile/SingletonLock" "$chromeProfile/SingletonCookie" "$chromeProfile/SingletonSocket" 2>/dev/null || true

    # Browser cache in RAM. Chromium's HTTP cache and V8 code cache are the
    # heaviest repeat writers on this device after the journal: the HA frontend
    # revalidates its bundle continuously, and the code cache is rewritten
    # wholesale on every Chromium or Home Assistant version change. None of it is
    # worth keeping across a reboot — it re-fetches from a LAN Home Assistant in
    # under a second.
    #
    # XDG_CACHE_HOME rather than --disk-cache-dir: the flag relocates the HTTP
    # cache only, while this moves everything Chromium puts under ~/.cache in one
    # line, and it is scoped to this script's children so nothing else on the
    # system is affected.
    #
    # Under XDG_RUNTIME_DIR (/run/user/<uid>) rather than /tmp: it is tmpfs
    # either way, but the runtime dir is 0700 and owned by the session, whereas
    # /tmp is sticky and world-writable — a predictable path there is a
    # pre-created-by-someone-else problem waiting to happen. logind also tears
    # the runtime dir down with the session, so a cache cannot outlive the
    # browser that owns it. The :-/tmp fallback matches waybarStart below and
    # only ever fires outside a logind session; /tmp is still tmpfs thanks to
    # modules/core/flash-wear.nix, so even the fallback stays off the card.
    #
    # The PROFILE deliberately stays on disk (~/.config/chromium). It holds the
    # HA session: localStorage hassTokens, the frontend's service-worker
    # registration, CacheStorage and IndexedDB. tokenInjector below can rebuild
    # the token when autoLogin is on, but it cannot when autoLogin is off or no
    # token was ever staged — and re-registering the PWA every boot is a visible
    # first-paint regression on a Pi regardless. profile-sync-daemon is not the
    # answer either: it rsyncs the profile back to flash on a timer and at
    # shutdown, re-introducing exactly the writes this removes, and the shutdown
    # sync is the one that does not run on a dashboard somebody unplugs.
    #
    # --disk-cache-size below is the hard bound, and it is load-bearing: left
    # unset, Chromium sizes its cache from free space on the cache volume, which
    # on a tmpfs is most of RAM — i.e. the kiosk session's own cache becomes the
    # memory pressure that systemd-oomd (modules/core/memory.nix) then kills the
    # session for, in a loop. 64 MiB is many times the HA frontend bundle.
    #
    # Accepted trade: mesa_shader_cache moves to RAM too, so the v3d shader cache
    # is cold after every boot (~1s of extra compilation on first paint on a Pi).
    # A shader cache is write-once-read-many, the one workload flash is fine
    # with, but one env var beats a second knob. If first paint regresses
    # measurably, pin it back with MESA_SHADER_CACHE_DIR=$HOME/.cache/mesa.
    export XDG_CACHE_HOME="''${XDG_RUNTIME_DIR:-/tmp}/kiosk-cache"
    ${pkgs.coreutils}/bin/mkdir -p "$XDG_CACHE_HOME"

    # Chromium's language (regionEnv). LANGUAGE sets its UI language and Intl's
    # default; navigator.language, and so Home Assistant's frontend, follow the
    # profile's language list instead, which Chromium seeds once when it creates
    # the profile. So a later change is written into it while the browser is
    # down (it was stopped above).
    . ${regionEnv}
    ${languagePrefs} "$chromeProfile/Default/Preferences"

    # --disable-gpu-shader-disk-cache: Chromium's GPU shader caches (GPUCache,
    # DawnGraphiteCache, DawnWebGPUCache) live in the PROFILE, not under
    # XDG_CACHE_HOME, so the move above misses them. They are memory-mapped and
    # written back as the page uses them; with btrfs copy-on-write and DUP
    # metadata that came to 100–120 MiB an hour on a Pi 5 sitting on one
    # dashboard, against about 12 with them in RAM. Mesa's shader cache, in RAM
    # with the rest, still spares the recompile while the session lives.
    #
    # --hide-scrollbars: Chromium on Linux draws a classic scrollbar that stays
    # on screen whenever a page is taller than the display, which a dashboard
    # with a navigation bar card is on every view. The page still scrolls by
    # touch, wheel and keyboard; only the bar is gone.

    exec ${lib.getExe pkgs.chromium} \
      --app="$URL" \
      --no-first-run \
      --disable-infobars \
      --disable-pinch \
      --disable-session-crashed-bubble \
      --disk-cache-size=67108864 \
      --disable-gpu-shader-disk-cache \
      --overscroll-history-navigation=0 \
      --hide-scrollbars \
      --touch-events=enabled \
      --ozone-platform=wayland \
      --enable-features=UseOzonePlatform \
      --load-extension=${zoomExtension} \
      $DEBUG_FLAGS
  '';
  # NB: no --enable-wayland-ime / --wayland-text-input-version here. Those enable
  # the Wayland text-input (IME) protocol, which the old Stevia OSK needed — but
  # on Sway that path is broken: Chromium fires keydown yet never commits the
  # text into the field (swaywm/sway#8276). vboard doesn't use IME anyway — it
  # injects raw key events via /dev/uinput — so leaving these off lets Chromium
  # handle keys natively and the typed characters actually land.

  # Display power agent: the daemon (running as dashboard-assistant) can't reach Sway's
  # IPC socket under the kiosk user's 0700 runtime dir, so it writes "on"/"off"
  # to a shared FIFO and this in-session loop applies it via swaymsg. Backs the
  # HA "Display" light entity. The FIFO is created by tmpfiles (see below);
  # the outer sleep just avoids a busy loop if it's briefly missing.
  displayAgent = pkgs.writeShellScript "ha-display-agent" ''
    # Sway does not reap its exec'd children, so a kiosk restart orphans the
    # previous session's agent (pointing at a now-dead Sway socket) and it keeps
    # reading this shared FIFO. Two blocked readers on one FIFO are woken
    # alternately, so the daemon's commands split between them and every other
    # one is silently eaten by the dead agent — the classic "Off works but On
    # doesn't" symptom. Kill any earlier instance so we are the sole reader.
    for pid in $(${pkgs.procps}/bin/pgrep -f ha-display-agent); do
      [ "$pid" = "$$" ] || kill "$pid" 2>/dev/null || true
    done

    # Report the real power state once at startup: a session restart powers
    # outputs back on, so the daemon's optimistic state (and HA) must be resynced.
    init=$(${pkgs.sway}/bin/swaymsg -t get_outputs -r 2>/dev/null \
      | ${lib.getExe pkgs.jq} -r 'if any(.[]; .power) then "on" else "off" end' 2>/dev/null)
    [ -n "$init" ] && ${reportDisplayState} "$init"

    # Hold the FIFO open read-write for the whole session (fd 3). O_RDWR never
    # blocks on open and never sees EOF when a writer disconnects, so a reader is
    # always present and the daemon's non-blocking writes never race against a
    # reopen (which previously caused ENXIO and dropped commands). Same trick the
    # daemon uses for the reverse FIFO.
    exec 3<> /var/lib/dashboard-assistant/display.fifo
    # IFS=' ' (not empty) so the line splits into verb + argument — "bright 40"
    # becomes cmd=bright arg=40; "on"/"off" leave arg empty.
    while IFS=' ' read -r cmd arg <&3; do
      # Apply, then report the actual state back so HA reflects it — this also
      # covers commands that originate outside the HA API. Arm/disarm the wake-on-touch
      # flag here too (not just on the Off button), so an HA power-off also
      # lets the next touch re-power the display.
      case "$cmd" in
        # Power on, then put the backlight back: the compositor restoring the
        # output does not restore it, so without this the panel stays black
        # while everything reports success. See brightnessRestore.
        #
        # Twice, deliberately: sway 1.12 accepts the first `power on` (success
        # in the reply, power stays false in get_outputs) but never schedules
        # the output commit that would apply it — nothing reaches the DRM
        # driver until the next output reconfigure. Any output command
        # triggers that apply, and re-issuing the same one is the only kick
        # with no side effects (a transform poke would fight the rotation
        # feature). Verified on-device: on alone → stuck; on twice → panel up.
        on)  ${pkgs.sway}/bin/swaymsg 'output * power on'  >/dev/null 2>&1 || true
             ${pkgs.sway}/bin/swaymsg 'output * power on'  >/dev/null 2>&1 || true
             ${brightnessRestore} >/dev/null 2>&1 || true
             ${pkgs.coreutils}/bin/rm -f ${displayOffFlag} 2>/dev/null || true
             ${reportDisplayState} on  ;;
        off) ${pkgs.sway}/bin/swaymsg 'output * power off' >/dev/null 2>&1 || true
             ${pkgs.coreutils}/bin/touch ${displayOffFlag} 2>/dev/null || true
             ${reportDisplayState} off ;;
        # Absolute backlight level (0..100) from the HA brightness slider.
        # Recorded always, applied only when no screen saver has the panel
        # dimmed: then it is the level undim returns to.
        bright) ${brightnessSet} "$arg" >/dev/null 2>&1 || true
                ${reportDisplayState} bright "$arg" ;;
        # The screen saver's level, applied without recording it (see
        # brightnessDimmedFile), so the HA slider keeps showing the normal one.
        dim)   case "$arg" in ""|*[!0-9]*) continue ;; esac
               ${pkgs.coreutils}/bin/printf '%s\n' "$arg" > ${brightnessDimmedFile} 2>/dev/null || true
               ${brightnessApply} "$arg" >/dev/null 2>&1 || true ;;
        # Back to the recorded level. Sent whenever a saver may have gone, so
        # it does nothing unless something is dimmed.
        undim) if [ -e ${brightnessDimmedFile} ]; then
                 ${pkgs.coreutils}/bin/rm -f ${brightnessDimmedFile}
                 pct=$(${pkgs.coreutils}/bin/cat ${brightnessLevelFile} 2>/dev/null || echo 100)
                 case "$pct" in ""|*[!0-9]*) pct=100 ;; esac
                 ${brightnessApply} "$pct" >/dev/null 2>&1 || true
                 ${reportDisplayState} bright "$pct"
               fi ;;
      esac
    done
  '';

  # Wake-on-touch: wlroots does not re-power an output on input, so after the Off
  # button DPMS-blanks the display (and drops ${displayOffFlag}), this tails
  # libinput events and powers the display back on at the next input event, then
  # clears the flag. DPMS only blanks output — the touchscreen still emits events.
  # While the display is on (no flag) each event is just a cheap stat, so this
  # doesn't spam swaymsg during normal use. The kiosk user is in the `input`
  # group, so libinput can read /dev/input without root.
  wakeAgent = pkgs.writeShellScript "ha-wake-on-touch" ''
    # Same leak as the display agent: kill any orphan from a prior session so we
    # don't stack up a libinput reader per kiosk restart.
    for pid in $(${pkgs.procps}/bin/pgrep -f ha-wake-on-touch); do
      [ "$pid" = "$$" ] || kill "$pid" 2>/dev/null || true
    done

    # Tail libinput. On each real input event (touch/pointer/key — skip device
    # add/remove and other noise) report a touch to the daemon for the "seconds
    # since last touch" sensor, rate-limited to once a second so a drag doesn't
    # flood the FIFO. And if the display was blanked (flag set), power it on.
    last=0
    ${pkgs.libinput}/bin/libinput debug-events 2>/dev/null | while IFS= read -r ev; do
      case "$ev" in
        *TOUCH_*|*POINTER_*|*KEYBOARD_KEY*|*GESTURE_*|*SWITCH_*) ;;
        *) continue ;;
      esac
      printf -v now '%(%s)T' -1
      if [ "$now" != "$last" ]; then
        ${reportDisplayState} touch
        last=$now
      fi
      if [ -e ${displayOffFlag} ]; then
        # Twice for the sway 1.12 uncommitted-power-on quirk — see displayAgent.
        ${pkgs.sway}/bin/swaymsg 'output * power on' >/dev/null 2>&1 || true
        ${pkgs.sway}/bin/swaymsg 'output * power on' >/dev/null 2>&1 || true
        # Same as the display agent: the output comes back, the backlight does not.
        ${brightnessRestore} >/dev/null 2>&1 || true
        ${reportDisplayState} on
        ${pkgs.coreutils}/bin/rm -f ${displayOffFlag} 2>/dev/null || true
      fi
    done
  '';

  # Subscribe to Sway window events and force the browser back out of fullscreen
  # whenever it enters it — a fullscreen window would cover the floating OSK, so
  # keeping Chromium windowed keeps the keyboard (and the bottom bar) visible.
  # Disabling fullscreen emits a fullscreen_mode:0 event, so this doesn't loop.
  keepWindowed = pkgs.writeShellScript "ha-keep-windowed" ''
    ${pkgs.sway}/bin/swaymsg -t subscribe -m '[ "window" ]' | while IFS= read -r _ev; do
      case "$_ev" in
        *'"fullscreen_mode":1'* | *'"fullscreen_mode": 1'*)
          ${pkgs.sway}/bin/swaymsg '[app_id="chrom"] fullscreen disable' >/dev/null 2>&1 || true
          ;;
      esac
    done
  '';

  # OSK focus guard: vboard is an xdg-shell toplevel, so Sway focuses it on tap —
  # and `no_focus` only blocks auto-focus on map, not click/tap-to-focus. A tap
  # on a key would therefore move keyboard focus to vboard (which has no text
  # field), so the key it emits lands nowhere. This watches focus events and, the
  # instant vboard gains focus, hands keyboard focus straight back to Chromium.
  # The tap's pointer grab stays on vboard (Wayland keeps pointer + keyboard focus
  # separate), so the key still emits — but now into the focused browser. The
  # refocus targets app_id "chrom" (Chromium's --app id) and doesn't re-fire for
  # vboard, so there's no loop.
  oskFocusGuard = pkgs.writeShellScript "ha-osk-focus-guard" ''
    ${pkgs.sway}/bin/swaymsg -t subscribe -m '[ "window" ]' \
      | ${lib.getExe pkgs.jq} --unbuffered -r \
          'select(.change == "focus" and .container.app_id == "${oskAppId}") | "steal"' \
      | while IFS= read -r _; do
          ${pkgs.sway}/bin/swaymsg '[app_id="chrom"] focus' >/dev/null 2>&1 || true
        done
  '';

  # Token auto-login: the productionised `just inject-token`. When a token has
  # been staged (config import / seed / Home Assistant pairing), set localStorage
  # `hassTokens` on the HA page over the loopback CDP port and navigate to the app
  # root, which the app entrypoint consumes to log in (navigate to /, NOT reload:
  # the /auth/authorize login screen ignores hassTokens).
  #
  # It waits for its preconditions instead of racing them, because it has lost
  # that race both possible ways on real hardware:
  #
  #   - Reading the token once at startup meant a token staged later in the
  #     session (pairing completes a few seconds after boot) was never seen, and
  #     only a session restart could recover it.
  #   - Giving up after a fixed number of polls meant a cold Chromium that took
  #     two minutes to commit its first page on an SD card was never injected
  #     into, so the tablet sat on the login screen until someone rebooted it.
  #     Rebooting did not help, because the same race repeated.
  #
  # So: re-read the token and the URL every pass, and keep polling until the
  # session is genuinely logged in. A logged-out kiosk has nothing better to do,
  # and the cost is a loopback curl every couple of seconds. This also means the
  # kiosk restart after provisioning is now an optimisation rather than the thing
  # correctness depends on.
  tokenInjector = pkgs.writeShellScript "ha-token-inject" ''
    set -u

    # Same leak as the other agents: Sway does not reap its children, so every
    # kiosk restart left the previous injector running. On a device whose token
    # Home Assistant rejects, each one reloads the login page on its own
    # schedule. Kill any earlier instance so there is one.
    for pid in $(${pkgs.procps}/bin/pgrep -f ha-token-inject); do
      [ "$pid" = "$$" ] || kill "$pid" 2>/dev/null || true
    done

    # The HA origin (scheme://host[:port]) of HA_URL, so we only ever inject into
    # the HA page: not the daemon's setup/waiting pages, and not a home page on
    # another site, which must never be handed the token.
    origin_of() {
      scheme=''${1%%://*}
      rest=''${1#*://}
      printf '%s://%s' "$scheme" "''${rest%%/*}"
    }

    # Evaluate a JS expression on the first HA-origin CDP page and print its
    # value. Empty if there is no such page/target yet, which is the normal state
    # while Chromium is still starting.
    cdp_eval() {
      ws=$(${lib.getExe pkgs.curl} -s --max-time 2 http://localhost:9222/json 2>/dev/null \
        | ${lib.getExe pkgs.jq} -r --arg o "$origin" \
          '[.[] | select(.type=="page" and (.url | startswith($o)))][0].webSocketDebuggerUrl // empty' \
          2>/dev/null)
      [ -z "$ws" ] && return 1
      ${lib.getExe pkgs.jq} -cn --arg e "$1" \
          '{id:1,method:"Runtime.evaluate",params:{expression:$e,returnByValue:true}}' \
        | ${pkgs.coreutils}/bin/timeout 5 ${pkgs.websocat}/bin/websocat -n1 "$ws" 2>/dev/null \
        | ${lib.getExe pkgs.jq} -r '.result.result.value // empty' 2>/dev/null
    }

    token=""; origin=""; home=""; inject=""; ok=0; injects=0; delay=2

    while :; do
      new_token=$(${pkgs.coreutils}/bin/cat ${tokenPath} 2>/dev/null || true)
      if [ -z "$new_token" ]; then
        # Nothing staged yet, or not readable. Pairing may still be in flight, so
        # keep waiting rather than exiting: this is a normal state on a fresh box.
        ${pkgs.coreutils}/bin/sleep 5
        continue
      fi
      # Re-read every pass: provisioning rewrites runtime.env.
      . ${kioskUrls}
      new_origin=$(origin_of "$HA_URL")
      # Once signed in, land on the first page when it is a Home Assistant page
      # (a dashboard or one of its tabs), not on Home Assistant's default one:
      # signing in happens right after the kiosk starts there.
      case "$FIRST_PAGE" in
        "$new_origin" | "$new_origin"/*) new_home=$FIRST_PAGE ;;
        *)                               new_home="$new_origin/" ;;
      esac

      # Rebuild the payload only when the inputs actually change, so the steady
      # state is two loopback calls and no jq churn.
      if [ "$new_token" != "$token" ] || [ "$new_origin" != "$origin" ] || [ "$new_home" != "$home" ]; then
        token=$new_token
        origin=$new_origin
        home=$new_home
        # JSON-encode the token and the URL once so they are safe JS string literals.
        tokjson=$(${lib.getExe pkgs.jq} -cn --arg t "$token" '$t')
        homejson=$(${lib.getExe pkgs.jq} -cn --arg u "$home" '$u')
        inject='localStorage.setItem("hassTokens", JSON.stringify({access_token:'"$tokjson"',token_type:"Bearer",expires_in:315360000,expires:Date.now()+315360000000,refresh_token:"",clientId:null,hassUrl:location.origin})); location.replace('"$homejson"'); "injected"'
        ok=0; injects=0; delay=2
      fi

      # status = "<on-HA-origin>|<has-tokens>|<on-/auth/>".
      # Don't stop on the first "looks logged in": right after the inject the app
      # is briefly on the app root with tokens before it may bounce back to /auth
      # (mid OAuth redirect, or a boot-time hiccup). Require a few *consecutive*
      # logged-in reads so we only stop once it has genuinely settled, and
      # re-inject if it slips back to the login screen.
      st=$(cdp_eval 'String(location.origin==="'"$origin"'"?1:0)+"|"+(localStorage.getItem("hassTokens")?1:0)+"|"+(location.pathname.indexOf("/auth/")===0?1:0)') || st=""
      case "$st" in
        "")                        ok=0 ;;                                       # no page yet; keep waiting
        "1|1|0")                   ok=$((ok + 1)); [ "$ok" -ge 3 ] && exit 0 ;;   # settled on the dashboard
        "1|0|0" | "1|0|1" | "1|1|1")                                             # not logged in; (re)inject
          ok=0
          injects=$((injects + 1))
          cdp_eval "$inject" >/dev/null
          # A token HA rejects would otherwise become a page-load storm: it is
          # cleared on load, we see "not logged in" again, and we reload forever.
          # Back off so a bad token costs a request a minute, not one every 2s.
          if [ "$injects" -ge 10 ]; then delay=60
          elif [ "$injects" -ge 5 ]; then delay=15
          fi
          ;;
        *)                         ok=0 ;;                                       # not committed yet; wait
      esac
      ${pkgs.coreutils}/bin/sleep "$delay"
    done
  '';

  # Navigate the already-running kiosk browser to a URL (or reload it) via Chromium's loopback
  # CDP port (same mechanism as the token injector) — no relaunch, just a
  # top-level location change. The port is always open (see the launcher), so
  # this works regardless of provisioning state.
  cdpNav = pkgs.writeShellScript "ha-kiosk-nav" ''
    set -u
    url="$1"
    ws=$(${lib.getExe pkgs.curl} -s --max-time 2 http://localhost:9222/json 2>/dev/null \
      | ${lib.getExe pkgs.jq} -r '[.[] | select(.type=="page" and (.url | contains("/screensaver/") | not))][0].webSocketDebuggerUrl // empty' 2>/dev/null)
    if [ -z "$ws" ]; then exit 0; fi
    # "reload" (from the daemon's Pages.Reload) loads the current page again;
    # page URLs are always http(s), so it can never be one.
    if [ "$url" = reload ]; then
      expr="location.reload()"
    else
      expr="location.assign($(${lib.getExe pkgs.jq} -cn --arg u "$url" '$u'))"
    fi
    ${lib.getExe pkgs.jq} -cn --arg e "$expr" \
      '{id:1,method:"Runtime.evaluate",params:{expression:$e}}' \
      | ${pkgs.coreutils}/bin/timeout 5 ${pkgs.websocat}/bin/websocat "$ws" >/dev/null 2>&1 || true
  '';

  # The Home button: back to the first page. Through the daemon like Prev/Next,
  # so Home Assistant's Page select follows and the nav agent restores the
  # theme on the new page.
  navHome = pkgs.writeShellScript "ha-kiosk-nav-home" ''
    ${lib.getExe pkgs.curl} -s --max-time 3 -X POST ${daemonBase}/api/nav \
      -H 'Content-Type: application/json' -d '{"dir":"home"}' >/dev/null 2>&1 || true
  '';

  # Navigation agent: the daemon writes a target URL to the nav FIFO — on an HA
  # page select / Next / Prev, or the waybar Prev/Next buttons (which POST to the
  # daemon) — and this in-session loop navigates the browser there via cdpNav.
  # Held open read-write (fd 3) for the whole session and de-orphaned on start,
  # exactly like the display agent, so the daemon's writes never race a reopen.
  navAgent = pkgs.writeShellScript "ha-nav-agent" ''
    for pid in $(${pkgs.procps}/bin/pgrep -f ha-nav-agent); do
      [ "$pid" = "$$" ] || kill "$pid" 2>/dev/null || true
    done
    exec 3<> /var/lib/dashboard-assistant/nav.fifo
    while IFS= read -r url <&3; do
      [ -n "$url" ] && ${cdpNav} "$url" >/dev/null 2>&1 || true
      # A full navigation may drop the theme, so re-apply the saved dark-mode
      # choice to the freshly loaded page. Backgrounded (it waits for the new
      # document to commit) so it doesn't stall the next nav command. Zoom needs
      # nothing here: the zoom extension sets it on every navigation.
      ${themeRestore} >/dev/null 2>&1 &
    done
  '';

  # Screenshot agent: the HA "screenshot" button POSTs to the daemon, which (from
  # outside the Sway session, with no Wayland access) pokes this FIFO. grim then
  # grabs the whole output — bar, OSK and page, not just Chromium like the old CDP
  # capture — to a temp file, atomically renamed so the daemon never reads a
  # half-written frame. De-orphaned and held open read-write exactly like the nav
  # agent so the daemon's writes never race a reopen.
  screenshotAgent = pkgs.writeShellScript "ha-screenshot-agent" ''
    for pid in $(${pkgs.procps}/bin/pgrep -f ha-screenshot-agent); do
      [ "$pid" = "$$" ] || kill "$pid" 2>/dev/null || true
    done
    exec 3<> ${screenshotFifo}
    while IFS= read -r _ <&3; do
      if ${pkgs.grim}/bin/grim -t jpeg -q 70 \
          ${screenshotFile}.tmp >/dev/null 2>&1; then
        ${pkgs.coreutils}/bin/mv -f \
          ${screenshotFile}.tmp \
          ${screenshotFile} 2>/dev/null || true
      fi
    done
  '';

  # Apply an absolute browser zoom (percent) through the zoom extension
  # (kiosk-zoom/, loaded by the launcher). The zoom is the browser's own page
  # zoom, the one Ctrl +/- gives, not CSS `zoom` on the page: CSS zoom leaves the
  # viewport the size of the screen, so dialogs capped at the viewport height
  # overflowed it and fullscreen cards did not fill it (ADR 0020). The level is
  # posted to the page over Chromium's loopback CDP port, the same way as cdpNav;
  # the extension's content script passes it to its worker, which is what wakes
  # the worker after it has gone idle. The extension remembers the level and
  # sets it again on every navigation. Exits non-zero when there is no page
  # target yet, so callers can retry.
  cdpZoom = pkgs.writeShellScript "ha-kiosk-zoom" ''
    set -u
    pct="''${1:-}"
    case "$pct" in ""|*[!0-9]*) exit 0 ;; esac
    ws=$(${lib.getExe pkgs.curl} -s --max-time 2 http://localhost:9222/json 2>/dev/null \
      | ${lib.getExe pkgs.jq} -r '[.[] | select(.type=="page" and (.url | contains("/screensaver/") | not))][0].webSocketDebuggerUrl // empty' 2>/dev/null)
    if [ -z "$ws" ]; then exit 1; fi
    ${lib.getExe pkgs.jq} -cn --arg e "window.postMessage({type:'dashboard-assistant-zoom',percent:$pct},'*')" \
      '{id:1,method:"Runtime.evaluate",params:{expression:$e}}' \
      | ${pkgs.coreutils}/bin/timeout 5 ${pkgs.websocat}/bin/websocat "$ws" >/dev/null 2>&1 || true
  '';

  # Restore the persisted zoom level to the browser once at session start. The
  # extension keeps its own copy in the browser profile, but zoomFile is the
  # level Home Assistant set, so it wins. Waits for a page target to appear, then
  # re-applies a few times so the level sticks past the load. A missing file is
  # a no-op — nothing to restore.
  zoomRestore = pkgs.writeShellScript "ha-zoom-restore" ''
    set -u
    [ -r ${zoomFile} ] || exit 0
    z=$(${pkgs.coreutils}/bin/cat ${zoomFile} 2>/dev/null | ${pkgs.coreutils}/bin/tr -d '[:space:]')
    [ -n "$z" ] || exit 0
    applied=0
    i=0
    while [ "$i" -lt 60 ]; do
      i=$((i + 1))
      if ${cdpZoom} "$z"; then
        applied=$((applied + 1))
        # A few applies after the page is up settle it past the load, then stop.
        [ "$applied" -ge 3 ] && exit 0
      fi
      ${pkgs.coreutils}/bin/sleep 1
    done
  '';

  # Zoom agent: the daemon writes "zoom <pct>" to the zoom FIFO (backing the HA
  # "Zoom" number entity) and this in-session loop applies it immediately. Held
  # open read-write (fd 3) for the whole session and de-orphaned on start, exactly
  # like the display and nav agents, so the daemon's writes never race a reopen.
  zoomExtension = ./kiosk-zoom;

  zoomAgent = pkgs.writeShellScript "ha-zoom-agent" ''
    for pid in $(${pkgs.procps}/bin/pgrep -f ha-zoom-agent); do
      [ "$pid" = "$$" ] || kill "$pid" 2>/dev/null || true
    done
    exec 3<> ${zoomFifo}
    while IFS=' ' read -r cmd arg <&3; do
      case "$cmd" in
        zoom) ${cdpZoom} "$arg" >/dev/null 2>&1 || true ;;
      esac
    done
  '';

  # Flip Home Assistant's frontend between dark and light via Chromium's loopback
  # CDP port. HA has no OS-level theme hook we can drive; instead we dispatch its
  # own `settheme` frontend event with {dark:true|false}, which HA applies live
  # and persists to the logged-in user's settings (so it survives reloads). This
  # only touches the theme's dark mode, keeping whatever theme is selected. Exits
  # non-zero until the page and its `hass` object are ready, so callers can retry;
  # a no-op when the theme is already in the requested mode (avoids redundant saves).
  cdpTheme = pkgs.writeShellScript "ha-kiosk-theme" ''
    set -u
    mode="''${1:-}"
    case "$mode" in dark|light) ;; *) exit 0 ;; esac
    dark=false
    [ "$mode" = dark ] && dark=true
    ws=$(${lib.getExe pkgs.curl} -s --max-time 2 http://localhost:9222/json 2>/dev/null \
      | ${lib.getExe pkgs.jq} -r '[.[] | select(.type=="page" and (.url | contains("/screensaver/") | not))][0].webSocketDebuggerUrl // empty' 2>/dev/null)
    if [ -z "$ws" ]; then exit 1; fi
    expr="(function(){var el=document.querySelector('home-assistant');if(!el||!el.hass)return 'wait';if(el.hass.themes&&el.hass.themes.darkMode===$dark)return 'ok';el.dispatchEvent(new CustomEvent('settheme',{detail:{dark:$dark},bubbles:true,composed:true}));return 'ok';})()"
    val=$(${lib.getExe pkgs.jq} -cn --arg e "$expr" \
        '{id:1,method:"Runtime.evaluate",params:{expression:$e,returnByValue:true}}' \
      | ${pkgs.coreutils}/bin/timeout 5 ${pkgs.websocat}/bin/websocat -n1 "$ws" 2>/dev/null \
      | ${lib.getExe pkgs.jq} -r '.result.result.value // empty' 2>/dev/null)
    [ "$val" = ok ]
  '';

  # Re-assert the persisted theme on the browser. Used after a navigation and once
  # at session start. Waits for the page's `hass` object to be ready, then applies.
  # Only "dark" needs restoring — light is HA's default and it remembers the choice
  # itself — so a missing/light file is a no-op.
  themeRestore = pkgs.writeShellScript "ha-theme-restore" ''
    set -u
    [ -r ${themeFile} ] || exit 0
    t=$(${pkgs.coreutils}/bin/cat ${themeFile} 2>/dev/null | ${pkgs.coreutils}/bin/tr -d '[:space:]')
    [ "$t" = dark ] || exit 0
    i=0
    while [ "$i" -lt 60 ]; do
      i=$((i + 1))
      ${cdpTheme} dark && exit 0
      ${pkgs.coreutils}/bin/sleep 1
    done
  '';

  # Theme agent: the daemon writes "theme <dark|light>" to the theme FIFO (backing
  # the HA "Dark mode" switch) and this in-session loop applies it immediately.
  # Held open read-write (fd 3) for the whole session and de-orphaned on start,
  # exactly like the display, nav and zoom agents.
  themeAgent = pkgs.writeShellScript "ha-theme-agent" ''
    for pid in $(${pkgs.procps}/bin/pgrep -f ha-theme-agent); do
      [ "$pid" = "$$" ] || kill "$pid" 2>/dev/null || true
    done
    exec 3<> ${themeFifo}
    while IFS=' ' read -r cmd arg <&3; do
      case "$cmd" in
        theme) ${cdpTheme} "$arg" >/dev/null 2>&1 || true ;;
      esac
    done
  '';

  # Apply an absolute display rotation (degrees clockwise) as a Sway output
  # transform on every output. 0° maps to Sway's "normal"; the others pass
  # through unchanged. An unsupported value is ignored rather than handed to
  # swaymsg.
  #
  # Then map touchscreens and pen tablets to the output, so taps on a rotated
  # panel still land under the finger. Sway turns absolute input with the output
  # only once it is mapped to that output, and maps it by itself only when it
  # takes both for built in: the Pi's DSI panel and its touch controller, but
  # not a USB touchscreen on an HDMI screen, which stayed mapped to the whole
  # layout and kept its unrotated orientation. The type-wide rule also covers a
  # touchscreen plugged in later. With several outputs, the first one gets it.
  swayRotate = pkgs.writeShellScript "ha-kiosk-rotate" ''
    set -u
    case "''${1:-}" in
      0)   t=normal ;;
      90)  t=90 ;;
      180) t=180 ;;
      270) t=270 ;;
      *)   exit 0 ;;
    esac
    ${pkgs.sway}/bin/swaymsg output '*' transform "$t" >/dev/null 2>&1 || true
    out=$(${pkgs.sway}/bin/swaymsg -t get_outputs 2>/dev/null \
      | ${lib.getExe pkgs.jq} -r '[.[] | select(.active)][0].name // empty')
    if [ -n "$out" ]; then
      ${pkgs.sway}/bin/swaymsg input type:touch map_to_output "$out" >/dev/null 2>&1 || true
      ${pkgs.sway}/bin/swaymsg input type:tablet_tool map_to_output "$out" >/dev/null 2>&1 || true
    fi
  '';

  # Session start, in the one order that works: pin the output scale, re-assert
  # the persisted rotation, then start the bar, which sizes itself to the result.
  # As separate `exec` lines these ran in parallel and the bar could measure the
  # output before either change landed.
  #
  # The scale. Left to itself Sway picks 1 or 2, and it re-picks on every
  # rotation from the *rotated* height (2 needs an output at least 1200px tall,
  # and more than 192 DPI): the Touch Display 2, a 720x1280 panel at ~210 DPI,
  # got 2x in portrait and 1x in landscape, so rotating it halved the bar, its
  # text and the dashboard (#111). An explicitly set scale is never re-picked.
  # The compositor always comes up at 0°, so the scale Sway chose by now is the
  # panel's native one; any high-DPI output gets pinned at 1.5, the same size
  # in every orientation. 1.5 rather than 2 because the Touch Display 2 at 2x is
  # a 640x360 screen in landscape, too cramped for a dashboard; at 1.5 it is
  # 853x480, close to the original Touch Display. Ordinary outputs stay at 1.
  #
  # The rotation: a missing file or an empty/0°/invalid value is a no-op
  # (swayRotate ignores it). Unlike zoom/theme this needs no per-navigation
  # restore: an output transform is a compositor property, untouched by page loads.
  displayRestore = pkgs.writeShellScript "ha-display-restore" ''
    set -u
    ${pkgs.sway}/bin/swaymsg -t get_outputs 2>/dev/null \
      | ${lib.getExe pkgs.jq} -r '.[] | select(.active and .scale > 1) | .name' \
      | while read -r name; do
          ${pkgs.sway}/bin/swaymsg output "$name" scale 1.5 >/dev/null 2>&1 || true
        done
    if [ -r ${rotationFile} ]; then
      d=$(${pkgs.coreutils}/bin/cat ${rotationFile} 2>/dev/null | ${pkgs.coreutils}/bin/tr -d '[:space:]')
      ${swayRotate} "$d"
    fi
    exec ${waybarStart}
  '';

  # Rotation agent: the daemon writes "rotate <deg>" to the rotation FIFO (backing
  # the HA "Rotation" select) and this in-session loop applies it immediately.
  # Held open read-write (fd 3) for the whole session and de-orphaned on start,
  # exactly like the display, nav, zoom and theme agents.
  rotationAgent = pkgs.writeShellScript "ha-rotation-agent" ''
    for pid in $(${pkgs.procps}/bin/pgrep -f ha-rotation-agent); do
      [ "$pid" = "$$" ] || kill "$pid" 2>/dev/null || true
    done
    exec 3<> ${rotationFifo}
    while IFS=' ' read -r cmd arg <&3; do
      case "$cmd" in
        # Apply the transform, then relaunch the bar so its layout (labelled vs
        # compact) matches the new output width. Backgrounded so the agent loop
        # keeps reading the FIFO.
        rotate)
          # Close the OSK across a rotation: its geometry AND its font scale
          # (oskToggle picks GDK_DPI_SCALE at launch from the output width) are
          # both wrong for the new orientation. Deterministic close-and-retap
          # over mutating a live window — same philosophy as restarting waybar
          # below instead of reshaping it.
          ${pkgs.sway}/bin/swaymsg "[app_id=\"${oskAppId}\"] kill" >/dev/null 2>&1 || true
          ${swayRotate} "$arg" >/dev/null 2>&1 || true
          ${waybarStart} >/dev/null 2>&1 &
          ;;
      esac
    done
  '';

  # Button bar agent: the daemon writes "restart" to the bar FIFO after the HA
  # "Button bar" switch changes barHiddenFile, and this in-session loop
  # relaunches the bar, which shows or stays hidden by the marker. Held open
  # read-write and de-orphaned on start, exactly like the other agents.
  barAgent = pkgs.writeShellScript "ha-bar-agent" ''
    for pid in $(${pkgs.procps}/bin/pgrep -f ha-bar-agent); do
      [ "$pid" = "$$" ] || kill "$pid" 2>/dev/null || true
    done
    exec 3<> ${barFifo}
    while IFS=' ' read -r cmd <&3; do
      case "$cmd" in
        restart) ${waybarStart} >/dev/null 2>&1 & ;;
      esac
    done
  '';

  # The screen saver is its own window (docs/adr/0022): an app window of the
  # running kiosk browser, opened by `chromium --app=<saver page>`, which hands
  # the URL to the browser already running and exits. Sway assigns the window to
  # a workspace of its own (see swayConfig), so the dashboard on workspace 1 is
  # never touched: switching back shows it as it was, not reloaded.
  #
  # The window is only opened into a running kiosk browser: with none running,
  # `chromium --app` would start a bare browser of its own. Once the window is
  # there, a moment for its first paint, then the switch to its workspace.
  #
  # While a saver shows, `keep` opens its window again every 2s if it went
  # away, and brings it to the front if it came up out of sight (after `open`
  # gave up waiting for it). After a close, `sweep` takes away a window that
  # was still on its way: `chromium --app` hands the URL over and exits, and
  # the window comes up a moment later.
  #
  # Touches on the saver land in its page (daemon/web/screensaver.js), which
  # pages through photos on a swipe and asks the daemon to stop on a tap or a
  # swipe up from the bottom edge.
  saverWorkspace = "screensaver";
  saverAppIds = "__screensaver_"; # app_id chrome-localhost__screensaver_<name>-Default
  saverWindow = pkgs.writeShellScript "ha-kiosk-saver-window" ''
    set -u
    present() {
      ${pkgs.sway}/bin/swaymsg -t get_tree 2>/dev/null \
        | ${lib.getExe pkgs.jq} -e '[.. | objects | select((.app_id? // "") | contains("${saverAppIds}"))] | length > 0' >/dev/null
    }
    kill_saver() {
      present && ${pkgs.sway}/bin/swaymsg '[app_id="${saverAppIds}"] kill' >/dev/null 2>&1
    }
    in_front() {
      ${pkgs.sway}/bin/swaymsg -t get_workspaces 2>/dev/null \
        | ${lib.getExe pkgs.jq} -e '.[] | select(.focused) | .name == "${saverWorkspace}"' >/dev/null
    }
    case "''${1:-}" in
      open)
        # Another saver, say: the old window goes, the screen stays on its
        # workspace until the new one is there.
        kill_saver
        ${lib.getExe pkgs.curl} -sf --max-time 2 http://localhost:9222/json/version >/dev/null || exit 1
        ${lib.getExe pkgs.chromium} --ozone-platform=wayland \
          --app="${daemonBase}/screensaver/''${2:-}" >/dev/null 2>&1 &
        for _ in $(${pkgs.coreutils}/bin/seq 50); do
          present && break
          ${pkgs.coreutils}/bin/sleep 0.1
        done
        present || exit 1
        ${pkgs.coreutils}/bin/sleep 0.3
        ${pkgs.sway}/bin/swaymsg workspace ${saverWorkspace} >/dev/null
        ;;
      ensure)
        if present; then
          in_front || ${pkgs.sway}/bin/swaymsg workspace ${saverWorkspace} >/dev/null
        else
          exec "$0" open "''${2:-}"
        fi
        ;;
      keep)
        while ${pkgs.coreutils}/bin/sleep 2; do
          "$0" ensure "''${2:-}" || true
        done
        ;;
      close)
        kill_saver
        ${pkgs.sway}/bin/swaymsg workspace 1 >/dev/null 2>&1 || true
        ;;
      sweep)
        for _ in 1 2 3; do
          ${pkgs.coreutils}/bin/sleep 2
          kill_saver || true
        done
        ;;
    esac
  '';

  # Screen saver agent: the daemon writes "start <name>" / "stop" to the screen
  # saver FIFO and this in-session loop applies it, hiding the bottom bar while a
  # saver is up and bringing it back after. While a saver is up, saverWindow
  # keep runs in the background; after it, saverWindow sweep. Each runs in a
  # session of its own, and the next command kills its whole process group:
  # an `open` it started must not bring a window back after a stop.
  #
  # The saver page is the only thing that stops a saver on a tap (docs/adr/0022),
  # so a saver whose window does not open is reported off: the daemon would
  # otherwise keep the screen dimmed and the bar hidden with nothing on it to
  # tap. A session start means no saver, so it reports that to the daemon
  # first. De-orphaned and held open read-write exactly like the other agents
  # (the pgrep also catches a previous session's loop).
  screensaverAgent = pkgs.writeShellScript "ha-screensaver-agent" ''
    for pid in $(${pkgs.procps}/bin/pgrep -f ha-screensaver-agent); do
      [ "$pid" = "$$" ] || kill "$pid" 2>/dev/null || true
    done
    # And what a previous agent left running: keep would open its saver again.
    ${pkgs.procps}/bin/pkill -f ha-kiosk-saver-window || true
    ${reportDisplayState} saver off
    pidfile="''${XDG_RUNTIME_DIR:-/tmp}/ha-kiosk-waybar.pid"
    keep=""
    exec 3<> ${screensaverFifo}
    while IFS=' ' read -r cmd arg <&3; do
      [ -n "$keep" ] && kill -- -"$keep" 2>/dev/null
      keep=""
      case "$cmd" in
        start)
          old=$(${pkgs.coreutils}/bin/cat "$pidfile" 2>/dev/null)
          [ -n "$old" ] && kill "$old" 2>/dev/null || true
          if ${saverWindow} open "$arg"; then
            ${pkgs.util-linux}/bin/setsid ${saverWindow} keep "$arg" &
            keep=$!
          else
            ${saverWindow} close
            ${pkgs.util-linux}/bin/setsid ${saverWindow} sweep &
            keep=$!
            ${waybarStart} >/dev/null 2>&1 &
            ${reportDisplayState} saver off
          fi
          ;;
        stop)
          ${saverWindow} close
          ${pkgs.util-linux}/bin/setsid ${saverWindow} sweep &
          keep=$!
          ${waybarStart} >/dev/null 2>&1 &
          ;;
      esac
    done
  '';

  # Waybar Prev/Next: cycle the pushable page list. They POST to the daemon — the
  # single owner of the list and current index — which navigates the browser and
  # republishes the current page to HA, so the bar and the HA select stay in sync.
  pagePrev = pkgs.writeShellScript "ha-page-prev" ''
    ${lib.getExe pkgs.curl} -s --max-time 3 -X POST ${daemonBase}/api/nav \
      -H 'Content-Type: application/json' -d '{"dir":"prev"}' >/dev/null 2>&1 || true
  '';
  pageNext = pkgs.writeShellScript "ha-page-next" ''
    ${lib.getExe pkgs.curl} -s --max-time 3 -X POST ${daemonBase}/api/nav \
      -H 'Content-Type: application/json' -d '{"dir":"next"}' >/dev/null 2>&1 || true
  '';

  # Brightness backend, resolved once per session. There is no single "dim the
  # screen" on Linux — it depends on the panel — so a resolver detects which of
  # three tiers to use and stashes the choice in ${brightnessEnv}; brightnessSet
  # (driven by the HA brightness slider) reads that and acts. Detection
  # runs once because ddcutil probing is slow; per-set we only source a tiny file.
  #   backlight → /sys/class/backlight exists (internal eDP/tablet panel):
  #               brightnessctl, via the video-group udev rule.
  #   ddc       → external monitor speaking DDC/CI: ddcutil setvcp 10 (needs
  #               i2c-dev + the i2c group; see hardware.i2c below).
  #   software  → universal fallback: wl-gammarelay-rs dims the rendered output
  #               (not the backlight), so it works on any display / VM.
  # dashboardAssistant.kiosk.brightness.method forces a tier; "auto" (default) detects.
  brightnessMethod = config.dashboardAssistant.kiosk.brightness.method;
  brightnessEnv = "/var/lib/dashboard-assistant/brightness.env";
  # The last commanded level (0..100). brightness.env carries the backend and
  # device; this carries the value, because powering an output back on does not
  # restore it. On a panel with a real backlight, DPMS-off drives the backlight to
  # zero and `output * power on` does not drive it back, so the compositor
  # reports a live output that is physically black. Everything looked fine and
  # nothing worked: the display entity flipped to on, touch registered, and the
  # panel stayed dark until a brightness change happened to write a non-zero
  # value. So the level is persisted on every set and re-applied after power-on.
  brightnessLevelFile = "/var/lib/dashboard-assistant/brightness-level";
  # Present while a screen saver has the panel dimmed, holding the dimmed level.
  # It keeps the dim out of brightnessLevelFile: a slider move while dimmed is
  # recorded but not applied, a power-on re-applies the dim rather than the
  # normal level, and a session restart doesn't read the dimmed backlight back
  # as the new normal. In the state dir, not the runtime dir, so it outlives the
  # session that made it; the daemon's undim on start clears it.
  brightnessDimmedFile = "/var/lib/dashboard-assistant/brightness-dimmed";

  brightnessResolve = pkgs.writeShellScript "ha-brightness-resolve" ''
    set -u
    method="${brightnessMethod}"

    detect() {
      case "$1" in
        backlight | ddc | software) echo "$1"; return ;;
      esac
      # auto: a real backlight wins; else DDC/CI on an external panel; else
      # the software dimmer, which always works.
      if ${pkgs.coreutils}/bin/ls /sys/class/backlight/*/brightness >/dev/null 2>&1; then
        echo backlight; return
      fi
      if ${pkgs.ddcutil}/bin/ddcutil detect --brief 2>/dev/null \
        | ${pkgs.gnugrep}/bin/grep -q '^Display'; then
        echo ddc; return
      fi
      echo software
    }

    m=$(detect "$method")

    dev=""
    if [ "$m" = backlight ]; then
      dev=$(${pkgs.coreutils}/bin/basename \
        "$(${pkgs.coreutils}/bin/ls -d /sys/class/backlight/* | ${pkgs.coreutils}/bin/head -n1)")
    fi

    # The software dimmer needs a persistent gamma daemon on the session bus.
    if [ "$m" = software ]; then
      if ! ${pkgs.procps}/bin/pgrep -f wl-gammarelay-rs >/dev/null 2>&1; then
        ${pkgs.wl-gammarelay-rs}/bin/wl-gammarelay-rs run >/dev/null 2>&1 &
      fi
    fi

    ${pkgs.coreutils}/bin/printf 'METHOD=%s\nDEVICE=%s\n' "$m" "$dev" > ${brightnessEnv}

    # Read the current level from the hardware where possible (backlight, DDC);
    # software has no readback so assume full. Report it so the HA brightness
    # slider starts in sync after a session restart.
    #
    # Not when a screen saver left the panel dimmed: the hardware shows the dim,
    # so put the recorded level back instead. A new session has no saver up, and
    # this can't wait for the daemon's undim: the daemon sends it when the
    # screen saver agent reports in, which can be before the display agent holds
    # its FIFO, and then it is lost.
    init=100
    if [ -e ${brightnessDimmedFile} ]; then
      init=$(${pkgs.coreutils}/bin/cat ${brightnessLevelFile} 2>/dev/null || echo 100)
      case "$init" in ""|*[!0-9]*) init=100 ;; esac
      ${pkgs.coreutils}/bin/rm -f ${brightnessDimmedFile}
      # The software dimmer was just started above; give it a moment to take
      # its bus name, or the level is set on nothing.
      if [ "$m" = software ]; then
        i=0
        while [ "$i" -lt 30 ] && ! ${pkgs.systemd}/bin/busctl --user status rs.wl-gammarelay >/dev/null 2>&1; do
          i=$((i + 1))
          ${pkgs.coreutils}/bin/sleep 0.1
        done
      fi
      ${brightnessApply} "$init" >/dev/null 2>&1 || true
    else
      case "$m" in
      backlight)
        p=$(${pkgs.brightnessctl}/bin/brightnessctl -m -d "$dev" 2>/dev/null \
          | ${pkgs.coreutils}/bin/cut -d, -f4 | ${pkgs.coreutils}/bin/tr -d '%')
        [ -n "$p" ] && init=$p ;;
      ddc)
        # getvcp 10 -t prints: "VCP 10 C <cur> <max>"
        set -- $(${pkgs.ddcutil}/bin/ddcutil getvcp 10 -t 2>/dev/null)
        if [ "''${4:-}" != "" ] && [ "''${5:-0}" -gt 0 ] 2>/dev/null; then
          init=$(( $4 * 100 / $5 ))
        fi ;;
      esac
    fi
    ${pkgs.coreutils}/bin/printf '%s\n' "$init" > ${brightnessLevelFile} 2>/dev/null || true
    ${reportDisplayState} bright "$init"
  '';

  # Apply an absolute level (0..100) via whichever tier the resolver picked,
  # without recording it. A missing env file defaults to software so a set
  # before the resolver finishes still does something sane rather than erroring.
  brightnessApply = pkgs.writeShellScript "ha-brightness-apply" ''
    set -u
    METHOD=software
    DEVICE=""
    if [ -r ${brightnessEnv} ]; then
      # shellcheck disable=SC1091
      . ${brightnessEnv}
    fi
    pct=''${1:-}
    case "$pct" in ""|*[!0-9]*) echo "usage: $0 <0-100>" >&2; exit 2 ;; esac
    [ "$pct" -gt 100 ] && pct=100

    case "$METHOD" in
      backlight)
        ${pkgs.brightnessctl}/bin/brightnessctl -d "$DEVICE" set "''${pct}%" >/dev/null 2>&1 || true ;;
      ddc)
        ${pkgs.ddcutil}/bin/ddcutil setvcp 10 "$pct" >/dev/null 2>&1 || true ;;
      software)
        # wl-gammarelay Brightness is 0..1; floor at 0.10 so a touch-only kiosk
        # never dims to an unrecoverable black.
        if [ "$pct" -lt 10 ]; then
          val="0.10"
        else
          val=$(${pkgs.coreutils}/bin/printf '%d.%02d' $((pct / 100)) $((pct % 100)))
        fi
        ${pkgs.systemd}/bin/busctl --user -- \
          set-property rs.wl-gammarelay / rs.wl.gammarelay Brightness d "$val" >/dev/null 2>&1 || true ;;
    esac
  '';

  # Set a level: record it so brightnessRestore can put the panel back after a
  # power-on, and apply it unless a screen saver has the panel dimmed, in which
  # case it is the level undim returns to.
  brightnessSet = pkgs.writeShellScript "ha-brightness-set" ''
    set -u
    pct=''${1:-}
    case "$pct" in ""|*[!0-9]*) echo "usage: $0 <0-100>" >&2; exit 2 ;; esac
    [ "$pct" -gt 100 ] && pct=100
    ${pkgs.coreutils}/bin/printf '%s\n' "$pct" > ${brightnessLevelFile} 2>/dev/null || true
    [ -e ${brightnessDimmedFile} ] || ${brightnessApply} "$pct"
  '';

  # Re-apply the last commanded level. Called after every `output * power on`,
  # from both paths that can wake the panel (the HA switch via the display agent,
  # and wake-on-touch), because the compositor restoring the output does not
  # restore the backlight.
  #
  # Floors at 10 so waking never lands on an unrecoverable black: a kiosk dimmed
  # to zero and then blanked would otherwise wake to a screen that is on, drawing,
  # and invisible, with no on-screen way to fix it. Same reasoning as the software
  # dimmer's own floor.
  brightnessRestore = pkgs.writeShellScript "ha-brightness-restore" ''
    set -u
    pct=100
    if [ -r ${brightnessLevelFile} ]; then
      pct=$(${pkgs.coreutils}/bin/cat ${brightnessLevelFile} 2>/dev/null || echo 100)
    fi
    case "$pct" in ""|*[!0-9]*) pct=100 ;; esac
    [ "$pct" -lt 10 ] && pct=10
    ${brightnessSet} "$pct" >/dev/null 2>&1 || true
    ${reportDisplayState} bright "$pct"
    # A screen saver still up keeps its dim across a power cycle.
    if [ -e ${brightnessDimmedFile} ]; then
      dim=$(${pkgs.coreutils}/bin/cat ${brightnessDimmedFile} 2>/dev/null)
      case "$dim" in ""|*[!0-9]*) ;; *) ${brightnessApply} "$dim" >/dev/null 2>&1 || true ;; esac
    fi
  '';

  # On-screen keyboard toggle, driven by the ⌨ Keyboard button on the bar.
  # vboard has no auto-show and isn't a layer-shell surface, so we manage it by
  # hand: if its window is up, end it; otherwise launch it and dock it to
  # the bottom of the focused output — full width, ~40% tall, sitting just above
  # the 50px button bar. Sway floats/pins/never-focuses it via the app_id rules
  # in the session config (see swayConfig below); this only handles show/hide and
  # geometry. Detection and close go through Sway's tree so we never have to
  # guess the (wrapped) process name.
  oskAppId = "io.github.archisman-panigrahi.vboard";
  oskToggle = pkgs.writeShellScript "ha-osk-toggle" ''
    set -u
    app='${oskAppId}'
    present=$(${pkgs.sway}/bin/swaymsg -t get_tree \
      | ${lib.getExe pkgs.jq} -r --arg a "$app" \
        '[.. | objects | select(.app_id? == $a)] | length')
    if [ "''${present:-0}" != "0" ]; then
      # End the process, not just the window: asked to close, vboard hides
      # itself while it has a tray icon and keeps running, and the next launch
      # only shows that instance again, with the font and geometry of the
      # orientation it first opened on (#126).
      pid=$(${pkgs.sway}/bin/swaymsg -t get_tree \
        | ${lib.getExe pkgs.jq} -r --arg a "$app" \
          '[.. | objects | select(.app_id? == $a)][0].pid // empty')
      if [ -n "$pid" ]; then
        ${pkgs.coreutils}/bin/kill "$pid" 2>/dev/null || true
      else
        ${pkgs.sway}/bin/swaymsg "[app_id=\"$app\"] kill" >/dev/null 2>&1 || true
      fi
      exit 0
    fi

    # Output geometry up front: the launch itself depends on the width now.
    geom=$(${pkgs.sway}/bin/swaymsg -t get_outputs \
      | ${lib.getExe pkgs.jq} -r \
        '[.[] | select(.focused)][0].rect | "\(.x) \(.y) \(.width) \(.height)"')
    # shellcheck disable=SC2086
    set -- $geom
    ox=$1; oy=$2; ow=$3; oh=$4

    # vboard persists whatever geometry sway last forced on it (settings.conf,
    # written on destroy) and maps at that stale size next time — an orientation
    # change in between makes the first frame land wrong. Start clean; the dock
    # logic below decides the geometry every time anyway.
    ${pkgs.coreutils}/bin/rm -f "$HOME/.config/vboard/settings.conf"

    # vboard's key grid is as wide as its labels need: about 900px at its
    # built-in 19px key font, which fits a 960px landscape logical width but
    # overflows the 853px of a Touch Display 2 in landscape (at the 1.5 scale
    # displayRestore pins) and the 600px of a 1024x600 panel in portrait. GTK
    # ignores a resize below that minimum and the keyboard hangs off the
    # screen. At 10px the grid needs 516px. (vboard opens at its natural width,
    # 763px with its header unfolded, and folds the header right after: from
    # then on the grid sets the minimum.) The font is a CSS pixel size, immune
    # to GDK_DPI_SCALE (points only, tried and disproven on-device), so our
    # vboard package patches it to honour VBOARD_FONT_PX. Applied only on
    # outputs too narrow for the full-size keys, so wide landscape outputs keep
    # them. The Touch Display 2 in portrait (480px) is still too narrow even at
    # 10px (#126).
    if [ "$ow" -lt 900 ]; then
      VBOARD_FONT_PX=10 ${vboard}/bin/vboard >/dev/null 2>&1 &
    else
      ${vboard}/bin/vboard >/dev/null 2>&1 &
    fi

    # Wait for the window to map, then size and dock it. Poll briefly; give up
    # quietly if it never appears so a stray tap can't wedge the bar. `bar` is the
    # waybar height (keep in sync with waybarConfig), so the OSK sits just above it.
    bar=50
    i=0
    while [ "$i" -lt 50 ]; do
      i=$((i + 1))
      up=$(${pkgs.sway}/bin/swaymsg -t get_tree \
        | ${lib.getExe pkgs.jq} -r --arg a "$app" \
          '[.. | objects | select(.app_id? == $a)] | length')
      if [ "''${up:-0}" != "0" ]; then
        # vboard's keys carry CSS min-heights, so the keyboard has a hard minimum
        # height (5 rows + suggestion bar). Read the height it actually mapped at
        # and never force the window shorter than that, or the bottom key row gets
        # clipped inside the too-short surface. On tall enough outputs the 40%
        # target wins; on small screens the natural height does.
        nh=$(${pkgs.sway}/bin/swaymsg -t get_tree \
          | ${lib.getExe pkgs.jq} -r --arg a "$app" \
            '[.. | objects | select(.app_id? == $a)][0].rect.height // 0')
        kh=$(( oh * 2 / 5 ))
        if [ "''${nh:-0}" -gt "$kh" ]; then kh=$nh; fi
        ky=$(( oy + oh - kh - bar ))
        # vboard maps at its natural width, with its header's extra controls
        # still showing, and folds them right after (app.py). A resize that
        # lands before the fold is refused, since the window cannot yet be that
        # narrow, and nothing would ask again once it can (#126). So ask until
        # Sway's container takes the width, for up to 2s.
        j=0
        while [ "$j" -lt 10 ]; do
          j=$((j + 1))
          ${pkgs.sway}/bin/swaymsg \
            "[app_id=\"$app\"] resize set width ''${ow}px height ''${kh}px, move absolute position ''${ox}px ''${ky}px" \
            >/dev/null 2>&1 || true
          ${pkgs.coreutils}/bin/sleep 0.2
          kw=$(${pkgs.sway}/bin/swaymsg -t get_tree \
            | ${lib.getExe pkgs.jq} -r --arg a "$app" \
              '[.. | objects | select(.app_id? == $a)][0].rect.width // 0')
          [ "''${kw:-0}" -le "$ow" ] && break
        done
        # Width analogue of the nh clamp: GTK refuses a resize below the grid's
        # minimum. If the surface still mapped wider than the output, center it
        # so the overflow clips evenly on both edges instead of eating the whole
        # right-hand side of the keyboard.
        nw=$(${pkgs.sway}/bin/swaymsg -t get_tree \
          | ${lib.getExe pkgs.jq} -r --arg a "$app" \
            '[.. | objects | select(.app_id? == $a)][0].rect.width // 0')
        if [ "''${nw:-0}" -gt "$ow" ]; then
          kx=$(( ox + (ow - nw) / 2 ))
          ${pkgs.sway}/bin/swaymsg \
            "[app_id=\"$app\"] move absolute position ''${kx}px ''${ky}px" \
            >/dev/null 2>&1 || true
        fi
        exit 0
      fi
      ${pkgs.coreutils}/bin/sleep 0.1
    done
  '';

  # Bottom bar. waybar is a wlr-layer-shell client on the "bottom" layer with an
  # exclusive zone, so Sway reserves the strip and tiles Chromium into the space
  # above it — no manual splitting. The OSK stays on the "top" layer, so it still
  # overlays the bar when it pops. Power and brightness are controlled from Home
  # Assistant (the HA Display light), so the bar only carries navigation and the
  # keyboard toggle. Each button is a custom module whose on-click runs a command
  # as the kiosk user.
  #
  # Nothing here reconfigures the device, and nothing new should. This is a wall
  # panel that guests touch, so every button has to be safe in the hands of someone
  # who is not the owner. There used to be a ⚙ Config button opening a panel that
  # printed the API token and could roll the system back and reboot it; recovery
  # now runs from Home Assistant, behind the device token (docs/adr/0014). The sponsor page carries a read-only
  # device-info view, which is as far as on-screen introspection goes.
  # Sponsor button artwork. Referenced straight out of the website's brand/
  # directory rather than copied, so the bar can never drift from the shipped
  # mark. This is the one place a raster beats the SVGs: it is the only *square*
  # official asset, and the two SVGs cannot stand in for it — favicon.svg's
  # .plate/.tile classes are defined nowhere in the repo (it renders black
  # standalone) and mark-wide.svg is a 64x40 lockup. At 180px source for a 26px
  # slot there is resolution to spare. waybar can load SVG here if a square one
  # ever lands: its wrapper sets GDK_PIXBUF_MODULE_FILE to a librsvg
  # loaders.cache that registers image/svg+xml.
  sponsorLogo = ../../website/static/brand/apple-touch-icon-180.png;

  # "Remote access" marker, shown while VNC is on so people at the device know
  # someone may be watching. The VNC agent (modules/core/vnc.nix) sets the flag
  # file and sends SIGRTMIN+9, which makes waybar re-run this script. Empty
  # output hides the module.
  vncIndicator = pkgs.writeShellScript "ha-kiosk-vnc-indicator" ''
    [ -e "''${XDG_RUNTIME_DIR:-/tmp}/ha-vnc-on" ] && echo "$1" || true
  '';
  vncModule =
    label:
    lib.optionalString vnc.enable ''
      "custom/vnc": {
        "exec": "${vncIndicator} '${label}'",
        "signal": 9,
        "interval": "once",
        "tooltip": false
      },
    '';
  vncModuleRef = lib.optionalString vnc.enable ''"custom/vnc", '';

  # Voice assistant button (modules/core/voice.nix): a microphone whose colour
  # is the assistant's state, and a tap starts a request without the wake
  # word (or ends one that is listening). `da-voice-agent bar` prints one JSON
  # line per state, with an empty text while the assistant is off, which hides
  # the button. Icon-only on both bars: the labelled bar has no width to spare
  # (see waybarStart), and the colour says what a label would.
  # The agent hides the button while voice is off by printing an empty text.
  # Waybar only hides a module whose formatted output is empty, and the icon in
  # "format" never is: without hide-empty-text the button showed with voice off
  # (kiosk-bar counts the pills).
  voiceModule = lib.optionalString voice.enable ''
    "custom/voice": {
      "exec": "${lib.getExe voice.agent} bar",
      "return-type": "json",
      "format": "🎙",
      "hide-empty-text": true,
      "on-click": "${lib.getExe voice.agent} ptt",
      "tooltip": false
    },
  '';
  voiceModuleRef = lib.optionalString voice.enable ''"custom/voice", '';

  # Call button (licensed/intercom.nix, docs/adr/0026): opens the dialer.
  # `da-dialer bar` prints the 📞 button while the intercom is idle and an empty text
  # otherwise (ringing, in a call, or the intercom off), which hides the button
  # as for the voice button above. Icon-only on both bars.
  callModule = lib.optionalString intercom.enable ''
    "custom/call": {
      "exec": "${lib.getExe intercom.dialer} bar",
      "return-type": "json",
      "format": "{}",
      "hide-empty-text": true,
      "on-click": "${lib.getExe intercom.dialer}",
      "tooltip": false
    },
  '';
  callModuleRef = lib.optionalString intercom.enable ''"custom/call", '';

  # The labelled bar, in each language it speaks. waybarStart picks one by the
  # device locale (regionEnv), which Home Assistant sets; a locale change
  # restarts the session, so the bar follows it. The compact bar has no words.
  # The sponsor page's hint names the Home button: keep web/i18n.json's
  # sponsor.home_hint in step with these.
  barLabels = {
    en = {
      remote = "Remote access";
      keyboard = "Keyboard";
      home = "Home";
      prev = "Prev";
      next = "Next";
    };
    de = {
      remote = "Fernzugriff";
      keyboard = "Tastatur";
      home = "Start";
      prev = "Zurück";
      next = "Weiter";
    };
  };
  labelledBar =
    lang: l:
    pkgs.writeText "ha-kiosk-waybar${lib.optionalString (lang != "en") "-${lang}"}.json" ''
      {
        "layer": "bottom",
        "position": "bottom",
        "height": 50,
        "modules-left": ["custom/home"],
        "modules-center": ["custom/prev", "custom/sponsor", "custom/next"],
        "modules-right": [${vncModuleRef}${callModuleRef}${voiceModuleRef}"custom/kbd"],
        ${vncModule "●  ${l.remote}"}
        ${callModule}
        ${voiceModule}
        "custom/kbd": {
          "format": "⌨  ${l.keyboard}",
          "tooltip": false,
          "on-click": "${oskToggle}"
        },
        "custom/home": {
          "format": "🏠  ${l.home}",
          "tooltip": false,
          "on-click": "${navHome}"
        },
        "custom/prev": {
          "format": "◀  ${l.prev}",
          "tooltip": false,
          "on-click": "${pagePrev}"
        },
        "custom/sponsor": {
          "format": " ",
          "tooltip": false,
          "on-click": "${cdpNav} ${daemonBase}/sponsor"
        },
        "custom/next": {
          "format": "${l.next}  ▶",
          "tooltip": false,
          "on-click": "${pageNext}"
        }
      }
    '';
  waybarConfig = labelledBar "en" barLabels.en;
  waybarConfigDe = labelledBar "de" barLabels.de;

  # Compact variant of the bar. Same modules and on-click actions as
  # waybarConfig, but icon-only formats and tighter pills (the "compact" name is
  # a CSS class on the bar window, see waybarStyle): on a narrow output the
  # labelled buttons don't fit, and waybar can't wrap to a second row, so they
  # would run off the right-hand edge and take the Keyboard button with them.
  # waybarStart picks this config by output width, not rotation. Keep the module
  # set / on-click handlers in sync with waybarConfig above — only the "format"
  # strings differ here.
  waybarConfigCompact = pkgs.writeText "ha-kiosk-waybar-compact.json" ''
    {
      "name": "compact",
      "layer": "bottom",
      "position": "bottom",
      "height": 50,
      "modules-left": ["custom/home"],
      "modules-center": ["custom/prev", "custom/sponsor", "custom/next"],
      "modules-right": [${vncModuleRef}${callModuleRef}${voiceModuleRef}"custom/kbd"],
      ${vncModule "●"}
      ${callModule}
      ${voiceModule}
      "custom/kbd":     { "format": "⌨", "tooltip": false, "on-click": "${oskToggle}" },
      "custom/home":    { "format": "🏠", "tooltip": false, "on-click": "${navHome}" },
      "custom/prev":    { "format": "◀", "tooltip": false, "on-click": "${pagePrev}" },
      "custom/sponsor": { "format": " ", "tooltip": false, "on-click": "${cdpNav} ${daemonBase}/sponsor" },
      "custom/next":    { "format": "▶", "tooltip": false, "on-click": "${pageNext}" }
    }
  '';

  waybarStyle = pkgs.writeText "ha-kiosk-waybar.css" ''
    * {
      font-family: sans-serif;
      font-size: 18px;
      min-height: 0;
    }
    window#waybar {
      background: #101520;
      color: #ffffff;
    }
    #custom-home,
    #custom-prev,
    #custom-sponsor,
    #custom-next,
    #custom-kbd {
      padding: 0 16px;
      margin: 5px;
      background-color: #1e2633;
      border-radius: 10px;
    }
    #custom-home:active,
    #custom-prev:active,
    #custom-sponsor:active,
    #custom-next:active,
    #custom-kbd:active {
      /* background-color, not the `background` shorthand: the shorthand resets
         background-image to none, which would blank the sponsor mark for as
         long as a finger was on it (and :active outranks #custom-sponsor). */
      background-color: #33415a;
    }
    /* Sponsor button: the Dashboard Assistant mark, in place of the ❤ glyph
       that used to live here.

       That heart pulsed via `animation` on `font-size`. GTK3 has no `transform`
       so the original comment reached for font-size as the fallback, but it is
       the most expensive property available to animate: every frame invalidates
       text layout, so Pango reshapes and re-rasterises the glyph 60 times a
       second, forever. On a Pi 5 that cost 46% of one core — 41,000 CPU-seconds
       in 25 hours, 620 of them in waybar's own [pango] fontcon thread, for a bar
       whose five labels are static strings. It was a real source of dashboard
       lag and it read as intermittent only because wlroots stops frame callbacks
       while the output is DPMS-off, parking GTK's frame clock along with the
       animation. So it burned a core precisely while someone was looking at it.

       A background-image costs nothing to hold still. If a pulse is ever wanted
       back, animate `opacity` — and note that with the image in place font-size
       would burn exactly the same CPU while changing nothing visible at all.

       min-width/min-height keep the module box steady so the mark never shoves
       Prev/Next sideways; the pill background comes from the shared rule above,
       which keeps this button looking like its four neighbours. Sized 26px into
       the 50px bar (see the OSK offset note keyed to that height). */
    /* Remote access marker: not a button, so no :active state, and red so it
       reads as a warning rather than as one more control. */
    #custom-vnc {
      padding: 0 16px;
      margin: 5px;
      background-color: #b91c1c;
      border-radius: 10px;
    }
    /* Voice assistant button: the pill's colour is the assistant's state. */
    #custom-voice {
      padding: 0 16px;
      margin: 5px;
      background-color: #1e2633;
      border-radius: 10px;
    }
    #custom-voice.listening { background-color: #2563eb; }
    #custom-voice.processing { background-color: #7c3aed; }
    #custom-voice.responding { background-color: #059669; }
    #custom-voice.error { background-color: #b91c1c; }
    /* Call button: the intercom's dialer, shown while the intercom is idle. */
    #custom-call {
      padding: 0 16px;
      margin: 5px;
      background-color: #1e2633;
      border-radius: 10px;
    }
    #custom-sponsor {
      padding: 0 20px;
      min-width: 32px;
      min-height: 32px;
      background-image: url("${sponsorLogo}");
      background-repeat: no-repeat;
      background-position: center;
      background-size: 26px 26px;
    }
    /* Compact bar (waybarConfigCompact): icon-only pills, packed tight enough
       that all six (with the Remote access marker) fit a 360px-wide output,
       the Touch Display 2 in its native portrait orientation at scale 2. */
    window#waybar.compact #custom-home,
    window#waybar.compact #custom-prev,
    window#waybar.compact #custom-next,
    window#waybar.compact #custom-kbd,
    window#waybar.compact #custom-vnc,
    window#waybar.compact #custom-call,
    window#waybar.compact #custom-voice {
      padding: 0 10px;
      margin: 5px 3px;
    }
    window#waybar.compact #custom-sponsor {
      padding: 0 8px;
      margin: 5px 3px;
    }
  '';

  # (Re)start the bottom bar with the config matching the output's width: the
  # labelled bar where it fits, the compact icon-only bar otherwise. Width, not
  # rotation: the width is what the bar has to fit into, and rotation alone
  # misjudges panels that are natively portrait. The Touch Display 2 is one
  # (720x1280, and Sway scales it 2x), so unrotated it is a 360px-wide screen
  # that the rotation check took for landscape (#110). The width is Sway's
  # logical one, after transform and scale, the same number oskToggle reads.
  # The labelled bar needs all of 800px with the Remote access marker showing
  # (tests/kiosk-bar.nix measures it), which the original Touch Display has.
  # Called via `exec` for the initial launch and backgrounded from
  # rotationAgent on a live rotation change, after the new transform is set.
  #
  # Kill any previous bar via a PID file, not `pkill`: nixpkgs wraps waybar, so
  # the live process is `.waybar-wrapped`, which `pkill -x waybar` never matches
  # (that left orphaned bars stacking on every rotation). `exec` keeps this
  # shell's PID, so $$ recorded here is the waybar PID the next launch kills.
  #
  # Every launch comes through here, so this is where the HA "Button bar"
  # switch takes effect: while barHiddenFile exists it stops the old bar and
  # starts none, and drops the PID file so nothing signals a stale PID.
  waybarStart = pkgs.writeShellScript "ha-kiosk-waybar-start" ''
    set -u
    pidfile="''${XDG_RUNTIME_DIR:-/tmp}/ha-kiosk-waybar.pid"
    if [ -r "$pidfile" ]; then
      old=$(${pkgs.coreutils}/bin/cat "$pidfile" 2>/dev/null)
      [ -n "''${old:-}" ] && kill "$old" 2>/dev/null || true
    fi
    if [ -e ${barHiddenFile} ]; then
      ${pkgs.coreutils}/bin/rm -f "$pidfile"
      exit 0
    fi
    echo $$ > "$pidfile"

    # Unknown width falls back to compact: it fits anywhere.
    width=$(${pkgs.sway}/bin/swaymsg -t get_outputs 2>/dev/null \
      | ${lib.getExe pkgs.jq} -r '[.[] | select(.focused)][0].rect.width // 0')
    . ${regionEnv}
    if [ "''${width:-0}" -ge 800 ] 2>/dev/null; then
      case "''${LOCALE%%-*}" in
        de) cfg=${waybarConfigDe} ;;
        *) cfg=${waybarConfig} ;;
      esac
    else
      cfg=${waybarConfigCompact}
    fi
    exec ${pkgs.waybar}/bin/waybar -c "$cfg" -s ${waybarStyle}
  '';

  # A locked-down single-app Sway config: no keybindings (so touch users can't
  # escape the kiosk), no decorations, XWayland off (Chromium is Wayland-native).
  swayConfig = pkgs.writeText "ha-kiosk-sway.conf" ''
    output * bg #101520 solid_color
    default_border none
    default_floating_border none
    xwayland disable
    seat * hide_cursor 5000
    ${config.dashboardAssistant.kiosk.extraSwayConfig}

    # A fullscreen window covers floating surfaces (the OSK) and the bottom bar,
    # so keep Chromium windowed. Its --app windows use app_id
    # "chrome-<url>-Default", so match "chrom" broadly. This catches the
    # fullscreen-at-map case; the watcher below catches later requests.
    for_window [app_id="chrom"] fullscreen disable, border none

    # The screen saver is an app window of the same browser, on a workspace of
    # its own so it covers the whole screen and leaves the dashboard as it is
    # (see saverWindow, docs/adr/0022).
    assign [app_id="${saverAppIds}"] workspace ${saverWorkspace}

    # Belt-and-suspenders: some Chromium/HA fullscreen requests arrive *after*
    # the window maps, which for_window can't catch — so watch window events and
    # immediately un-fullscreen the browser whenever it goes fullscreen. Keeps
    # it a tiled screen-filling window so the floating OSK stays visible.
    exec ${keepWindowed}

    # Hand keyboard focus back to Chromium whenever a tap on the OSK steals it,
    # so the emitted keystrokes always land in the browser (see oskFocusGuard).
    exec ${oskFocusGuard}

    # On-screen keyboard: vboard, a normal GTK3 window toggled by the ⌨ button on
    # the bar (it has no auto-show). It injects keystrokes via /dev/uinput at the
    # kernel level; a tap on it steals keyboard focus (Sway focuses toplevels on
    # click, which no_focus doesn't prevent), so oskFocusGuard above bounces focus
    # back to the browser and the key lands there. Because vboard is a plain
    # toplevel (not a layer-shell surface), pin it ourselves: float it, keep it
    # sticky and borderless. no_focus still helps by stopping it grabbing focus
    # when it first maps. The toggle script sizes and docks it on launch.
    no_focus [app_id="${oskAppId}"]
    for_window [app_id="${oskAppId}"] floating enable, sticky enable, border none

    # Applies display on/off requests from the daemon (HA "Display" light).
    exec ${displayAgent}

    # Navigates the browser when a page is pushed/cycled (HA select + Next/Prev,
    # or the waybar Prev/Next buttons).
    exec ${navAgent}

    # Grabs a whole-screen JPEG (grim) when the daemon pokes the screenshot FIFO,
    # backing the HA screenshot/image entity.
    exec ${screenshotAgent}

    # Applies browser zoom changes from the HA "Zoom" number entity, and
    # restores the persisted level to the browser once it has loaded at startup.
    exec ${zoomAgent}
    exec ${zoomRestore}

    # Applies dark/light changes from the HA "Dark mode" switch, and re-asserts
    # a persisted dark theme once the dashboard has loaded at startup.
    exec ${themeAgent}
    exec ${themeRestore}

    # Applies display-rotation changes from the HA "Rotation" select. At session
    # start, pins the output scale, re-asserts the persisted angle (the
    # compositor comes up at 0°) and then starts the bottom button bar, which
    # reserves an exclusive zone so Chromium tiles into the space above it.
    exec ${rotationAgent}
    exec ${displayRestore}

    # Shows or hides the bottom button bar (the HA "Button bar" switch).
    exec ${barAgent}

    # Shows/hides the screen saver (idle timeout or the HA "Screen saver" switch).
    exec ${screensaverAgent}

    # Re-powers the display on the next input event after the Off button blanks it.
    exec ${wakeAgent}
    ${lib.optionalString voice.enable ''
      # The voice assistant's avatar, on the overlay layer while a request is
      # under way (packages/overlays/da-voice-overlay, docs/adr/0019).
      exec ${lib.getExe voice.overlay}''}
    ${lib.optionalString intercom.enable ''
      # The intercom's ring screen, on the overlay layer while a call rings or
      # is under way (licensed/da-intercom-overlay, docs/adr/0023).
      exec ${lib.getExe intercom.overlay}''}
    ${lib.optionalString vnc.enable ''
      # Runs wayvnc while Home Assistant has VNC switched on (modules/core/vnc.nix).
      exec ${vnc.agent}''}

    # Detect the brightness backend once (backlight / DDC / software) and stash
    # it for the Dim/Brighter buttons before the bar can be tapped.
    exec ${brightnessResolve}

    ${lib.optionalString autoLogin ''
      # Auto-login: inject the staged HA token once the dashboard loads.
      exec ${tokenInjector}''}

    # The dashboard/kiosk browser (--app; fills the single Sway workspace).
    exec ${kioskLauncher}
  '';

  # dbus-run-session gives the whole session a bus, which vboard needs to
  # register its Gtk.Application on (and for its tray, if any); greetd starts it
  # as the kiosk user with no login prompt.
  # sessionStart reads the locale first, so Sway's keyboard layout and every
  # child of the session (vboard, the launcher) inherit it.
  sessionStart = pkgs.writeShellScript "ha-kiosk-session" ''
    . ${regionEnv}
    exec ${pkgs.dbus}/bin/dbus-run-session -- ${pkgs.sway}/bin/sway --config ${swayConfig}
  '';
  sessionCommand = "${sessionStart}";
in
{
  options.dashboardAssistant.kiosk.autoLogin = lib.mkOption {
    type = lib.types.bool;
    default = true;
    description = ''
      Auto-log the kiosk into Home Assistant with the long-lived token staged at
      ${tokenPath} (from config import / seed). When a token is present an
      in-session helper injects it over the loopback CDP port (sets localStorage
      hassTokens, navigates to the app root); no token means the injector is a
      no-op. The CDP port itself is always open (the waybar buttons need it), so
      disabling this only turns off the token injection.
    '';
  };

  # The two bottom bars, for tests that read a button's commands from them.
  # The session's Sway config, for tests that check what the session starts.
  options.dashboardAssistant.kiosk.swayConfig = lib.mkOption {
    type = lib.types.package;
    internal = true;
    readOnly = true;
  };

  options.dashboardAssistant.kiosk.waybarConfigs = lib.mkOption {
    type = lib.types.attrsOf lib.types.path;
    internal = true;
    readOnly = true;
  };

  # Lines for the session's Sway config, ahead of everything it starts. Only
  # for the dev VM (modules/vm.nix), which picks its screen size this way.
  options.dashboardAssistant.kiosk.extraSwayConfig = lib.mkOption {
    type = lib.types.lines;
    default = "";
    internal = true;
    description = "Extra lines for the kiosk's Sway config. Dev VM only.";
  };

  # Exposed so a flake check can assert on the flags the browser is launched
  # with. tests/first-boot.nix force-disables greetd (no GPU — it crash-loops and
  # buries the signals that test is about), so no VM test can ever exercise the
  # Chromium command line, and kioskLauncher is a let-bound derivation that is
  # otherwise invisible from `config`. Losing the cache flags would therefore be
  # undetectable until a customer's SD card wore out. internal + readOnly: this
  # is an assertion surface, not a knob.
  options.dashboardAssistant.kiosk.launcher = lib.mkOption {
    type = lib.types.package;
    internal = true;
    readOnly = true;
    description = "The Chromium kiosk launcher script, for checks to inspect.";
  };

  options.dashboardAssistant.kiosk.urls = lib.mkOption {
    type = lib.types.package;
    internal = true;
    readOnly = true;
    description = "The shell snippet that resolves the kiosk's HA_URL and FIRST_PAGE, for checks to run.";
  };

  options.dashboardAssistant.kiosk.region = lib.mkOption {
    type = lib.types.package;
    internal = true;
    readOnly = true;
    description = "The shell snippet that turns the device locale into the kiosk's language and keyboard layout, for checks to run.";
  };

  options.dashboardAssistant.kiosk.languagePrefs = lib.mkOption {
    type = lib.types.package;
    internal = true;
    readOnly = true;
    description = "The script that writes the device locale into Chromium's profile, for checks to run.";
  };

  options.dashboardAssistant.kiosk.session = lib.mkOption {
    type = lib.types.package;
    internal = true;
    readOnly = true;
    description = "The script greetd starts the kiosk session with, for checks to inspect.";
  };

  options.dashboardAssistant.kiosk.displayRestore = lib.mkOption {
    type = lib.types.package;
    internal = true;
    readOnly = true;
    description = "The session-start script that pins the output scale, restores the rotation and starts the bar, for checks to run.";
  };

  options.dashboardAssistant.kiosk.osk = lib.mkOption {
    type = lib.types.package;
    internal = true;
    readOnly = true;
    description = "The on-screen keyboard toggle behind the bar's Keyboard button, for checks to run.";
  };

  options.dashboardAssistant.kiosk.displayAgent = lib.mkOption {
    type = lib.types.package;
    internal = true;
    readOnly = true;
    description = "The in-session agent that applies display power and brightness commands, for checks to run.";
  };

  options.dashboardAssistant.kiosk.brightnessResolve = lib.mkOption {
    type = lib.types.package;
    internal = true;
    readOnly = true;
    description = "The session-start script that picks the brightness backend and reads the level back, for checks to run.";
  };

  options.dashboardAssistant.kiosk.rotate = lib.mkOption {
    type = lib.types.package;
    internal = true;
    readOnly = true;
    description = "The script that applies a display rotation, at session start and from the rotation agent, for checks to run.";
  };

  options.dashboardAssistant.kiosk.nav = lib.mkOption {
    type = lib.types.package;
    internal = true;
    readOnly = true;
    description = "The script that points the running kiosk browser at a URL, or reloads it, for checks to run.";
  };

  options.dashboardAssistant.kiosk.bar = lib.mkOption {
    type = lib.types.package;
    internal = true;
    readOnly = true;
    description = "The script that (re)starts the bottom button bar, for checks to run.";
  };

  options.dashboardAssistant.kiosk.brightness.method = lib.mkOption {
    type = lib.types.enum [
      "auto"
      "backlight"
      "ddc"
      "software"
    ];
    default = "auto";
    description = ''
      Which backend the Dim/Brighter buttons use to change screen brightness.
      "auto" (default) detects it once per session: a real backlight
      (/sys/class/backlight) → brightnessctl; else an external monitor speaking
      DDC/CI → ddcutil; else a software gamma dimmer (wl-gammarelay-rs) that
      dims the rendered output and works anywhere. Force a specific tier when
      auto-detection guesses wrong for a particular panel.
    '';
  };

  config = {
    dashboardAssistant.kiosk.launcher = kioskLauncher;
    dashboardAssistant.kiosk.waybarConfigs = {
      labelled = waybarConfig;
      labelled-de = waybarConfigDe;
      compact = waybarConfigCompact;
    };
    dashboardAssistant.kiosk.urls = kioskUrls;
    dashboardAssistant.kiosk.region = regionEnv;
    dashboardAssistant.kiosk.languagePrefs = languagePrefs;
    dashboardAssistant.kiosk.session = sessionStart;
    dashboardAssistant.kiosk.swayConfig = swayConfig;
    dashboardAssistant.kiosk.bar = waybarStart;
    dashboardAssistant.kiosk.displayRestore = displayRestore;
    dashboardAssistant.kiosk.osk = oskToggle;
    dashboardAssistant.kiosk.rotate = swayRotate;
    dashboardAssistant.kiosk.nav = cdpNav;
    dashboardAssistant.kiosk.displayAgent = displayAgent;
    dashboardAssistant.kiosk.brightnessResolve = brightnessResolve;

    programs.sway.enable = true;

    # Chromium lockdown, enforced by managed policy rather than command-line flags.
    #
    # --app= (see kioskLauncher) removes the omnibox and tab strip from the kiosk
    # window, but it disables no commands: a long-press on the touchscreen still
    # raises the context menu with "Inspect", and the on-screen keyboard has real
    # Ctrl/Alt keys injected through /dev/uinput, so Ctrl+N, Ctrl+Shift+I and
    # Ctrl+O were all reachable with a finger. DevTools on this device is a full
    # escape: file:///var/lib/dashboard-assistant/token is readable by the kiosk
    # user, and that token is the owner's long-lived Home Assistant credential.
    #
    # programs.chromium writes /etc/chromium/policies/managed/extra.json, which
    # pkgs.chromium reads at startup.
    programs.chromium = {
      enable = true;
      extraOpts = {
        # DeveloperToolsAvailability = 2 used to be set here. It cannot be: it
        # kills the CDP protocol this kiosk is built on, and it does so silently.
        # Measured on chromium 150, same launcher flags, policy the only variable:
        # :9222 still listens, /json still lists the page target and still returns
        # a webSocketDebuggerUrl, and then every command over that socket goes
        # unanswered. RemoteDebuggingAllowed = true does not rescue it.
        #
        # Silent is the important word. Nothing errors and nothing is logged, so
        # the token injector reads the empty reply as "no page yet" and waits for
        # a page that is already there, and the waybar buttons, cdpNav page
        # switching, zoom and theme all stop with no symptom but inaction. It cost
        # a full debugging session, from an SD-card journal inwards, to find.
        #
        # So the escapes that motivated it (long-press "Inspect", and Ctrl+Shift+I
        # from the uinput keyboard) are unhandled again, and the console can read
        # localStorage.hassTokens. Anything that closes them has to stay off the
        # CDP channel: swallow the shortcuts in the compositor, suppress the
        # context menu on the page, or move these features to an extension.
        # file:// is the token read; the other two are the remaining context-menu
        # escapes. chrome:// would otherwise reach settings, net-internals and the
        # rest of the internal surface.
        URLBlocklist = [
          "file://*"
          "chrome://*"
          "devtools://*"
          "view-source:*"
        ];
        IncognitoModeAvailability = 1;
        PrintingEnabled = false;
        DownloadRestrictions = 3;
        AllowFileSelectionDialogs = false;
        BrowserSignin = 0;
        SyncDisabled = true;

        # Everything below is browser surface a wall dashboard has no use for.
        # Turning it off by policy also removes it from the touch context menu
        # ("Translate", "Help me write") and stops its background work. The
        # names and values are Chromium 154's (components/policy/resources/
        # templates/policy_definitions); the kiosk-chromium-policies check
        # fails if a Chromium bump drops one.
        #
        # AI. GenAiDefaultSettings turns off every GenAI feature that has no
        # policy of its own; the rest are spelled out so a changed default
        # cannot bring one back. GenAILocalFoundationalModelSettings also stops
        # the multi-gigabyte on-device model download, on an SD card.
        GenAiDefaultSettings = 2;
        GenAILocalFoundationalModelSettings = 1;
        BuiltInAIAPIsEnabled = false;
        AIModeSettings = 1;
        GeminiActOnWebSettings = 1;
        GeminiSparkSettings = 1;
        HelpMeWriteSettings = 2;
        TabCompareSettings = 2;
        CreateThemesSettings = 2;
        HistorySearchSettings = 2;
        DevToolsGenAiSettings = 2;
        AutofillPredictionSettings = 2;
        AutomatedPasswordChangeSettings = 2;

        # Spellcheck and translate.
        SpellcheckEnabled = false;
        SpellCheckServiceEnabled = false;
        TranslateEnabled = false;
        TranslatorAPIAllowed = false;
        LiveTranslateEnabled = false;

        # Metrics, crash reports and feedback: nobody reads them for this device.
        MetricsReportingEnabled = false;
        UrlKeyedAnonymizedDataCollectionEnabled = false;
        DomainReliabilityAllowed = false;
        FeedbackSurveysEnabled = false;
        UserFeedbackAllowed = false;
        SafeBrowsingSurveysEnabled = false;

        # No built-in PDF viewer: a PDF goes to the download path instead, and
        # DownloadRestrictions above blocks that, so it simply does not open.
        AlwaysOpenPdfExternally = true;

        # Passwords, autofill and shopping.
        PasswordManagerEnabled = false;
        PasswordLeakDetectionEnabled = false;
        PasswordSharingEnabled = false;
        PasswordManagerPasskeysEnabled = false;
        AutofillAddressEnabled = false;
        AutofillCreditCardEnabled = false;
        PaymentMethodQueryEnabled = false;
        ShoppingListEnabled = false;

        # More AI and speech, outside GenAiDefaultSettings' reach. Live Caption
        # would download speech models; image labels send images to Google.
        VoiceTypingSettings = 2;
        ThirdPartyAiChatSettings = 1;
        SearchContentSharingSettings = 1;
        SmartTabSharingSettings = 1;
        ChromeSuggestionsSettings = 1;
        LiveCaptionEnabled = false;
        AccessibilityImageLabelsEnabled = false;

        # Ways out of the --app window into a normal browser window: "Search
        # Google for …" on a long-press, guest mode and new profiles, Cast,
        # installing the page as another app, and the task manager (Shift+Esc
        # from the on-screen keyboard), which can end the dashboard's renderer.
        DefaultSearchProviderContextMenuAccessAllowed = false;
        BrowserGuestModeEnabled = false;
        BrowserAddPersonEnabled = false;
        EnableMediaRouter = false;
        WebAppInstallByUserEnabled = false;
        TaskManagerEndProcessEnabled = false;

        # Permission prompts nobody at a wall display answers: sites are not
        # asked at all. The microphone and camera stay askable for a voice
        # assistant in the browser. HttpsOnlyMode keeps a plain-http dashboard
        # from landing on a "not secure" page that waits for a tap.
        DefaultNotificationsSetting = 2;
        DefaultGeolocationSetting = 2;
        DefaultSensorsSetting = 2;
        DefaultWebBluetoothGuardSetting = 2;
        DefaultWebUsbGuardSetting = 2;
        DefaultSerialGuardSetting = 2;
        DefaultWebHidGuardSetting = 2;
        DefaultLocalFontsSetting = 2;
        DefaultWindowManagementSetting = 2;
        DefaultIdleDetectionSetting = 2;
        DefaultFileSystemReadGuardSetting = 2;
        DefaultFileSystemWriteGuardSetting = 2;
        HttpsOnlyMode = "disallowed";

        # Background traffic and flash writes. The profile (no --user-data-dir)
        # is on the SD card, history database included, and every page switch
        # wrote to it. The clock comes from NTP, not a Google time service.
        SavingBrowserHistoryDisabled = true;
        BrowserNetworkTimeQueriesEnabled = false;
        NetworkPredictionOptions = 2;
        AlternateErrorPagesEnabled = false;
        MediaRecommendationsEnabled = false;
        PromotionsEnabled = false;
        BackgroundModeEnabled = false;

        # An x86 device on battery must not throttle the dashboard's animations
        # and video.
        BatterySaverModeAvailability = 0;
      };
    };

    # No last-login records on an appliance. Beyond being useless here, they
    # broke first boot on the 26.11 pin: greetd's PAM service now includes the
    # `login` stack, where nixpkgs enables pam_lastlog2 as `required` — and
    # nothing orders the one-shot lastlog2-import.service (lastlog → sqlite
    # migration, first boot only) against greetd's autologin, so the racing
    # required module failed pam_open_session with SYSTEM_ERR on the console.
    # mkForce because nixpkgs' shadow.nix enables it at plain priority.
    security.pam.services.login.lastlog.enable = lib.mkForce false;

    services.greetd = {
      enable = true;
      settings = {
        initial_session = {
          user = "kiosk";
          command = sessionCommand;
        };
        default_session = {
          user = "kiosk";
          command = sessionCommand;
        };
      };
    };

    # Guest clipboard agent for QEMU/SPICE (harmless on bare metal — the launcher
    # only starts spice-vdagent when the vdagent virtio port is present).
    services.spice-vdagentd.enable = true;

    # Session starts after the daemon so /api/state is answerable on first paint.
    systemd.services.greetd.after = [ "dashboard-assistant-daemon.service" ];

    # vboard (on-screen keyboard) available for manual debugging; the ⌨ bar
    # button toggles it via oskToggle. waybar draws the button bar. The Dim/
    # Brighter buttons pick one of three brightness backends at runtime:
    # brightnessctl (internal backlight), ddcutil (external DDC/CI monitor), or
    # wl-gammarelay-rs (software gamma fallback). See brightnessResolve above.
    environment.systemPackages = [
      vboard
      pkgs.brightnessctl
      pkgs.ddcutil
      pkgs.wl-gammarelay-rs
      pkgs.waybar
    ];

    # brightnessctl ships a udev rule that grants the `video` group write access
    # to /sys/class/backlight, so the (video-group) kiosk user can change
    # brightness from the Dim/Brighter buttons without root.
    services.udev.packages = [ pkgs.brightnessctl ];

    # DDC/CI over I2C for the external-monitor brightness path: loads i2c-dev,
    # creates the `i2c` group, and adds udev rules granting it /dev/i2c-*. The
    # kiosk user joins that group so ddcutil works without root.
    hardware.i2c.enable = true;

    # vboard injects keystrokes through /dev/uinput. hardware.uinput loads the
    # module and installs a udev rule granting the `uinput` group access; the
    # kiosk user joins it so vboard can type without root.
    hardware.uinput.enable = true;
    users.users.kiosk.extraGroups = [
      "i2c"
      "uinput"
    ];

    # Shared state dir: daemon (dashboard-assistant) writes, kiosk reads. Both are in the
    # `dashboard` group (see default.nix).
    systemd.tmpfiles.rules = [
      "d /var/lib/dashboard-assistant 0775 dashboard-assistant dashboard-assistant - -"
      # FIFO the daemon writes display on/off to; the in-session agent reads it.
      "p /var/lib/dashboard-assistant/display.fifo 0660 dashboard-assistant dashboard-assistant - -"
      # Reverse FIFO: the in-session agents report the actual power state; the
      # daemon reads it and broadcasts over SSE so HA stays in sync.
      "p /var/lib/dashboard-assistant/display-state.fifo 0660 dashboard-assistant dashboard-assistant - -"
      # Nav FIFO: the daemon writes a target URL; the in-session nav agent reads
      # it and navigates the browser.
      "p /var/lib/dashboard-assistant/nav.fifo 0660 dashboard-assistant dashboard-assistant - -"
      # Zoom FIFO: the daemon writes "zoom <pct>"; the in-session zoom agent reads
      # it and hands it to the zoom extension over Chromium's CDP port.
      "p /var/lib/dashboard-assistant/zoom.fifo 0660 dashboard-assistant dashboard-assistant - -"
      # Theme FIFO: the daemon writes "theme <dark|light>"; the in-session theme
      # agent reads it and flips HA's frontend theme over Chromium's CDP port.
      "p /var/lib/dashboard-assistant/theme.fifo 0660 dashboard-assistant dashboard-assistant - -"
      # Rotation FIFO: the daemon writes "rotate <deg>"; the in-session rotation
      # agent reads it and applies a Sway output transform.
      "p /var/lib/dashboard-assistant/rotation.fifo 0660 dashboard-assistant dashboard-assistant - -"
      # Button bar FIFO: the daemon writes "restart"; the in-session bar agent
      # relaunches the bar, which reads the bar-hidden marker.
      "p ${barFifo} 0660 dashboard-assistant dashboard-assistant - -"
      # Screenshot FIFO: the daemon pokes it; the in-session grim agent grabs the
      # whole screen. The frame itself does NOT land here — it goes to
      # /run/dashboard-assistant/screenshot.jpg (tmpfs), created by the daemon's
      # RuntimeDirectory=, because an HA automation sets how often it is taken.
      "p ${screenshotFifo} 0660 dashboard-assistant dashboard-assistant - -"
      # Screen saver FIFO: the daemon writes "start <name>"/"stop"; the in-session
      # agent overlays the saver on the page over Chromium's CDP port.
      "p ${screensaverFifo} 0660 dashboard-assistant dashboard-assistant - -"
    ];

    hardware.graphics.enable = true;
  };
}
