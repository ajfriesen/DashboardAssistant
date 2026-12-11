#!/usr/bin/env python3
# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
"""The intercom's ring screen, over the whole screen while a call rings or is under way.

A wlr-layer-shell surface on the overlay layer (docs/adr/0023, for the reasons
in docs/adr/0019), so it sits above Chromium, the screen saver, the bar and
the keyboard whatever page is open. It watches the agent's state over the
control socket (licensed/da-intercom-agent, ServeControl) and is unmapped
unless a call rings or is under way, so taps reach the dashboard.

- ringing: which door station rings, Answer and Decline. A call from anyone
  but the door station says it is a call, with its caller
- in a call: how long it has lasted, Open door (only with a door code, and
  only in a call from the door station) and
  Hang up. A tap on Open door says what came of it for a few seconds, in place
  of the duration: the door code was sent (and the button turns green and
  takes no second tap meanwhile), or the door could not be opened

A surface that swallows every tap must never get stuck, so it gets out of the
way whenever it cannot be sure it is wanted: a tap the agent does not take, a
state that lasts longer than any ring or call should, a line it cannot read,
or a control socket that closes. Except a refused Open door: the call goes on,
and Hang up must stay on the screen while it does.
"""

import argparse
import json
import os
import socket
import threading
import time

import gi

gi.require_version("Gdk", "3.0")
gi.require_version("Gtk", "3.0")
gi.require_version("GtkLayerShell", "0.1")
from gi.repository import Gdk, GLib, Gtk, GtkLayerShell  # noqa: E402

# In the device language: the kiosk session exports LOCALE from what Home
# Assistant set (regionEnv in modules/core/kiosk.nix), and the overlay runs in
# that session. Any language not here gets English.
LABELS = {
    "en": {
        "at_the_door": "Someone is at the door",
        "door_station": "Door",
        "incoming_call": "Incoming call",
        "answer": "Answer",
        "decline": "Decline",
        "door": "Open door",
        "hangup": "Hang up",
        "door_sent": "Door code sent",
        "door_failed": "Could not open the door",
    },
    "de": {
        "at_the_door": "Jemand ist an der Tür",
        "door_station": "Tür",
        "incoming_call": "Eingehender Anruf",
        "answer": "Annehmen",
        "decline": "Ablehnen",
        "door": "Tür öffnen",
        "hangup": "Auflegen",
        "door_sent": "Türcode gesendet",
        "door_failed": "Tür konnte nicht geöffnet werden",
    },
}
WORDS = LABELS.get(os.environ.get("LOCALE", "en")[:2].lower(), LABELS["en"])

# Seconds in one state before it gets out of the way: a registrar gives up
# ringing well before two minutes, and a talk at the door is not a phone call.
# The agent hangs up a call after the same 15 minutes (maxCall in
# licensed/da-intercom-agent), a moment before this, as it saw the call first.
STUCK = {"ringing": 120, "in_call": 15 * 60}

# Seconds the screen says what came of Open door. A door station buzzes for
# about as long, and a second code meanwhile would only buzz again.
DOOR_NOTICE = 3

CSS = b"""
window { background-color: rgba(0, 0, 0, 0.85); }
.caller { color: white; font-size: 56px; font-weight: bold; }
.sub { color: rgba(255, 255, 255, 0.8); font-size: 28px; }
button {
  min-width: 240px; min-height: 120px; border-radius: 60px; border: none;
  background-image: none; box-shadow: none; text-shadow: none;
  color: white; font-size: 30px; font-weight: bold;
}
button.answer { background-color: #2E9E5B; }
button.hangup { background-color: #C8423A; }
button.door { background-color: #E8A33D; color: #23211D; }
button.door.sent { background-color: #1F7A47; color: white; }
"""


