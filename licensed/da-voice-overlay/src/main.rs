// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

//! The voice assistant's avatar, over the whole screen while a request is
//! under way.
//!
//! A wlr-layer-shell surface on the overlay layer (docs/adr/0019; Rust and
//! GTK4 since docs/adr/0024), so it sits above Chromium, the bar and the
//! keyboard whatever page is open. It watches the agent's state over the
//! control socket (licensed/da-voice-agent, ServeControl) and is unmapped
//! while the agent is idle, so taps reach the dashboard.
//!
//! The avatar is the brand mark come to life: the dark plate is the head, the
//! two white tiles are its eyes and the amber tile its mouth.
//!
//! - listening: the eyes are open and the mouth breathes; a tap ends the
//!   request, as the bar button does
//! - processing: the eyes look about, the mouth shrinks to a thinking line
//! - responding: the mouth talks
//! - error: the eyes squint, the mouth goes small; only as the end of a request
//!
//! It gets out of the way whenever it cannot be sure it is wanted: a tap the
//! agent does not take, a state that has not changed for a minute (the agent
//! ends a request well before that), or a control socket that closes.

use std::cell::{Cell, RefCell};
use std::f64::consts::PI;
use std::rc::Rc;
use std::time::{Duration, Instant};

use da_overlay::gtk::{self, cairo, glib, prelude::*};

const PLATE: (f64, f64, f64) = (
    0x23 as f64 / 255.0,
    0x21 as f64 / 255.0,
    0x1D as f64 / 255.0,
);
const WHITE: (f64, f64, f64) = (1.0, 1.0, 1.0);
const AMBER: (f64, f64, f64) = (
    0xE8 as f64 / 255.0,
    0xA3 as f64 / 255.0,
    0x3D as f64 / 255.0,
);

struct Words {
    listening: &'static str,
    processing: &'static str,
    error: &'static str,
}

// English first: what any language not here gets.
static LABELS: [(&str, Words); 2] = [
    (
        "en",
        Words {
            listening: "Listening…",
            processing: "Thinking…",
            error: "Sorry, that didn't work",
        },
    ),
    (
        "de",
        Words {
            listening: "Ich höre zu…",
            processing: "Ich denke nach…",
            error: "Das hat leider nicht geklappt",
        },
    ),
];

impl Words {
    fn label(&self, state: &str) -> &'static str {
        match state {
            "listening" => self.listening,
            "processing" => self.processing,
            "error" => self.error,
            _ => "",
        }
    }
}

/// The states a request goes through; with an error, what is shown.
/// Everything else, an unknown state included, is nothing on screen.
const REQUEST: [&str; 3] = ["listening", "processing", "responding"];

const STUCK: Duration = Duration::from_secs(60); // in one state before it gets out of the way
const FRAME: Duration = Duration::from_millis(33); // about 30 a second
const FADE: f64 = 0.25; // seconds in and out
const BACKDROP: f64 = 0.6; // how dark the screen goes behind the avatar

const CSS: &str = "window.da-voice-overlay { background: transparent; font-family: sans-serif; }";

fn rounded(cr: &cairo::Context, x: f64, y: f64, w: f64, h: f64, r: f64) {
    let r = r.min(w / 2.0).min(h / 2.0).max(0.0);
    cr.new_sub_path();
    cr.arc(x + w - r, y + r, r, -PI / 2.0, 0.0);
    cr.arc(x + w - r, y + h - r, r, 0.0, PI / 2.0);
    cr.arc(x + r, y + h - r, r, PI / 2.0, PI);
    cr.arc(x + r, y + r, r, PI, 3.0 * PI / 2.0);
    cr.close_path();
}

/// Where the avatar and its label go on a screen of w by h, with room for
/// all they move: the plate's unit, the label's size, and the box that holds
/// them (left, top, width, height).
fn layout(w: f64, h: f64) -> (f64, f64, (i32, i32, i32, i32)) {
    // The plate is the mark's, 60x36 units (website/static/brand/mark-wide.svg).
    let unit = (w * 0.5 / 60.0).min(h * 0.45 / 36.0);
    let font = (3.2 * unit).max(18.0);
    let bw = (80.0 * unit).max(16.0 * font);
    let top = h / 2.0 - 24.0 * unit;
    let bh = h / 2.0 + 24.0 * unit + 2.0 * font - top;
    (
        unit,
        font,
        (
            (w / 2.0 - bw / 2.0) as i32,
            top as i32,
            bw as i32 + 1,
            bh as i32 + 1,
        ),
    )
}

