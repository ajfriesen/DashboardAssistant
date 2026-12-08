#!/usr/bin/env python3
# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
"""The voice assistant's avatar, over the whole screen while a request is under way.

A wlr-layer-shell surface on the overlay layer (docs/adr/0019), so it sits
above Chromium, the bar and the keyboard whatever page is open. It watches the
agent's state over the control socket (licensed/da-voice-agent, ServeControl)
and is unmapped while the agent is idle, so taps reach the dashboard.

The avatar is the brand mark come to life: the dark plate is the head, the two
white tiles are its eyes and the amber tile its mouth.

- listening: the eyes are open and the mouth breathes; a tap ends the request,
  as the bar button does
- processing: the eyes look about, the mouth shrinks to a thinking line
- responding: the mouth talks
- error: the eyes squint, the mouth goes small; only as the end of a request

It gets out of the way whenever it cannot be sure it is wanted: a tap the
agent does not take, a state that has not changed for a minute (the agent ends
a request well before that), or a control socket that closes.
"""

import argparse
import math
import os
import socket
import threading
import time

import cairo
import gi

gi.require_version("Gdk", "3.0")
gi.require_version("Gtk", "3.0")
gi.require_version("GtkLayerShell", "0.1")
from gi.repository import Gdk, GLib, Gtk, GtkLayerShell  # noqa: E402

PLATE = (0x23 / 255, 0x21 / 255, 0x1D / 255)
WHITE = (1.0, 1.0, 1.0)
AMBER = (0xE8 / 255, 0xA3 / 255, 0x3D / 255)

# In the device language: the kiosk session exports LOCALE from what Home
# Assistant set (regionEnv in modules/core/kiosk.nix), and the overlay runs in
# that session. Any language not here gets English.
LABELS = {
    "en": {
        "listening": "Listening…",
        "processing": "Thinking…",
        "error": "Sorry, that didn't work",
    },
    "de": {
        "listening": "Ich höre zu…",
        "processing": "Ich denke nach…",
        "error": "Das hat leider nicht geklappt",
    },
}
WORDS = LABELS.get(os.environ.get("LOCALE", "en")[:2].lower(), LABELS["en"])

# The states a request goes through, and what is shown: everything else, an
# unknown state included, is nothing on screen.
REQUEST = ("listening", "processing", "responding")
SHOWN = REQUEST + ("error",)

STUCK = 60  # seconds in one state before it gets out of the way
FRAME = 1 / 30  # seconds per frame
FADE = 0.25  # seconds in and out
BACKDROP = 0.6  # how dark the screen goes behind the avatar


def rounded(cr, x, y, w, h, r):
    r = max(0.0, min(r, w / 2, h / 2))
    cr.new_sub_path()
    cr.arc(x + w - r, y + r, r, -math.pi / 2, 0)
    cr.arc(x + w - r, y + h - r, r, 0, math.pi / 2)
    cr.arc(x + r, y + h - r, r, math.pi / 2, math.pi)
    cr.arc(x + r, y + r, r, math.pi, 3 * math.pi / 2)
    cr.close_path()


