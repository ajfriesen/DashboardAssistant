// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

//! The intercom's ring screen, over the whole screen while a call rings or is
//! under way.
//!
//! A wlr-layer-shell surface on the overlay layer (docs/adr/0023, for the
//! reasons in docs/adr/0019; Rust and GTK4 since docs/adr/0024), so it sits
//! above Chromium, the screen saver, the bar and the keyboard whatever page is
//! open. It watches the agent's state over the control socket
//! (licensed/da-intercom-agent, ServeControl) and is unmapped unless a call
//! rings or is under way, so taps reach the dashboard.
//!
//! - ringing: which door station rings, Answer and Decline. A call from anyone
//!   but the door station says it is a call, with its caller
//! - calling (an outgoing call the far end has not answered): the number and
//!   Calling…, and Hang up alone. Once answered it is a call like any other,
//!   without Open door
//! - in a call: how long it has lasted, Open door (only with a door code, and
//!   only in a call from the door station) and Hang up. A tap on Open door
//!   says what came of it for a few seconds, in place of the duration: the
//!   door code was sent (and the button turns green and takes no second tap
//!   meanwhile), or the door could not be opened
//!
//! A surface that swallows every tap must never get stuck, so it gets out of
//! the way whenever it cannot be sure it is wanted: a tap the agent does not
//! take, a state that lasts longer than any ring or call should, a line it
//! cannot read, or a control socket that closes. Except a refused Open door:
//! the call goes on, and Hang up must stay on the screen while it does.

use std::cell::{Cell, RefCell};
use std::rc::Rc;
use std::time::{Duration, Instant};

use da_overlay::gtk::{self, gdk, gio, glib, prelude::*};

struct Words {
    at_the_door: &'static str,
    door_station: &'static str,
    incoming_call: &'static str,
    answer: &'static str,
    decline: &'static str,
    door: &'static str,
    hangup: &'static str,
    door_sent: &'static str,
    door_failed: &'static str,
    /// Under the number while an outgoing call rings at the far end.
    calling: &'static str,
}

// English first: what any language not here gets.
static LABELS: [(&str, Words); 2] = [
    (
        "en",
        Words {
            at_the_door: "Someone is at the door",
            door_station: "Door",
            incoming_call: "Incoming call",
            answer: "Answer",
            decline: "Decline",
            door: "Open door",
            hangup: "Hang up",
            door_sent: "Door code sent",
            door_failed: "Could not open the door",
            calling: "Calling…",
        },
    ),
    (
        "de",
        Words {
            at_the_door: "Jemand ist an der Tür",
            door_station: "Tür",
            incoming_call: "Eingehender Anruf",
            answer: "Annehmen",
            decline: "Ablehnen",
            door: "Tür öffnen",
            hangup: "Auflegen",
            door_sent: "Türcode gesendet",
            door_failed: "Tür konnte nicht geöffnet werden",
            calling: "Wird angerufen…",
        },
    ),
];

/// Seconds in one state before it gets out of the way: a registrar gives up
/// ringing well before two minutes, and a talk at the door is not a phone
/// call. The agent hangs up a call after the same 15 minutes, and an outgoing
/// call after 60 (MaxCall and MaxOutgoingCall in licensed/da-intercom-agent),
/// a moment before this, as it saw the call first. `calling` gets out of the
/// way after the same two minutes as a ring. Any other state is not shown.
fn stuck(state: &str, outgoing: bool) -> Option<u64> {
    match state {
        "ringing" | "calling" => Some(120),
        "in_call" if outgoing => Some(60 * 60),
        "in_call" => Some(15 * 60),
        _ => None,
    }
}

/// Seconds the screen says what came of Open door. A door station buzzes for
/// about as long, and a second code meanwhile would only buzz again.
const DOOR_NOTICE: Duration = Duration::from_secs(3);