struct Overlay {
    control: String,
    words: &'static Words,
    window: gtk::Window,
    // Two drawing areas, so a frame repaints only the avatar once faded in:
    // the overlays draw in software. Neither is faded by GTK (an opacity
    // below 1 renders the whole window offscreen, every frame of a fade):
    // each draws its own.
    backdrop: gtk::DrawingArea,
    face: gtk::DrawingArea,

    state: RefCell<String>,
    quiet: Cell<bool>,
    since: Cell<Instant>,
    /// Counts state changes: what a tap saw, to tell whether anything has
    /// happened since.
    generation: Cell<u64>,
    opacity: Cell<f64>,
    dismissed: Cell<bool>,
    ticking: Cell<bool>,
    last_tap: Cell<Option<Instant>>,
}

impl Overlay {
    fn new(control: String) -> Rc<Self> {
        let window = da_overlay::overlay_window("da-voice-overlay", CSS);
        let backdrop = gtk::DrawingArea::new();
        let face = gtk::DrawingArea::new();
        face.set_halign(gtk::Align::Center);
        face.set_valign(gtk::Align::Start);
        let layers = gtk::Overlay::new();
        layers.set_child(Some(&backdrop));
        layers.add_overlay(&face);
        window.set_child(Some(&layers));

        let overlay = Rc::new(Overlay {
            control,
            words: da_overlay::words(&LABELS),
            window,
            backdrop,
            face,
            state: RefCell::new("idle".into()),
            quiet: Cell::new(false),
            since: Cell::new(Instant::now()),
            generation: Cell::new(0),
            opacity: Cell::new(0.0),
            dismissed: Cell::new(false),
            ticking: Cell::new(false),
            last_tap: Cell::new(None),
        });

        let o = overlay.clone();
        overlay.backdrop.set_draw_func(move |_, cr, _, _| {
            cr.set_operator(cairo::Operator::Source);
            cr.set_source_rgba(0.0, 0.0, 0.0, BACKDROP * o.opacity.get());
            let _ = cr.paint();
        });
        let o = overlay.clone();
        overlay
            .face
            .set_draw_func(move |area, cr, aw, _| o.draw(area, cr, aw));

        // A press, from a finger or a pointer, anywhere on the screen.
        let click = gtk::GestureClick::new();
        let o = overlay.clone();
        click.connect_pressed(move |_, _, _, _| o.tapped());
        overlay.window.add_controller(click);

        let (on_line, on_gone) = (overlay.clone(), overlay.clone());
        da_overlay::watch(
            overlay.control.clone(),
            move |line| {
                if let Some(("state", s)) = line.trim().split_once(' ') {
                    on_line.set_state(s);
                }
                Ok(())
            },
            // The agent is off or restarting: nothing to show until it is back.
            move || on_gone.set_state("idle"),
        );
        overlay
    }

    // --- the agent's state

    fn set_state(self: &Rc<Self>, s: &str) {
        if *self.state.borrow() == s {
            return;
        }
        println!("state: {s}");
        // An error is shown only as the end of a request. On its own it is
        // the wake word detector failing, which the agent retries every few
        // seconds: the bar shows that, the whole screen must not.
        let in_request = REQUEST.contains(&self.state.borrow().as_str());
        self.quiet.set(s == "error" && !in_request);
        self.state.replace(s.to_string());
        self.since.set(Instant::now());
        self.generation.set(self.generation.get() + 1);
        self.dismissed.set(false);
        self.animate();
    }

    fn wanted(&self) -> bool {
        let state = self.state.borrow();
        (REQUEST.contains(&state.as_str()) || *state == "error")
            && !self.quiet.get()
            && !self.dismissed.get()
    }

