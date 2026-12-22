// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

//! The intercom's dialer (docs/adr/0025): a keypad over the whole screen that
//! places an outgoing call through the intercom agent
//! (licensed/da-intercom-agent, `dial <number>` on its control socket). Once
//! the call is placed the ring screen (da-intercom-overlay) shows it, so the
//! dialer hides whenever a call starts, the device's or anyone's.
//!
//! - the number typed so far, a 3×4 keypad, and Close, Call and backspace.
//!   Call is taken only while the intercom is idle and a number is typed
//! - the quick-dial list (`--quick-dial`, written by the daemon from what Home
//!   Assistant set), read on every show: beside the keypad, under it when the
//!   screen is taller than wide, scrolling when it does not fit, and left out
//!   when empty. A tap on an entry calls it at once
//! - it hides after `--idle-seconds` (60) without a tap, so a dialer left open
//!   never sits over the dashboard or keeps the screen saver away
//!
//! The bar's button runs it. The first run stays in the background once
//! hidden; each later run tells it to show or hide, over
//! $XDG_RUNTIME_DIR/da-dialer.sock, and exits.
//!
//! `da-dialer bar` is the bar's module instead: it follows the agent and
//! prints the button, as one Waybar JSON line per change, only while the
//! intercom is idle, so the dialer never comes up over a call.
//!
//! Log lines on stdout, which the VM test reads: `layout <name> <x> <y>` for
//! each button once per show (the centre, in window coordinates), `dial
//! <number>` and `hidden <why>`.

use std::cell::{Cell, RefCell};
use std::io::{BufRead, BufReader, Write};
use std::path::{Path, PathBuf};
use std::rc::Rc;
use std::time::{Duration, Instant};

use da_overlay::gtk::{self, gio, gio::prelude::SocketClientExt, glib, graphene, prelude::*};

struct Words {
    ready: &'static str,
    unregistered: &'static str,
    busy: &'static str,
    off: &'static str,
    failed: &'static str,
    quick_dial: &'static str,
}

// English first: what any language not here gets.
static LABELS: [(&str, Words); 2] = [
    (
        "en",
        Words {
            ready: "Ready",
            unregistered: "Not registered with the registrar",
            busy: "In a call",
            off: "The intercom is off",
            failed: "Could not call",
            quick_dial: "Quick dial",
        },
    ),
    (
        "de",
        Words {
            ready: "Bereit",
            unregistered: "Nicht bei der Registrierungsstelle angemeldet",
            busy: "Im Gespräch",
            off: "Die Gegensprechanlage ist aus",
            failed: "Anruf fehlgeschlagen",
            quick_dial: "Kurzwahl",
        },
    ),
];

