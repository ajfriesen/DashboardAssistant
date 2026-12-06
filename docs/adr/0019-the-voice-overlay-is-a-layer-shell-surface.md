---
status: accepted
---

# The voice overlay is a layer-shell surface, not part of the page

While a voice request is under way the device shows an avatar over the whole screen: the brand mark as a face, whose two white tiles are its eyes and whose amber tile is its mouth. It shows listening, thinking, speaking and failure, the four states the agent already reports ([0018](0018-voice-assistant-speaks-wyoming-through-the-daemon.md), point 5). The open question was where it is drawn.

**The overlay is `da-voice-overlay`, its own client of Sway on the wlr-layer-shell overlay layer.** It is Python and GTK3 with gtk-layer-shell, the stack the image already ships for the keyboard and Waybar, and draws with Cairo. The kiosk session starts it next to the other agents, on builds with voice. It watches the agent's control socket (`watch`) and is unmapped while the agent is idle, so it costs nothing and catches no tap then. While it is mapped it covers everything, the bar's strip included, takes no keyboard focus, and turns a tap into `ptt` while listening ("I'm done talking", as the bar button) or gets out of the way otherwise.

## Considered Options

- **Injected into the page over CDP, as the screen saver is.** CSS animations come for free, but the overlay belongs to whatever page is open: a navigation or reload in the middle of a request drops it, Home Assistant's own dialogs and the keyboard can sit above it, and the bar stays uncovered and tappable. The screen saver can live with that because it is shown when nobody is using the device; the overlay is shown exactly when someone is.
- **A layer-shell surface (chosen).** It is above Chromium, the bar and the keyboard whatever page is open, and needs no browser to be up. The cost is one more small process in the session, from packages already in the image.
- **A web view on a layer-shell surface (WebKitGTK).** Draws in HTML like the page would, but pulls a second browser engine into the image for one animation.

## Consequences

- Voice ships on every board, so every board runs the overlay; it does nothing until the agent leaves idle.
- The labels under the avatar are English, as the bar button's are; they follow the device language when the bar's do.
- `tests/voice-overlay.nix` runs the overlay against a stand-in agent in a headless Sway and judges it from screenshots, with a uinput touchscreen for the taps (`tests/touchscreen.nix`, shared with `touch-rotation.nix`).