    fn get_out_of_the_way(self: &Rc<Self>, generation: u64, why: &str) {
        // Only if nothing has happened since: a newer state decides for itself.
        if self.generation.get() == generation && !self.dismissed.get() {
            println!("out of the way: {why}");
            self.dismissed.set(true);
            self.animate();
        }
    }

    // --- taps

    fn tapped(self: &Rc<Self>) {
        // GTK can report one tap twice, as a touch and as the pointer press it
        // emulates for it; the second would start the request it just ended.
        let now = Instant::now();
        if self
            .last_tap
            .get()
            .is_some_and(|t| now - t < Duration::from_millis(500))
        {
            return;
        }
        self.last_tap.set(Some(now));
        let state = self.state.borrow().clone();
        println!("tapped while {state}");
        if state == "listening" {
            // "I'm done talking", as the bar button. If the agent does not
            // take it, nothing else will end the request from here.
            let generation = self.generation.get();
            let o = self.clone();
            glib::spawn_future_local(async move {
                if !da_overlay::command(&o.control, "ptt", 2).await {
                    o.get_out_of_the_way(generation, "the agent did not take the tap");
                }
            });
        } else {
            // Nothing to stop from here: get out of the way until the next state.
            self.dismissed.set(true);
            self.animate();
        }
    }

    // --- the clock: runs only while something is on screen

    fn animate(self: &Rc<Self>) {
        if self.wanted() && !self.window.is_visible() {
            self.window.set_visible(true);
        }
        if !self.ticking.replace(true) {
            let o = self.clone();
            glib::timeout_add_local(FRAME, move || o.tick());
        }
    }

    fn tick(self: &Rc<Self>) -> glib::ControlFlow {
        if self.wanted() && self.since.get().elapsed() > STUCK {
            self.get_out_of_the_way(
                self.generation.get(),
                &format!("no change in {} s", STUCK.as_secs()),
            );
        }
        let step = FRAME.as_secs_f64() / FADE;
        let opacity = if self.wanted() {
            (self.opacity.get() + step).min(1.0)
        } else {
            (self.opacity.get() - step).max(0.0)
        };
        if self.opacity.replace(opacity) != opacity {
            self.backdrop.queue_draw();
        }
        if opacity == 0.0 && !self.wanted() {
            // Unmapped, so taps reach the dashboard again.
            self.window.set_visible(false);
            self.ticking.set(false);
            return glib::ControlFlow::Break;
        }
        let (w, h) = (self.window.width() as f64, self.window.height() as f64);
        if w > 0.0 && h > 0.0 {
            let (_, _, (_, top, bw, bh)) = layout(w, h);
            if (
                self.face.content_width(),
                self.face.content_height(),
                self.face.margin_top(),
            ) != (bw, bh, top)
            {
                self.face.set_content_width(bw);
                self.face.set_content_height(bh);
                self.face.set_margin_top(top);
            }
        }
        self.face.queue_draw();
        glib::ControlFlow::Continue
    }

    // --- drawing

    /// Draws the avatar into its box, in the screen's coordinates.
    fn draw(&self, _area: &gtk::DrawingArea, cr: &cairo::Context, aw: i32) {
        let (w, h) = (self.window.width() as f64, self.window.height() as f64);
        if w <= 0.0 || h <= 0.0 {
            return;
        }
        let (unit, font, (_, top, _, _)) = layout(w, h);
        // The box is centred across the screen and sits at top.
        cr.translate(-(w - aw as f64) / 2.0, -(top as f64));

        let state = self.state.borrow().clone();
        let t = self.since.get().elapsed().as_secs_f64();
        let opacity = self.opacity.get();
        let u = unit * (0.85 + 0.15 * opacity);
        let x0 = w / 2.0 - 30.0 * u;
        let mut y0 = h / 2.0 - 18.0 * u - 2.0 * unit;
        if state != "error" {
            y0 += (t * 2.0).sin() * 0.6 * u;
        }

        if opacity < 1.0 {
            // Fading: the avatar as one layer, so its parts don't show
            // through each other.
            cr.push_group();
        }
        let (r, g, b) = PLATE;
        cr.set_source_rgb(r, g, b);
        rounded(cr, x0, y0, 60.0 * u, 36.0 * u, 8.0 * u);
        let _ = cr.fill();
        draw_face(cr, &state, x0, y0, u, t);
        if opacity < 1.0 {
            let _ = cr.pop_group_to_source();
            let _ = cr.paint_with_alpha(opacity);
        }

        let label = self.words.label(&state);
        if !label.is_empty() {
            cr.select_font_face(
                "sans-serif",
                cairo::FontSlant::Normal,
                cairo::FontWeight::Bold,
            );
            cr.set_font_size(font);
            if let Ok(ext) = cr.text_extents(label) {
                cr.move_to(
                    w / 2.0 - ext.width() / 2.0 - ext.x_bearing(),
                    y0 + 36.0 * u + 8.0 * unit,
                );
                cr.set_source_rgba(1.0, 1.0, 1.0, 0.9 * opacity);
                let _ = cr.show_text(label);
            }
        }
    }
}