class Overlay(Gtk.Window):
    def __init__(self, control):
        super().__init__()
        self.control = control
        self.state = "idle"
        self.quiet = False
        self.since = time.monotonic()
        self.opacity = 0.0
        self.dismissed = False
        self.ticking = None
        self.last_tap = 0.0
        self.box = None  # where the avatar and its label are drawn, once known

        GtkLayerShell.init_for_window(self)
        GtkLayerShell.set_namespace(self, "da-voice-overlay")
        GtkLayerShell.set_layer(self, GtkLayerShell.Layer.OVERLAY)
        for edge in (
            GtkLayerShell.Edge.TOP,
            GtkLayerShell.Edge.BOTTOM,
            GtkLayerShell.Edge.LEFT,
            GtkLayerShell.Edge.RIGHT,
        ):
            GtkLayerShell.set_anchor(self, edge, True)
        # Over the bar's reserved strip too, and never takes the keyboard.
        GtkLayerShell.set_exclusive_zone(self, -1)
        GtkLayerShell.set_keyboard_mode(self, GtkLayerShell.KeyboardMode.NONE)

        self.set_app_paintable(True)
        visual = self.get_screen().get_rgba_visual()
        if visual is not None:
            self.set_visual(visual)
        self.add_events(Gdk.EventMask.BUTTON_PRESS_MASK | Gdk.EventMask.TOUCH_MASK)
        self.connect("draw", self.on_draw)
        self.connect("button-press-event", self.on_tap)
        self.connect("touch-event", self.on_touch)

        threading.Thread(target=self.watch, daemon=True).start()

    # --- the agent's state

    def watch(self):
        failed = None
        while True:
            try:
                with socket.socket(socket.AF_UNIX) as s:
                    s.connect(self.control)
                    s.sendall(b"watch\n")
                    if failed is not None:
                        print("control socket: connected", flush=True)
                        failed = None
                    for line in s.makefile("r", errors="replace"):
                        kind, _, value = line.strip().partition(" ")
                        if kind == "state":
                            GLib.idle_add(self.set_state, value)
            except Exception as e:
                # Once per kind of failure: with voice off, the default, the
                # socket is missing for good, and this runs every 2 seconds.
                if str(e) != failed:
                    print(f"control socket: {e}", flush=True)
                    failed = str(e)
            # The agent is off or restarting: nothing to show until it is back.
            GLib.idle_add(self.set_state, "idle")
            time.sleep(2)

    def set_state(self, s):
        if s != self.state:
            print(f"state: {s}", flush=True)
            # An error is shown only as the end of a request. On its own it is
            # the wake word detector failing, which the agent retries every few
            # seconds: the bar shows that, the whole screen must not.
            self.quiet = s == "error" and self.state not in REQUEST
            self.state = s
            self.since = time.monotonic()
            self.dismissed = False
            self.animate()
        return False

    def wanted(self):
        return self.state in SHOWN and not self.quiet and not self.dismissed

    def command(self, cmd):
        """Sends cmd to the agent; whether it said ok."""
        try:
            with socket.socket(socket.AF_UNIX) as s:
                s.settimeout(2)
                s.connect(self.control)
                s.sendall(cmd.encode() + b"\n")
                return s.recv(256).startswith(b"ok")
        except OSError:
            return False

    def get_out_of_the_way(self, since, why):
        # Only if nothing has happened since: a newer state decides for itself.
        if self.since == since and not self.dismissed:
            print(f"out of the way: {why}", flush=True)
            self.dismissed = True
            self.animate()
        return False

    # --- taps

    def on_tap(self, _w, _ev):
        self.tapped()
        return True

    def on_touch(self, _w, ev):
        if ev.type == Gdk.EventType.TOUCH_BEGIN:
            self.tapped()
        return True

    def tapped(self):
        # GTK can report one tap twice, as a touch and as the pointer press it
        # emulates for it; the second would start the request it just ended.
        now = time.monotonic()
        if now - self.last_tap < 0.5:
            return
        self.last_tap = now
        print(f"tapped while {self.state}", flush=True)
        if self.state == "listening":
            # "I'm done talking", as the bar button. If the agent does not take
            # it, nothing else will end the request from here.
            since = self.since

            def ptt():
                if not self.command("ptt"):
                    GLib.idle_add(self.get_out_of_the_way, since, "the agent did not take the tap")

            threading.Thread(target=ptt, daemon=True).start()
        else:
            # Nothing to stop from here: get out of the way until the next state.
            self.dismissed = True
            self.animate()

    # --- the clock: runs only while something is on screen

    def animate(self):
        if self.wanted() and not self.get_visible():
            self.show_all()
        if self.ticking is None:
            self.ticking = GLib.timeout_add(int(FRAME * 1000), self.tick)

    def tick(self):
        if self.wanted() and time.monotonic() - self.since > STUCK:
            self.get_out_of_the_way(self.since, f"no change in {STUCK} s")
        step = FRAME / FADE
        steady = False
        if self.wanted():
            steady = self.opacity == 1.0
            self.opacity = min(1.0, self.opacity + step)
        else:
            self.opacity = max(0.0, self.opacity - step)
            if self.opacity == 0.0:
                # Unmapped, so taps reach the dashboard again.
                self.hide()
                self.ticking = None
                return False
        if steady and self.box is not None:
            # Faded in: only the avatar moves, so only it is redrawn. A Pi
            # paints this in software, 30 times a second.
            self.queue_draw_area(*self.box)
        else:
            self.queue_draw()
        return True

    # --- drawing

    def on_draw(self, _w, cr):
        w = self.get_allocated_width()
        h = self.get_allocated_height()
        cr.set_operator(cairo.OPERATOR_SOURCE)
        cr.set_source_rgba(0, 0, 0, BACKDROP * self.opacity)
        cr.paint()
        cr.set_operator(cairo.OPERATOR_OVER)

        t = time.monotonic() - self.since
        # The plate is the mark's, 60x36 units (website/static/brand/mark-wide.svg).
        unit = min(w * 0.5 / 60, h * 0.45 / 36)
        u = unit * (0.85 + 0.15 * self.opacity)
        x0 = w / 2 - 30 * u
        y0 = h / 2 - 18 * u - 2 * unit
        if self.state != "error":
            y0 += math.sin(t * 2.0) * 0.6 * u
        font = max(18.0, 3.2 * unit)

        # Everything that moves, with room to spare: the plate as it bobs and
        # the label under it.
        bw = max(80 * unit, 16 * font)
        top = h / 2 - 24 * unit
        self.box = (
            int(w / 2 - bw / 2),
            int(top),
            int(bw) + 1,
            int(h / 2 + 24 * unit + 2 * font - top) + 1,
        )

        if self.opacity < 1.0:
            # Fading: the avatar as one layer, so its parts don't show through
            # each other. Only as big as the avatar.
            cr.save()
            cr.rectangle(*self.box)
            cr.clip()
            cr.push_group()
        cr.set_source_rgb(*PLATE)
        rounded(cr, x0, y0, 60 * u, 36 * u, 8 * u)
        cr.fill()
        self.draw_face(cr, x0, y0, u, t)
        if self.opacity < 1.0:
            cr.pop_group_to_source()
            cr.paint_with_alpha(self.opacity)
            cr.restore()

        label = WORDS.get(self.state, "")
        if label:
            cr.select_font_face("sans-serif", cairo.FONT_SLANT_NORMAL, cairo.FONT_WEIGHT_BOLD)
            cr.set_font_size(font)
            ext = cr.text_extents(label)
            cr.move_to(w / 2 - ext.width / 2 - ext.x_bearing, y0 + 36 * u + 8 * unit)
            cr.set_source_rgba(1, 1, 1, 0.9 * self.opacity)
            cr.show_text(label)

    def draw_face(self, cr, x0, y0, u, t):
        # In the mark the white tiles sit side by side over the amber one; as a
        # face they are two eyes level with each other and the amber tile a
        # mouth under both. Units are the plate's.
        s = self.state

        eye_h = 14.0
        look = 0.0
        if s == "listening":
            eye_h += math.sin(t * 3.0)
        elif s == "processing":
            look = math.sin(t * 1.6) * 4.0
        elif s == "error":
            eye_h = 4.0
        if s in ("listening", "responding") and t % 4.0 > 3.85:
            eye_h *= 0.15  # a blink
        eye_y = 6 + (14.0 - eye_h) / 2
        cr.set_source_rgb(*WHITE)
        for ex in (8.0, 34.0):
            rounded(cr, x0 + (ex + look) * u, y0 + eye_y * u, 18.0 * u, eye_h * u, 3.5 * u)
            cr.fill()

        mouth_w, mouth_h = 44.0, 7.0
        if s == "listening":
            mouth_h += 1.5 * math.sin(t * 3.0)
        elif s == "processing":
            mouth_w, mouth_h = 20.0 + 6.0 * math.sin(t * 2.4), 3.5
        elif s == "responding":
            mouth_h = 3.0 + 5.0 * abs(math.sin(t * 9.0)) * (0.6 + 0.4 * math.sin(t * 2.3))
        elif s == "error":
            mouth_w, mouth_h = 24.0, 3.5
        cr.set_source_rgb(*AMBER)
        rounded(
            cr,
            x0 + (30 - mouth_w / 2) * u,
            y0 + (25.75 + (7.0 - mouth_h) / 2) * u,
            mouth_w * u,
            mouth_h * u,
            min(3.5, mouth_h / 2) * u,
        )
        cr.fill()


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--control", default="/run/da-voice/control.sock", help="the agent's control socket")
    args = ap.parse_args()
    Overlay(args.control)
    Gtk.main()


if __name__ == "__main__":
    main()