class Overlay(Gtk.Window):
    def __init__(self, control):
        super().__init__()
        self.control = control
        self.status = {"state": "idle", "caller": "", "ring": False, "door": False}
        self.since = time.monotonic()
        self.dismissed = False
        self.last_tap = 0.0
        # What came of the last Open door, while it is on screen: its words,
        # until when, and whether the code was sent.
        self.notice = None

        GtkLayerShell.init_for_window(self)
        GtkLayerShell.set_namespace(self, "da-intercom-overlay")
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

        visual = self.get_screen().get_rgba_visual()
        if visual is not None:
            self.set_visual(visual)
        style = Gtk.CssProvider()
        style.load_from_data(CSS)
        Gtk.StyleContext.add_provider_for_screen(
            self.get_screen(), style, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION
        )

        self.caller = Gtk.Label()
        self.caller.get_style_context().add_class("caller")
        self.caller.set_line_wrap(True)
        self.caller.set_justify(Gtk.Justification.CENTER)
        self.sub = Gtk.Label()
        self.sub.get_style_context().add_class("sub")

        self.buttons = {}
        row = Gtk.Box(orientation=Gtk.Orientation.HORIZONTAL, spacing=48)
        row.set_halign(Gtk.Align.CENTER)
        # Decline and hang up are one button: both end the call.
        for action, kind in (("answer", "answer"), ("door", "door"), ("hangup", "hangup")):
            b = Gtk.Button()
            b.get_style_context().add_class(kind)
            b.connect("clicked", self.tapped, action)
            row.pack_start(b, False, False, 0)
            self.buttons[action] = b

        box = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=24)
        box.set_valign(Gtk.Align.CENTER)
        box.set_halign(Gtk.Align.CENTER)
        box.pack_start(self.caller, False, False, 0)
        box.pack_start(self.sub, False, False, 48)
        box.pack_start(row, False, False, 0)
        self.add(box)
        box.show_all()

        GLib.timeout_add_seconds(1, self.tick)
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
                        status = json.loads(line)
                        if not isinstance(status, dict) or not isinstance(status.get("state"), str):
                            raise ValueError(f"cannot read {line.strip()!r}")
                        GLib.idle_add(self.set_status, status)
            except Exception as e:
                # Once per kind of failure: with the intercom off, the default,
                # the socket is missing for good, and this runs every 2 seconds.
                if str(e) != failed:
                    print(f"control socket: {e}", flush=True)
                    failed = str(e)
            # The agent is off, restarting or making no sense: nothing to show
            # until it is back.
            GLib.idle_add(self.set_status, {"state": "idle"})
            time.sleep(2)

    def set_status(self, status):
        status = {
            "state": status.get("state", "idle"),
            "caller": str(status.get("caller") or ""),
            # A ring is a call from the door station; any other call is
            # answered the same, but never opens the door.
            "ring": status.get("ring") is True,
            "door": status.get("door") is True,
        }
        if status != self.status:
            print(f"state: {status['state']}", flush=True)
            if status["state"] != self.status["state"]:
                self.since = time.monotonic()
                self.dismissed = False
                self.notice = None
            self.status = status
            self.update()
        return False

    def wanted(self):
        return self.status["state"] in STUCK and not self.dismissed

    def get_out_of_the_way(self, since, why):
        # Only if nothing has happened since: a newer state decides for itself.
        if self.since == since and not self.dismissed:
            print(f"out of the way: {why}", flush=True)
            self.dismissed = True
            self.update()
        return False

    # --- taps

    def tapped(self, _button, action):
        # GTK can report one tap twice, as a touch and as the pointer press it
        # emulates for it.
        now = time.monotonic()
        if now - self.last_tap < 0.5:
            return
        if action == "door" and self.notice is not None and self.notice[2]:
            # The code was just sent; a second one would only buzz again.
            print("tapped door while the code was just sent", flush=True)
            return
        self.last_tap = now
        print(f"tapped {action} while {self.status['state']}", flush=True)
        since = self.since

        def send():
            if self.command(action):
                if action == "door":
                    GLib.idle_add(self.door_done, since, True)
                return
            if action == "door":
                # The call goes on, and with it the microphone: Hang up stays.
                print("the agent did not take door", flush=True)
                GLib.idle_add(self.door_done, since, False)
                return
            # Most likely the call ended a moment before: the next state
            # says what to show. If none comes, nothing here can help.
            GLib.idle_add(self.get_out_of_the_way, since, f"the agent did not take {action}")

        threading.Thread(target=send, daemon=True).start()

    def door_done(self, since, sent):
        """Says what came of Open door, unless the call has moved on."""
        if self.since == since and self.status["state"] == "in_call":
            words = WORDS["door_sent"] if sent else WORDS["door_failed"]
            self.notice = (words, time.monotonic() + DOOR_NOTICE, sent)
            self.update()
        return False

    def command(self, cmd):
        """Sends cmd to the agent; whether it said ok."""
        try:
            with socket.socket(socket.AF_UNIX) as s:
                s.settimeout(5)
                s.connect(self.control)
                s.sendall(cmd.encode() + b"\n")
                return s.recv(256).startswith(b"ok")
        except OSError:
            return False

    # --- what is on screen

    def tick(self):
        state = self.status["state"]
        if self.wanted() and time.monotonic() - self.since > STUCK[state]:
            self.get_out_of_the_way(self.since, f"{state} for {STUCK[state]} s")
        if self.notice is not None and time.monotonic() >= self.notice[1]:
            self.notice = None
            self.update()
        if self.get_visible() and state == "in_call":
            self.sub.set_text(self.call_text())
        return True

    def call_text(self):
        """Under the caller during a call: what came of Open door, or how
        long the call has lasted."""
        return self.notice[0] if self.notice is not None else self.duration()

    def duration(self):
        s = int(time.monotonic() - self.since)
        return f"{s // 60}:{s % 60:02d}"

    def update(self):
        if not self.wanted():
            # Unmapped, so taps reach the dashboard again.
            self.hide()
            return
        ringing = self.status["state"] == "ringing"
        ring = self.status["ring"]
        # The caller by the name the registrar gives it: the door station, or
        # whoever else calls.
        self.caller.set_text(self.status["caller"] or WORDS["door_station" if ring else "incoming_call"])
        if ringing:
            self.sub.set_text(WORDS["at_the_door" if ring else "incoming_call"])
        else:
            self.sub.set_text(self.call_text())
        self.buttons["answer"].set_label(WORDS["answer"])
        self.buttons["answer"].set_visible(ringing)
        self.buttons["door"].set_label(WORDS["door"])
        # The door code goes only to the door station: the agent says when the
        # door can be opened, and the screen never offers it to anyone else.
        self.buttons["door"].set_visible(not ringing and ring and self.status["door"])
        sent = self.notice is not None and self.notice[2]
        door_style = self.buttons["door"].get_style_context()
        if sent:
            door_style.add_class("sent")
        else:
            door_style.remove_class("sent")
        self.buttons["hangup"].set_label(WORDS["decline"] if ringing else WORDS["hangup"])
        self.show()


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--control", default="/run/da-intercom/control.sock", help="the agent's control socket")
    args = ap.parse_args()
    Overlay(args.control)
    Gtk.main()


if __name__ == "__main__":
    main()