const CSS: &str = "
window.da-intercom-overlay { background-color: rgba(0, 0, 0, 0.85); font-family: sans-serif; }
.caller { color: white; font-size: 56px; font-weight: bold; }
.sub { color: rgba(255, 255, 255, 0.8); font-size: 28px; }
window.da-intercom-overlay button {
  min-width: 240px; min-height: 120px; border-radius: 60px; border: none;
  background-image: none; box-shadow: none; text-shadow: none; outline: none;
  color: white; font-size: 30px; font-weight: bold;
}
button.answer, button.answer:hover, button.answer:active { background-color: #2E9E5B; }
button.hangup, button.hangup:hover, button.hangup:active { background-color: #C8423A; }
button.door, button.door:hover, button.door:active { background-color: #E8A33D; color: #23211D; }
button.door.sent, button.door.sent:hover, button.door.sent:active { background-color: #1F7A47; color: white; }
";

/// The agent's state as the screen uses it.
#[derive(Clone, PartialEq, Default)]
struct Status {
    state: String,
    caller: String,
    /// A ring is a call from the door station; any other call is answered the
    /// same, but never opens the door.
    ring: bool,
    door: bool,
    video: bool,
    /// The device placed the call: it never rings, never opens the door.
    outgoing: bool,
}

/// One line of the agent's `watch`: a JSON object with a state, or nothing
/// the screen can trust.
fn parse(line: &str) -> Result<Status, String> {
    let unreadable = || format!("cannot read {:?}", line.trim());
    let v: serde_json::Value = serde_json::from_str(line).map_err(|_| unreadable())?;
    let state = v
        .get("state")
        .and_then(|s| s.as_str())
        .ok_or_else(unreadable)?;
    Ok(Status {
        state: state.to_string(),
        caller: v
            .get("caller")
            .and_then(|c| c.as_str())
            .unwrap_or("")
            .to_string(),
        ring: v.get("ring") == Some(&serde_json::Value::Bool(true)),
        video: v.get("video") == Some(&serde_json::Value::Bool(true)),
        door: v.get("door") == Some(&serde_json::Value::Bool(true)),
        outgoing: v.get("outgoing") == Some(&serde_json::Value::Bool(true)),
    })
}

fn idle() -> Status {
    Status {
        state: "idle".into(),
        ..Status::default()
    }
}

/// What came of the last Open door, while it is on screen.
struct Notice {
    words: &'static str,
    until: Instant,
    sent: bool,
}

struct Overlay {
    control: String,
    words: &'static Words,
    window: gtk::Window,
    camera: gtk::Picture,
    preview: RefCell<Option<glib::JoinHandle<()>>>,
    caller: gtk::Label,
    sub: gtk::Label,
    answer: gtk::Button,
    door: gtk::Button,
    hangup: gtk::Button,

    status: RefCell<Status>,
    since: Cell<Instant>,
    /// Counts state changes: what a tap or a timer saw, to tell whether
    /// anything has happened since.
    generation: Cell<u64>,
    dismissed: Cell<bool>,
    last_tap: Cell<Option<Instant>>,
    notice: RefCell<Option<Notice>>,
}

impl Overlay {
    fn new(control: String) -> Rc<Self> {
        let window = da_overlay::overlay_window("da-intercom-overlay", CSS);

        let caller = gtk::Label::new(None);
        caller.add_css_class("caller");
        caller.set_wrap(true);
        caller.set_justify(gtk::Justification::Center);
        let sub = gtk::Label::new(None);
        sub.add_css_class("sub");
        sub.set_margin_top(48);
        sub.set_margin_bottom(48);

        let row = gtk::Box::new(gtk::Orientation::Horizontal, 48);
        row.set_halign(gtk::Align::Center);
        // Decline and hang up are one button: both end the call.
        let button = |kind: &str| {
            let b = gtk::Button::new();
            b.add_css_class(kind);
            row.append(&b);
            b
        };
        let (answer, door, hangup) = (button("answer"), button("door"), button("hangup"));

        let content = gtk::Box::new(gtk::Orientation::Vertical, 24);
        content.set_valign(gtk::Align::Center);
        content.set_halign(gtk::Align::Center);
        content.append(&caller);
        content.append(&sub);
        content.append(&row);
        // The picture can shrink to zero. A missing feed never displaces the
        // controls, and a large frame cannot change the window's minimum size.
        let camera = gtk::Picture::new();
        camera.set_can_shrink(true);
        camera.set_vexpand(true);
        camera.set_visible(false);
        let panel = gtk::Box::new(gtk::Orientation::Vertical, 0);
        panel.set_valign(gtk::Align::Center);
        panel.append(&camera);
        panel.append(&content);
        window.set_child(Some(&panel));
        let panel = panel.downgrade();
        let controls = content;
        let subtitle = sub.clone();
        camera.connect_visible_notify(move |picture| {
            let video = picture.is_visible();
            subtitle.set_margin_top(if video { 4 } else { 48 });
            subtitle.set_margin_bottom(if video { 8 } else { 48 });
            controls.set_spacing(if video { 4 } else { 24 });
            controls.set_margin_bottom(if video { 16 } else { 0 });
            let Some(panel) = panel.upgrade() else { return };
            panel.set_valign(if video {
                gtk::Align::Fill
            } else {
                gtk::Align::Center
            });
        });

        let overlay = Rc::new(Overlay {
            control,
            words: da_overlay::words(&LABELS),
            window,
            camera,
            preview: RefCell::new(None),
            caller,
            sub,
            answer,
            door,
            hangup,
            status: RefCell::new(idle()),
            since: Cell::new(Instant::now()),
            generation: Cell::new(0),
            dismissed: Cell::new(false),
            last_tap: Cell::new(None),
            notice: RefCell::new(None),
        });

        for (b, action) in [
            (&overlay.answer, "answer"),
            (&overlay.door, "door"),
            (&overlay.hangup, "hangup"),
        ] {
            let o = overlay.clone();
            b.connect_clicked(move |_| o.tapped(action));
        }
        let o = overlay.clone();
        glib::timeout_add_seconds_local(1, move || {
            o.tick();
            glib::ControlFlow::Continue
        });
        let (on_line, on_gone) = (overlay.clone(), overlay.clone());
        da_overlay::watch(
            overlay.control.clone(),
            move |line| {
                on_line.set_status(parse(line)?);
                Ok(())
            },
            // The agent is off, restarting or making no sense: nothing to
            // show until it is back.
            move || on_gone.set_status(idle()),
        );
        overlay
    }

    // --- the agent's state

    fn set_status(&self, status: Status) {
        if status == *self.status.borrow() {
            return;
        }
        println!("state: {}", status.state);
        if status.state != self.status.borrow().state {
            self.since.set(Instant::now());
            self.generation.set(self.generation.get() + 1);
            self.dismissed.set(false);
            self.notice.replace(None);
        }
        self.status.replace(status);
        self.update();
    }

    fn wanted(&self) -> bool {
        let s = self.status.borrow();
        stuck(&s.state, s.outgoing).is_some() && !self.dismissed.get()
    }

    fn get_out_of_the_way(&self, generation: u64, why: &str) {
        // Only if nothing has happened since: a newer state decides for itself.
        if self.generation.get() == generation && !self.dismissed.get() {
            println!("out of the way: {why}");
            self.dismissed.set(true);
            self.update();
        }
    }

    // --- taps

    fn tapped(self: &Rc<Self>, action: &'static str) {
        // GTK can report one tap twice, as a touch and as the pointer press
        // it emulates for it.
        let now = Instant::now();
        if self
            .last_tap
            .get()
            .is_some_and(|t| now - t < Duration::from_millis(500))
        {
            return;
        }
        if action == "door" && self.notice.borrow().as_ref().is_some_and(|n| n.sent) {
            // The code was just sent; a second one would only buzz again.
            println!("tapped door while the code was just sent");
            return;
        }
        self.last_tap.set(Some(now));
        println!("tapped {action} while {}", self.status.borrow().state);
        let generation = self.generation.get();
        let o = self.clone();
        glib::spawn_future_local(async move {
            let ok = da_overlay::command(&o.control, action, 5).await;
            if action == "door" {
                if !ok {
                    // The call goes on, and with it the microphone: Hang up stays.
                    println!("the agent did not take door");
                }
                o.door_done(generation, ok);
            } else if !ok {
                // Most likely the call ended a moment before: the next state
                // says what to show. If none comes, nothing here can help.
                o.get_out_of_the_way(generation, &format!("the agent did not take {action}"));
            }
        });
    }

    /// Says what came of Open door, unless the call has moved on.
    fn door_done(&self, generation: u64, sent: bool) {
        if self.generation.get() == generation && self.status.borrow().state == "in_call" {
            let words = if sent {
                self.words.door_sent
            } else {
                self.words.door_failed
            };
            self.notice.replace(Some(Notice {
                words,
                until: Instant::now() + DOOR_NOTICE,
                sent,
            }));
            self.update();
        }
    }

    // --- what is on screen

    fn tick(&self) {
        let (state, outgoing) = {
            let s = self.status.borrow();
            (s.state.clone(), s.outgoing)
        };
        if let Some(limit) = stuck(&state, outgoing) {
            if self.wanted() && self.since.get().elapsed() > Duration::from_secs(limit) {
                self.get_out_of_the_way(self.generation.get(), &format!("{state} for {limit} s"));
            }
        }
        let expired = self
            .notice
            .borrow()
            .as_ref()
            .is_some_and(|n| Instant::now() >= n.until);
        if expired {
            self.notice.replace(None);
            self.update();
        }
        if self.window.is_visible() && state == "in_call" {
            self.sub.set_text(&self.call_text());
        }
    }

    /// Under the caller during a call: what came of Open door, or how long
    /// the call has lasted.
    fn call_text(&self) -> String {
        if let Some(n) = self.notice.borrow().as_ref() {
            return n.words.to_string();
        }
        let s = self.since.get().elapsed().as_secs();
        format!("{}:{:02}", s / 60, s % 60)
    }

    fn show_camera(&self, wanted: bool) {
        let mut preview = self.preview.borrow_mut();
        if !wanted {
            if let Some(task) = preview.take() {
                task.abort();
                self.camera.set_visible(false);
                self.camera.set_paintable(None::<&gdk::Paintable>);
            }
        } else if preview.is_none() {
            let control = self.control.clone();
            let picture = self.camera.clone();
            *preview = Some(glib::spawn_future_local(async move {
                loop {
                    let _ = stream(&control, &picture).await;
                    picture.set_visible(false);
                    picture.set_paintable(None::<&gdk::Paintable>);
                    glib::timeout_future(Duration::from_secs(2)).await;
                }
            }));
        }
    }

    fn update(&self) {
        let status = self.status.borrow().clone();
        self.show_camera(self.wanted() && status.ring && status.video);
        if !self.wanted() {
            // Unmapped, so taps reach the dashboard again.
            self.window.set_visible(false);
            return;
        }
        let w = self.words;
        let ringing = status.state == "ringing";
        // The caller by the name the registrar gives it: the door station, or
        // whoever else calls.
        let fallback = if status.ring {
            w.door_station
        } else {
            w.incoming_call
        };
        self.caller.set_text(if status.caller.is_empty() {
            fallback
        } else {
            &status.caller
        });
        let calling = status.state == "calling";
        if calling {
            self.sub.set_text(w.calling);
        } else if ringing {
            self.sub.set_text(if status.ring {
                w.at_the_door
            } else {
                w.incoming_call
            });
        } else {
            self.sub.set_text(&self.call_text());
        }
        self.answer.set_label(w.answer);
        self.answer.set_visible(ringing);
        self.door.set_label(w.door);
        // The door code goes only to the door station: the agent says when
        // the door can be opened, and the screen never offers it to anyone
        // else.
        self.door
            .set_visible(
                status.state == "in_call" && status.ring && status.door && !status.outgoing,
            );
        if self.notice.borrow().as_ref().is_some_and(|n| n.sent) {
            self.door.add_css_class("sent");
        } else {
            self.door.remove_css_class("sent");
        }
        self.hangup
            .set_label(if ringing { w.decline } else { w.hangup });
        self.window.set_visible(true);
    }
}

// One connection per preview, separate from watch and button commands.
// The agent supplies fixed-size RGB frames, never the camera URL or audio.
async fn stream(control: &str, picture: &gtk::Picture) -> Result<(), glib::Error> {
    let client = gio::SocketClient::new();
    client.set_timeout(5);
    let address = gio::UnixSocketAddress::new(std::path::Path::new(control));
    let conn = client.connect_future(&address).await?;
    conn.output_stream()
        .write_all_future(b"video\n", glib::Priority::DEFAULT)
        .await
        .map_err(|(_, e)| e)?;
    let input = conn.input_stream();
    const WIDTH: usize = 640;
    const HEIGHT: usize = 360;
    const STRIDE: usize = WIDTH * 3;
    loop {
        let (frame, n, error) = input
            .read_all_future(vec![0u8; STRIDE * HEIGHT], glib::Priority::DEFAULT)
            .await
            .map_err(|(_, e)| e)?;
        if n != frame.len() || error.is_some() {
            return Ok(());
        }
        let texture = gdk::MemoryTexture::new(
            WIDTH as i32,
            HEIGHT as i32,
            gdk::MemoryFormat::R8g8b8,
            &glib::Bytes::from_owned(frame),
            STRIDE,
        );
        picture.set_paintable(Some(&texture));
        picture.set_visible(true);
    }
}

fn main() {
    let control = da_overlay::control_arg("/run/da-intercom/control.sock");
    gtk::init().expect("GTK");
    let _overlay = Overlay::new(control);
    glib::MainLoop::new(None, false).run();
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn german_is_spoken() {
        assert!(LABELS.iter().any(|(lang, _)| *lang == "de"));
    }

    #[test]
    fn a_state_line_is_read() {
        let s = parse(
            r#"{"state":"ringing","caller":"Haustür","number":"10","ring":true,"door":true}"#,
        )
        .unwrap();
        assert_eq!(
            (s.state.as_str(), s.caller.as_str(), s.ring, s.door),
            ("ringing", "Haustür", true, true)
        );
        // Only true is true, and a caller that is not a string is no caller.
        let s = parse(r#"{"state":"in_call","caller":5,"ring":"yes","door":1}"#).unwrap();
        assert_eq!((s.caller.as_str(), s.ring, s.door), ("", false, false));
    }

    #[test]
    fn outgoing_is_read() {
        let s = parse(r#"{"state":"calling","caller":"600","outgoing":true}"#).unwrap();
        assert!(s.outgoing);
        for line in [
            r#"{"state":"calling","outgoing":"yes"}"#,
            r#"{"state":"calling","outgoing":1}"#,
            r#"{"state":"calling"}"#,
        ] {
            assert!(!parse(line).unwrap().outgoing, "{line}");
        }
    }

    #[test]
    fn how_long_a_state_may_last() {
        assert_eq!(stuck("calling", true), Some(120));
        assert_eq!(stuck("in_call", true), Some(3600));
        assert_eq!(stuck("in_call", false), Some(900));
        assert_eq!(stuck("ringing", false), Some(120));
        assert_eq!(stuck("idle", false), None);
    }

    #[test]
    fn a_line_without_a_state_cannot_be_read() {
        for line in ["garbage", "[]", r#"{"caller":"x"}"#, r#"{"state":3}"#] {
            assert!(parse(line).is_err(), "{line}");
        }
    }
}
