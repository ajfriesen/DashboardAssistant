---
status: accepted
---

# Zoom is the browser's own page zoom, set by an extension

Home Assistant's Zoom number entity sets one zoom level for the device. It used to be applied as CSS `zoom` on the page's root element, written over Chromium's CDP port. CSS zoom scales the content but leaves the viewport the size of the screen, so anything that sizes itself to the viewport is scaled a second time. At 150 % a Home Assistant dialog, capped at the viewport height, grew taller than the screen and its Save and Cancel buttons could not be reached (discussion #162). At 80 % a fullscreen card, sized 100vw × 100vh, filled only part of the screen (discussion #132).

The zoom is now the browser's own page zoom, the one Ctrl +/- gives. It shrinks or grows the viewport with the level, so `100vh` stays the height of the screen. Chromium has no CDP command for it, so a small extension built into the image (`modules/core/kiosk-zoom/`, loaded with `--load-extension`) sets it with `chrome.tabs.setZoom`.

- **How the level gets there.** The zoom agent still takes "zoom <pct>" from the daemon's FIFO, and posts the level to the page over CDP as before. The extension's content script passes it to the extension's worker. The worker has to be reached this way: Chromium stops an idle extension worker after about 30 seconds, after which it is no longer on the CDP port, and only an extension event such as this message starts it again.
- **Per tab, not per site.** Chromium's default is to remember zoom per origin. The device's level is one level for every page, so the extension sets the zoom per tab and applies it again on every navigation, from the level it keeps in the browser profile. Two pages on one origin, or Home Assistant and another site, get the same level. A zoom per page is #163.
- **Who wins.** The daemon's persisted level (`/var/lib/dashboard-assistant/zoom`) is what Home Assistant set, so the kiosk posts it once at session start and it overwrites what the extension remembered.

`tests/kiosk-zoom.nix` holds this: in the real kiosk session it counts on a screenshot that a viewport-capped dialog's buttons are on screen at 150 %, that a 100vw × 100vh card fills the screen at 80 %, and that the level follows a navigation, a change of site, an idle worker and a kiosk restart.

## Considered Options

- **Simulated Ctrl +/- key presses** (`wtype`). In the VM, Chromium did not zoom on them at all, and they could only step through Chromium's fixed levels (… 80, 90, 100, 110, 125, 150 …), not the entity's 5 % steps, and need the browser to have keyboard focus. Declined.
- **Chromium's `default_zoom_level` preference.** Real page zoom, but Chromium reads its preferences only at startup and writes them back over the file, so every change would restart the browser. Declined.
- **Sway's output scale.** Real and live, but it scales the bar with the page, and it is already used to pin high-DPI panels at 1.5. Declined.
- **CDP `Emulation.setDeviceMetricsOverride`** with a device scale factor. Lasts only as long as the CDP session that set it, and the agents' sessions are one command long. Declined.

## Consequences

- The kiosk carries an extension. Branded Chrome dropped `--load-extension` in version 137; nixpkgs' Chromium (154 at the time) still takes it. If a Chromium bump drops it, `tests/kiosk-zoom.nix` fails, and the way out is a policy force-install (`ExtensionInstallForcelist`) of the same extension.
- Any page the kiosk shows can post the zoom message. The level it sets sticks until Home Assistant sets another or the kiosk restarts, and Home Assistant does not see it. The pages are the ones the owner put in the page list, and a page could already rescale itself with CSS, so the channel is not authenticated.
- Real zoom changes `devicePixelRatio`, so pages pick images for the zoomed density, as in a desktop browser.
