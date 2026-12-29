---
status: accepted
---

# The screen saver is its own browser window

The screen saver was injected into the dashboard page over CDP: a full-screen `div` holding the saver's HTML in a `srcdoc` iframe, which caught every touch to dismiss itself. That worked for a clock and a logo, but it lived inside someone else's page. A reload or the Home Assistant login screen dropped it, so an agent put it back every 2 seconds. It ran with Home Assistant's origin, so it could not load anything from the device, such as photos the daemon fetches. And it could not tell a swipe from a tap, since any touch the daemon saw stopped it. A photo saver (Immich) needs all three: its own origin, data from the daemon, and swipes to page through photos.

**A saver is an app window of the running kiosk browser, on a Sway workspace of its own.** The screen saver agent runs `chromium --app=http://localhost:8080/screensaver/<name>`, which hands the URL to the browser already running and exits: one more renderer, not a second browser. Sway assigns the window (app_id `chrome-localhost__screensaver_<name>-Default`) to the workspace `screensaver` and the agent switches to it once the window is there, with the bar hidden as before. The dashboard stays on workspace 1, untouched; stopping closes the window and switches back, and the dashboard shows as it was, not reloaded.

**The saver page decides what a touch does.** Touches on the window reach its page and none reach the dashboard. Every saver loads `/screensaver.js`: a tap, a key, or a swipe up starting in the bottom 15 % of the screen asks the daemon to stop (`POST /api/screensaver/stop`, loopback only); a swipe left or right is a `saver-next` or `saver-previous` event for a saver that pages. The daemon still counts every touch as activity, but no longer stops a saver on one.

## Considered Options

- **Keep the overlay in the page.** No new moving parts, but every limit above stays, and a photo saver would have to be fed through CDP into Home Assistant's page.
- **A second window of the same browser (chosen).** Its own origin, so it can fetch from the daemon; HTML savers keep working unchanged; no second browser in memory. The cost is a window to place and to keep out of the way of the agents that drive the dashboard over CDP.
- **A layer-shell surface, as the voice overlay is ([0019](0019-the-voice-overlay-is-a-layer-shell-surface.md)).** Above everything whatever the browser does, but a saver is HTML, so it would need a web engine of its own (WebKitGTK or a second Chromium): hundreds of MB on a Pi for a clock.

A window placed as a floating window the size of the screen was tried in a spike too. It covers the screen, but only after Sway has first tiled it next to the dashboard for a moment, and its size must follow rotation; a workspace of its own does both by itself.

## Consequences

- The CDP agents (navigation, zoom, theme) pick the first page that is not a saver. Chromium lists the newest window first, so without that a page pushed while a saver shows would navigate the saver.
- `chromium --app` is only run while the kiosk browser answers on its debugging port: with no browser running it would start a bare one of its own. While a saver is meant to show, the agent opens its window again if it went away (the browser relaunched), and brings it to the front if it came up out of sight.
- Since only the saver page stops a saver on a tap, nothing may leave the screen dimmed with no saver page on it: a saver whose window does not open is reported off, a licensed saver without its license serves the default page, a window still on its way after a stop is closed too, and a stop request from a saver page closes its window even if the daemon has counted the saver off already.
- A page pushed from Home Assistant still stops the saver: it is meant to be seen.
- Sway cannot fade between windows, so a saver page fades itself in from black.
- `tests/screensaver-window.nix` runs the real kiosk session with a uinput touchscreen and checks the window, the swipes, the tap and the dashboard left as it was.