fn draw_face(cr: &cairo::Context, s: &str, x0: f64, y0: f64, u: f64, t: f64) {
    // In the mark the white tiles sit side by side over the amber one; as a
    // face they are two eyes level with each other and the amber tile a
    // mouth under both. Units are the plate's.
    let mut eye_h = 14.0;
    let mut look = 0.0;
    match s {
        "listening" => eye_h += (t * 3.0).sin(),
        "processing" => look = (t * 1.6).sin() * 4.0,
        "error" => eye_h = 4.0,
        _ => {}
    }
    if (s == "listening" || s == "responding") && t % 4.0 > 3.85 {
        eye_h *= 0.15; // a blink
    }
    let eye_y = 6.0 + (14.0 - eye_h) / 2.0;
    let (r, g, b) = WHITE;
    cr.set_source_rgb(r, g, b);
    for ex in [8.0, 34.0] {
        rounded(
            cr,
            x0 + (ex + look) * u,
            y0 + eye_y * u,
            18.0 * u,
            eye_h * u,
            3.5 * u,
        );
        let _ = cr.fill();
    }

    let (mut mouth_w, mut mouth_h) = (44.0, 7.0);
    match s {
        "listening" => mouth_h += 1.5 * (t * 3.0).sin(),
        "processing" => (mouth_w, mouth_h) = (20.0 + 6.0 * (t * 2.4).sin(), 3.5),
        "responding" => mouth_h = 3.0 + 5.0 * (t * 9.0).sin().abs() * (0.6 + 0.4 * (t * 2.3).sin()),
        "error" => (mouth_w, mouth_h) = (24.0, 3.5),
        _ => {}
    }
    let (r, g, b) = AMBER;
    cr.set_source_rgb(r, g, b);
    rounded(
        cr,
        x0 + (30.0 - mouth_w / 2.0) * u,
        y0 + (25.75 + (7.0 - mouth_h) / 2.0) * u,
        mouth_w * u,
        mouth_h * u,
        (mouth_h / 2.0).min(3.5) * u,
    );
    let _ = cr.fill();
}

fn main() {
    let control = da_overlay::control_arg("/run/da-voice/control.sock");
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
    fn every_shown_state_but_responding_has_words() {
        for (_, w) in &LABELS {
            for s in ["listening", "processing", "error"] {
                assert!(!w.label(s).is_empty(), "{s}");
            }
            assert_eq!(w.label("responding"), "");
        }
    }

    #[test]
    fn the_avatar_and_its_label_fit_in_their_box() {
        // Portrait and landscape: the plate, at its largest, inside the box.
        for (w, h) in [(1200.0, 1920.0), (1920.0, 1080.0), (800.0, 480.0)] {
            let (unit, font, (x, top, bw, bh)) = layout(w, h);
            let (x, top, bw, bh) = (x as f64, top as f64, bw as f64, bh as f64);
            let (px, py) = (
                w / 2.0 - 30.0 * unit,
                h / 2.0 - 18.0 * unit - 2.0 * unit - 0.6 * unit,
            );
            assert!(
                px >= x && px + 60.0 * unit <= x + bw,
                "{w}x{h}: plate across"
            );
            assert!(
                py >= top && py + 36.0 * unit + 1.2 * unit + 8.0 * unit + font <= top + bh,
                "{w}x{h}: plate down"
            );
        }
    }
}