const CSS: &str = "
window.da-dialer { background-color: rgba(16, 18, 22, 0.96); font-family: sans-serif; color: white; }
.status { color: rgba(255,255,255,0.65); font-size: 20px; }
.number { color: white; font-size: 36px; font-weight: bold; min-height: 46px; }
window.da-dialer button {
  border-radius: 999px; border: none; background-image: none; box-shadow: none;
  text-shadow: none; outline: none; color: white;
  background-color: rgba(255,255,255,0.10);
}
window.da-dialer button:active { background-color: rgba(255,255,255,0.25); }
button.key { min-width: 96px; min-height: 54px; font-size: 26px; }
button.call, button.call:hover { background-color: #2E9E5B; min-width: 96px; min-height: 54px; font-size: 24px; }
button.call:disabled { background-color: rgba(46,158,91,0.35); color: rgba(255,255,255,0.5); }
button.quick { min-width: 260px; min-height: 54px; font-size: 20px; border-radius: 18px; }
.quick-number { color: rgba(255,255,255,0.55); font-size: 18px; }
.heading { color: rgba(255,255,255,0.65); font-size: 20px; }
";

const KEYS: [&str; 12] = ["1", "2", "3", "4", "5", "6", "7", "8", "9", "*", "0", "#"];

/// The longest number the agent takes.
const MAX_NUMBER: usize = 32;

/// One entry of the quick dial.
#[derive(Debug, PartialEq)]
struct Entry {
    name: String,
    number: String,
}

/// A number the device may dial: 1 to 32 of 0-9, * and #, with an optional
/// leading +. The same rule as validNumber in licensed/da-intercom-agent,
/// which refuses anything else anyway.
fn valid_number(n: &str) -> bool {
    !n.is_empty()
        && n.len() <= MAX_NUMBER
        && n != "+"
        && n.char_indices()
            .all(|(i, c)| c.is_ascii_digit() || c == '*' || c == '#' || (c == '+' && i == 0))
}

/// The quick-dial file: a JSON array of `{"name": …, "number": …}`. A missing
/// or unreadable file is no list, and an entry that is not a name and a valid
/// number is left out.
fn read_quick_dial(path: &Path) -> Vec<Entry> {
    let Ok(text) = std::fs::read_to_string(path) else {
        return Vec::new();
    };
    let Ok(serde_json::Value::Array(list)) = serde_json::from_str(&text) else {
        return Vec::new();
    };
    list.iter()
        .filter_map(|e| {
            let name = e.get("name")?.as_str()?.trim();
            let number = e.get("number")?.as_str()?;
            (!name.is_empty() && valid_number(number)).then(|| Entry {
                name: name.to_string(),
                number: number.to_string(),
            })
        })
        .collect()
}

/// The bar's module for one state of the agent: the button only while idle.
fn bar_line(state: &str) -> String {
    let text = if state == "idle" { "📞" } else { "" };
    format!(r#"{{"text": "{text}"}}"#)
}

/// The number once `key` is tapped: no longer than the agent takes.
fn push_key(number: &str, key: &str) -> String {
    if number.len() + key.len() > MAX_NUMBER {
        return number.to_string();
    }
    format!("{number}{key}")
}

/// Whether Call is taken: only while the intercom is idle and a number is typed.
fn can_call(state: &str, number: &str) -> bool {
    state == "idle" && !number.is_empty()
}

/// A call rings or is under way: the ring screen's.
fn in_a_call(state: &str) -> bool {
    matches!(state, "ringing" | "calling" | "in_call")
}

/// `name X` or `name=X`, as da_overlay::control_arg reads --control.
fn arg(args: &[String], name: &str) -> Option<String> {
    let prefix = format!("{name}=");
    let mut it = args.iter();
    while let Some(a) = it.next() {
        if let Some(v) = a.strip_prefix(&prefix) {
            return Some(v.to_string());
        }
        if a == name {
            return it.next().cloned();
        }
    }
    None
}

/// GTK can report one tap twice, as a touch and as the pointer press it
/// emulates for it. One button tapped again this soon is that.
const TWICE: Duration = Duration::from_millis(150);

struct Dialer {
    control: String,
    quick_dial: PathBuf,
    idle: u32,
    words: &'static Words,
    window: gtk::Window,
    number: gtk::Label,
    status: gtk::Label,
    call: gtk::Button,
    side: gtk::Box,
    list: gtk::Box,
    /// The keypad's buttons by their log names; the quick dial's are added
    /// on each show.
    fixed: Vec<(String, gtk::Button)>,
    quick: RefCell<Vec<(String, gtk::Button)>>,

    state: RefCell<String>,
    failed: Cell<bool>,
    dialling: Cell<bool>,
    /// Counts taps and shows, so the idle timer knows whether anything has
    /// happened since it was set.
    touched: Cell<u64>,
    last_tap: RefCell<Option<(String, Instant)>>,
}

impl Dialer {
    fn new(control: String, quick_dial: PathBuf, idle: u32) -> Rc<Self> {
        let words = da_overlay::words(&LABELS);
        let window = da_overlay::overlay_window("da-dialer", CSS);

        let status = gtk::Label::new(None);
        status.add_css_class("status");
        let number = gtk::Label::new(None);
        number.add_css_class("number");
        number.set_ellipsize(gtk::pango::EllipsizeMode::Start);
        number.set_width_chars(12);

        let grid = gtk::Grid::new();
        grid.set_row_spacing(8);
        grid.set_column_spacing(16);
        grid.set_halign(gtk::Align::Center);
        let mut fixed = Vec::new();
        for (i, key) in KEYS.iter().enumerate() {
            let b = gtk::Button::with_label(key);
            b.add_css_class("key");
            grid.attach(&b, (i % 3) as i32, (i / 3) as i32, 1, 1);
            fixed.push((key.to_string(), b));
        }

        let bottom = gtk::Box::new(gtk::Orientation::Horizontal, 16);
        bottom.set_halign(gtk::Align::Center);
        let close = gtk::Button::with_label("✕");
        close.add_css_class("key");
        let call = gtk::Button::with_label("📞");
        call.add_css_class("call");
        let back = gtk::Button::with_label("⌫");
        back.add_css_class("key");
        bottom.append(&close);
        bottom.append(&call);
        bottom.append(&back);
        fixed.push(("close".into(), close));
        fixed.push(("call".into(), call.clone()));
        fixed.push(("back".into(), back));

        let keypad = gtk::Box::new(gtk::Orientation::Vertical, 8);
        keypad.set_valign(gtk::Align::Center);
        keypad.append(&status);
        keypad.append(&number);
        keypad.append(&grid);
        keypad.append(&bottom);

        // The quick dial, scrolling when it does not fit.
        let list = gtk::Box::new(gtk::Orientation::Vertical, 12);
        let scroll = gtk::ScrolledWindow::new();
        scroll.set_policy(gtk::PolicyType::Never, gtk::PolicyType::Automatic);
        scroll.set_propagate_natural_height(true);
        scroll.set_propagate_natural_width(true);
        scroll.set_child(Some(&list));
        let heading = gtk::Label::new(Some(words.quick_dial));
        heading.add_css_class("heading");
        heading.set_halign(gtk::Align::Start);
        let side = gtk::Box::new(gtk::Orientation::Vertical, 12);
        side.set_valign(gtk::Align::Center);
        side.append(&heading);
        side.append(&scroll);

        let body = gtk::Box::new(gtk::Orientation::Horizontal, 64);
        body.set_halign(gtk::Align::Center);
        body.set_valign(gtk::Align::Center);
        body.append(&keypad);
        body.append(&side);
        window.set_child(Some(&body));

        // Portrait: the quick dial goes under the keypad.
        window.connect_realize(move |w| {
            let Some(surface) = w.surface() else { return };
            let body = body.clone();
            surface.connect_layout(move |_, width, height| {
                let portrait = height > width;
                body.set_orientation(if portrait {
                    gtk::Orientation::Vertical
                } else {
                    gtk::Orientation::Horizontal
                });
                body.set_spacing(if portrait { 24 } else { 64 });
            });
        });

        let d = Rc::new(Dialer {
            control,
            quick_dial,
            idle,
            words,
            window,
            number,
            status,
            call,
            side,
            list,
            fixed,
            quick: RefCell::new(Vec::new()),
            state: RefCell::new("unknown".into()),
            failed: Cell::new(false),
            dialling: Cell::new(false),
            touched: Cell::new(0),
            last_tap: RefCell::new(None),
        });

        for (name, b) in &d.fixed {
            let (o, name) = (d.clone(), name.clone());
            b.connect_clicked(move |_| o.tapped(&name));
        }

        let (on_line, on_gone) = (d.clone(), d.clone());
        da_overlay::watch(
            d.control.clone(),
            move |line| {
                let v: serde_json::Value =
                    serde_json::from_str(line).map_err(|_| format!("cannot read {line:?}"))?;
                let state = v
                    .get("state")
                    .and_then(|s| s.as_str())
                    .ok_or_else(|| format!("cannot read {line:?}"))?;
                on_line.set_state(state.to_string());
                Ok(())
            },
            move || on_gone.set_state("gone".into()),
        );
        d.update();
        d
    }

    // --- taps

    fn tapped(self: &Rc<Self>, name: &str) {
        let now = Instant::now();
        {
            let mut last = self.last_tap.borrow_mut();
            if last
                .as_ref()
                .is_some_and(|(n, t)| n == name && now - *t < TWICE)
            {
                return;
            }
            *last = Some((name.to_string(), now));
        }
        self.touch();
        self.failed.set(false);
        match name {
            "close" => self.hide("close"),
            "call" => self.dial(self.number.text().to_string()),
            "back" => {
                let mut t = self.number.text().to_string();
                t.pop();
                self.number.set_text(&t);
            }
            _ => match name.strip_prefix("quick:") {
                Some(number) => self.dial(number.to_string()),
                None => self.number.set_text(&push_key(&self.number.text(), name)),
            },
        }
        self.update();
    }

    fn dial(self: &Rc<Self>, number: String) {
        if self.dialling.get() || !can_call(&self.state.borrow(), &number) {
            return;
        }
        println!("dial {number}");
        self.dialling.set(true);
        let o = self.clone();
        glib::spawn_future_local(async move {
            let ok = da_overlay::command(&o.control, &format!("dial {number}"), 5).await;
            o.dialling.set(false);
            if ok {
                // The ring screen shows the call from here.
                o.number.set_text("");
                o.hide("dialled");
            } else {
                println!("the agent did not take dial {number}");
                o.failed.set(true);
            }
            o.update();
        });
    }

    // --- the agent's state

    fn set_state(&self, state: String) {
        if *self.state.borrow() == state {
            return;
        }
        println!("state: {state}");
        let call = in_a_call(&state);
        self.state.replace(state);
        self.failed.set(false);
        if call {
            self.hide("call");
        }
        self.update();
    }

    // --- showing and hiding

    fn toggle(self: &Rc<Self>) {
        if self.window.is_visible() {
            self.hide("toggle");
        } else {
            self.show();
        }
    }

    fn show(self: &Rc<Self>) {
        // Never over a call and its Hang up.
        if in_a_call(&self.state.borrow()) {
            println!("not shown during a call");
            return;
        }
        self.fill_quick_dial();
        self.failed.set(false);
        self.update();
        self.window.set_visible(true);
        self.touch();
        self.log_layout();
    }

    fn hide(&self, why: &str) {
        if self.window.is_visible() {
            self.window.set_visible(false);
            println!("hidden {why}");
        }
    }

    /// A tap or a show: hides after `idle` seconds unless another comes.
    fn touch(self: &Rc<Self>) {
        let touched = self.touched.get() + 1;
        self.touched.set(touched);
        let o = self.clone();
        glib::timeout_add_seconds_local_once(self.idle, move || {
            if o.touched.get() == touched {
                o.hide("idle");
            }
        });
    }

    fn fill_quick_dial(self: &Rc<Self>) {
        while let Some(child) = self.list.first_child() {
            self.list.remove(&child);
        }
        let mut quick = Vec::new();
        for entry in read_quick_dial(&self.quick_dial) {
            let b = gtk::Button::new();
            b.add_css_class("quick");
            let row = gtk::Box::new(gtk::Orientation::Horizontal, 12);
            let name = gtk::Label::new(Some(&entry.name));
            name.set_hexpand(true);
            name.set_halign(gtk::Align::Start);
            name.set_ellipsize(gtk::pango::EllipsizeMode::End);
            let number = gtk::Label::new(Some(&entry.number));
            number.add_css_class("quick-number");
            row.append(&name);
            row.append(&number);
            b.set_child(Some(&row));
            let key = format!("quick:{}", entry.number);
            let (o, k) = (self.clone(), key.clone());
            b.connect_clicked(move |_| o.tapped(&k));
            self.list.append(&b);
            quick.push((key, b));
        }
        self.side.set_visible(!quick.is_empty());
        self.quick.replace(quick);
    }

    /// Logs where each button is, once its place is settled: the same in two
    /// frames running.
    fn log_layout(self: &Rc<Self>) {
        let o = self.clone();
        let last = RefCell::new(None::<Vec<String>>);
        self.window.add_tick_callback(move |_, _| {
            let lines = o.layout_lines();
            let settled = !lines.is_empty() && last.borrow().as_ref() == Some(&lines);
            if settled {
                for l in &lines {
                    println!("{l}");
                }
                return glib::ControlFlow::Break;
            }
            last.replace(Some(lines));
            glib::ControlFlow::Continue
        });
    }

    /// `layout <name> <x> <y>` for each button, or none before all are placed.
    fn layout_lines(&self) -> Vec<String> {
        let quick = self.quick.borrow();
        let mut lines = Vec::new();
        for (name, b) in self.fixed.iter().chain(quick.iter()) {
            let (w, h) = (b.width(), b.height());
            if w == 0 || h == 0 {
                return Vec::new();
            }
            let centre = graphene::Point::new(w as f32 / 2.0, h as f32 / 2.0);
            let Some(p) = b.compute_point(&self.window, &centre) else {
                return Vec::new();
            };
            lines.push(format!(
                "layout {name} {} {}",
                p.x().round() as i32,
                p.y().round() as i32
            ));
        }
        lines
    }

    fn update(&self) {
        let state = self.state.borrow().clone();
        let w = self.words;
        self.status.set_text(if self.failed.get() {
            w.failed
        } else {
            match state.as_str() {
                "idle" => w.ready,
                "unregistered" => w.unregistered,
                s if in_a_call(s) => w.busy,
                _ => w.off,
            }
        });
        self.call
            .set_sensitive(!self.dialling.get() && can_call(&state, &self.number.text()));
    }
}

/// `da-dialer bar`: one Waybar line per change, the button only while idle.
/// Without the agent there is no button. Plain blocking I/O: nothing here
/// needs GTK, and stdout is the bar's, so trouble goes to stderr.
fn bar(control: &str) {
    let mut shown = None::<String>;
    let mut print = |state: &str| {
        let line = bar_line(state);
        if shown.as_deref() != Some(line.as_str()) {
            let mut out = std::io::stdout().lock();
            if writeln!(out, "{line}").and_then(|_| out.flush()).is_err() {
                // The bar has gone.
                std::process::exit(0);
            }
            shown = Some(line);
        }
    };
    let mut failed = None::<String>;
    loop {
        let result = (|| -> std::io::Result<()> {
            let mut conn = std::os::unix::net::UnixStream::connect(control)?;
            conn.write_all(b"watch\n")?;
            if failed.take().is_some() {
                eprintln!("control socket: connected");
            }
            for line in BufReader::new(conn).lines() {
                let v: serde_json::Value = serde_json::from_str(&line?).unwrap_or_default();
                print(v.get("state").and_then(|s| s.as_str()).unwrap_or("gone"));
            }
            Ok(())
        })();
        if let Err(e) = result {
            let e = e.to_string();
            if failed.as_deref() != Some(e.as_str()) {
                eprintln!("control socket: {e}");
                failed = Some(e);
            }
        }
        print("gone");
        std::thread::sleep(Duration::from_secs(2));
    }
}

fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();
    let control = da_overlay::control_arg("/run/da-intercom/control.sock");
    if args.first().map(String::as_str) == Some("bar") {
        bar(&control);
        return;
    }
    let quick_dial = arg(&args, "--quick-dial")
        .unwrap_or_else(|| "/var/lib/dashboard-assistant/quick-dial.json".into());
    let idle = arg(&args, "--idle-seconds")
        .and_then(|s| s.parse().ok())
        .filter(|&s| s > 0)
        .unwrap_or(60);

    let runtime = std::env::var("XDG_RUNTIME_DIR").unwrap_or_else(|_| "/tmp".into());
    let me = PathBuf::from(runtime).join("da-dialer.sock");
    let address = gio::UnixSocketAddress::new(&me);

    // Already running: tell it to show or hide, and go.
    if let Ok(conn) = SocketClientExt::connect(
        &gio::SocketClient::new(),
        &address,
        None::<&gio::Cancellable>,
    ) {
        let _ = conn
            .output_stream()
            .write_all(b"toggle\n", None::<&gio::Cancellable>);
        return;
    }
    let _ = std::fs::remove_file(&me);

    gtk::init().expect("GTK");
    let dialer = Dialer::new(control, quick_dial.into(), idle);
    let service = gio::SocketService::new();
    service
        .add_address(
            &address,
            gio::SocketType::Stream,
            gio::SocketProtocol::Default,
            None::<&glib::Object>,
        )
        .expect("toggle socket");
    let d = dialer.clone();
    service.connect_incoming(move |_, _, _| {
        d.toggle();
        false
    });
    service.start();
    dialer.show();
    glib::MainLoop::new(None, false).run();
}

#[cfg(test)]
mod tests {
    use super::*;

    fn quick_dial(name: &str, body: Option<&str>) -> Vec<Entry> {
        let path =
            std::env::temp_dir().join(format!("da-dialer-test-{}-{name}.json", std::process::id()));
        let _ = std::fs::remove_file(&path);
        if let Some(body) = body {
            std::fs::write(&path, body).unwrap();
        }
        let entries = read_quick_dial(&path);
        let _ = std::fs::remove_file(&path);
        entries
    }

    fn entry(name: &str, number: &str) -> Entry {
        Entry {
            name: name.into(),
            number: number.into(),
        }
    }

    #[test]
    fn german_is_spoken() {
        assert!(LABELS.iter().any(|(lang, _)| *lang == "de"));
    }

    #[test]
    fn read_quick_dial_reads_the_list() {
        let list = quick_dial(
            "list",
            Some(r#"[{"name":"Garage","number":"700"},{"name":"Kitchen","number":"+49**610"}]"#),
        );
        assert_eq!(
            list,
            vec![entry("Garage", "700"), entry("Kitchen", "+49**610")]
        );
    }

    #[test]
    fn read_quick_dial_without_a_file_is_empty() {
        assert!(quick_dial("missing", None).is_empty());
    }

    #[test]
    fn read_quick_dial_of_an_empty_file_is_empty() {
        assert!(quick_dial("empty", Some("")).is_empty());
    }

    #[test]
    fn read_quick_dial_of_what_is_not_json_is_empty() {
        assert!(quick_dial("garbage", Some("not json")).is_empty());
        assert!(quick_dial("object", Some("{}")).is_empty());
    }

    #[test]
    fn read_quick_dial_drops_a_bad_entry_and_keeps_the_others() {
        let list = quick_dial(
            "bad",
            Some(concat!(
                r#"[{"name":"Garage","number":"700"},"#,
                r#"{"name":"Somewhere","number":"sip:x"},"#,
                r#"{"name":"Plus","number":"+"},"#,
                r#"{"name":"Long","number":"123456789012345678901234567890123"},"#,
                r#"{"name":"No number"},"#,
                r#"{"name":5,"number":"5"},"#,
                r#""600","#,
                r#"{"name":"Kitchen","number":"610"}]"#
            )),
        );
        assert_eq!(list, vec![entry("Garage", "700"), entry("Kitchen", "610")]);
    }

    #[test]
    fn the_bar_button_only_while_idle() {
        assert_eq!(bar_line("idle"), r#"{"text": "📞"}"#);
        for state in ["in_call", "calling", "ringing", "unregistered", "gone"] {
            assert_eq!(bar_line(state), r#"{"text": ""}"#, "{state}");
        }
    }

    #[test]
    fn push_key_stops_at_32() {
        assert_eq!(push_key("60", "0"), "600");
        let full = "1".repeat(32);
        assert_eq!(push_key(&full, "2"), full);
        assert_eq!(
            push_key(&"1".repeat(31), "#"),
            format!("{}#", "1".repeat(31))
        );
    }

    #[test]
    fn can_call_only_while_idle_with_a_number() {
        assert!(can_call("idle", "600"));
        assert!(!can_call("idle", ""));
        for state in [
            "unregistered",
            "ringing",
            "calling",
            "in_call",
            "error",
            "gone",
        ] {
            assert!(!can_call(state, "600"), "{state}");
        }
    }

    #[test]
    fn an_option_takes_a_value_either_way() {
        let args: Vec<String> = ["bar", "--quick-dial", "/a", "--idle-seconds=5"]
            .map(String::from)
            .to_vec();
        assert_eq!(arg(&args, "--quick-dial").as_deref(), Some("/a"));
        assert_eq!(arg(&args, "--idle-seconds").as_deref(), Some("5"));
        assert_eq!(arg(&args, "--control"), None);
    }
}
