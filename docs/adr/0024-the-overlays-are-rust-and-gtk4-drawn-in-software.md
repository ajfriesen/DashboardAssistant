---
status: accepted
---

# The overlays are Rust and GTK4, drawn in software

The voice avatar ([0019](0019-the-voice-overlay-is-a-layer-shell-surface.md)) and the intercom's ring screen ([0023](0023-the-intercom-is-a-baresip-agent-on-the-device.md), point 6) were Python and GTK3 with gtk-layer-shell, the stack the image ships for the on-screen keyboard and Waybar. Both run all day, hidden, and cost 35 MB each doing nothing. A camera view is coming next, which needs a video sink, and GStreamer's GTK4 sink takes a third of the CPU its GTK3 sink does on a Pi 5, as the picture is scaled by the GPU rather than the CPU. A prototype measured the stacks on the bench Pi 5 (branch `prototype/camera-view-rust`, `licensed/da-camera-view-prototype/README.md`).

**The overlays are Rust, with gtk4-rs and gtk4-layer-shell.** The Cargo workspace in `packages/overlays/` holds the voice avatar and `da-overlay`; the one in `licensed/` holds the intercom's overlays, which build on the same `da-overlay`. `da-overlay` is what they share: the window over the whole screen on the overlay layer, the agent's control socket, and the device language. The socket is followed with GIO's async calls on GLib's main loop, so no state crosses threads. GTK4 and not GTK3, as the Rust bindings for GTK3 are no longer maintained, and the image carries GTK4 already. Each overlay's labels are a struct, so the compiler holds that every language has every label. What the overlays do, their control protocol and their tests are unchanged: `tests/voice-overlay.nix` and `tests/intercom-overlay.nix` judge them from screenshots and taps, and passed against the Rust overlays as they were written for the Python ones.

**They draw in software.** The package's wrapper sets `GSK_RENDERER=cairo` unless the environment sets another. GTK4's default renderer loads the GPU's driver into the process on the first frame and keeps it once the overlay is hidden again; an avatar and a ring screen are cheap to draw on the CPU.

**The avatar repaints only itself, and fades without GTK's opacity.** GTK4 cannot redraw part of a widget, so the backdrop and the avatar are drawing areas of their own and a frame redraws only the avatar's, as the Python overlay redrew only its box. Each draws its own alpha while fading in and out: a widget with an opacity below 1 is rendered offscreen at the size of the window, and the memory that took stayed with the process.

Measured on the bench Pi 5 (PSS, the process's fair share of shared libraries):

| | Hidden | Shown | Hidden again |
|---|---|---|---|
| Ring screen, Python and GTK3 | 34 MB | 44 MB | 44 MB |
| Ring screen, Rust and GTK4, GPU renderer | 22 MB | 61 MB | 61 MB |
| Ring screen, Rust and GTK4, software | 22 MB | 30 MB | 30 MB |
| Avatar, Python and GTK3 | 31 MB | 43 MB | 35 MB |
| Avatar, Rust and GTK4, software, GTK's opacity | 21 MB | 38 MB | 40 MB |
| Avatar, Rust and GTK4, software, own alpha | 21 MB | 31 MB | 31 MB |

The avatar takes about as much CPU as before while it animates: 12 % for the overlay and 3 % for Sway, against 6 % and 5 %, over 10 seconds of listening.

## Considered Options

- **Keep Python and GTK3.** Nothing to rewrite, but 10 to 13 MB more per overlay while hidden, which is most of the day, and the camera view would need GTK3's video sink or a second stack.
- **Python and GTK4.** The camera view's sink, but 20 MB more than Rust per hidden overlay in the prototype, and gtk4-layer-shell must be preloaded before libwayland, which Python cannot order by itself.
- **Rust and GTK4 (chosen).** The least memory hidden and shown, type-checked, and the camera view's stack. The cost is a third language beside Go and Nix, and Rust crates to compile in the build.
- **One program for all overlays.** One GTK in memory instead of one per overlay, whatever the language. Not yet: each overlay stays its own program behind its own feature and license, and `da-overlay` keeps what they share in one place should they merge.

## Consequences

- Python stays on the device: the on-screen keyboard (vboard) is Python, and nixpkgs' GStreamer, which GTK4 depends on, refers to a Python interpreter. The `overlays-bring-no-python` check holds that neither overlay brings a Python of its own.
- The overlays' text is DejaVu Sans, `sans-serif` as the bar has it. The Python overlays asked GTK3 for Cantarell, GNOME's default, which the image lacks, and got Noto Sans.
- Each workspace's `Cargo.lock` pins its crates; the Nix build vendors them from it. A change to the Go code in `licensed/` does not rebuild the overlays.
- The camera view is to be a Rust overlay on `da-overlay` too, started for each view rather than kept running: with video, GTK4 loads the GPU's driver whatever the renderer, and a program that ends gives that memory back.
