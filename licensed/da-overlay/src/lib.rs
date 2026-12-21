// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

//! What the overlays share (docs/adr/0024): a window over the whole screen on
//! the Sway overlay layer, the agent's control socket, and the device
//! language.
//!
//! Everything runs on GLib's main loop, the socket included (GIO's async
//! calls), so no state crosses threads.

use std::cell::RefCell;
use std::path::Path;
use std::rc::Rc;
use std::time::Duration;

pub use gtk;
use gtk::{gdk, gio, glib, prelude::*};
use gtk4_layer_shell::{Edge, KeyboardMode, Layer, LayerShell};

/// A window over the whole screen on the overlay layer (docs/adr/0019), so it
/// sits above Chromium, the screen saver, the bar and the keyboard whatever
/// page is open: over the bar's reserved strip too, and never taking the
/// keyboard. It is not shown until the overlay calls for it.
pub fn overlay_window(namespace: &str, css: &str) -> gtk::Window {
    let window = gtk::Window::new();
    window.init_layer_shell();
    window.set_namespace(Some(namespace));
    window.set_layer(Layer::Overlay);
    for edge in [Edge::Top, Edge::Bottom, Edge::Left, Edge::Right] {
        window.set_anchor(edge, true);
    }
    window.set_exclusive_zone(-1);
    window.set_keyboard_mode(KeyboardMode::None);
    window.add_css_class(namespace);

    let style = gtk::CssProvider::new();
    style.load_from_string(css);
    gtk::style_context_add_provider_for_display(
        &gdk::Display::default().expect("no display"),
        &style,
        gtk::STYLE_PROVIDER_PRIORITY_APPLICATION,
    );
    window
}

/// The device language's labels, from `(language, labels)` pairs: the kiosk
/// session exports LOCALE from what Home Assistant set (regionEnv in
/// modules/core/kiosk.nix), and the overlays run in that session. Any
/// language not there gets the first, English.
pub fn words<T>(labels: &'static [(&'static str, T)]) -> &'static T {
    let locale = std::env::var("LOCALE").unwrap_or_default().to_lowercase();
    let lang = locale.get(..2).unwrap_or("en");
    labels
        .iter()
        .find(|(l, _)| *l == lang)
        .map_or(&labels[0].1, |(_, w)| w)
}

/// The control socket: `--control PATH` or `--control=PATH`, else `default`.
pub fn control_arg(default: &str) -> String {
    let mut args = std::env::args().skip(1);
    while let Some(arg) = args.next() {
        if let Some(path) = arg.strip_prefix("--control=") {
            return path.to_string();
        }
        if arg == "--control" {
            if let Some(path) = args.next() {
                return path;
            }
        }
    }
    default.to_string()
}

/// Follows the agent: sends `watch` and hands each line it streams back to
/// `on_line`. When the socket cannot be reached, closes, or `on_line` refuses
/// a line, `on_gone` runs (nothing to show until the agent is back) and it
/// tries again 2 seconds later. Each kind of failure is logged once: with the
/// feature off, the default, the socket is missing for good.
pub fn watch(
    control: String,
    on_line: impl FnMut(&str) -> Result<(), String> + 'static,
    on_gone: impl Fn() + 'static,
) {
    let on_line = Rc::new(RefCell::new(on_line));
    glib::spawn_future_local(async move {
        let mut failed: Option<String> = None;
        loop {
            if let Err(e) = follow(&control, &on_line, &mut failed).await {
                if failed.as_deref() != Some(e.as_str()) {
                    println!("control socket: {e}");
                    failed = Some(e);
                }
            }
            on_gone();
            glib::timeout_future(Duration::from_secs(2)).await;
        }
    });
}

async fn follow(
    control: &str,
    on_line: &Rc<RefCell<impl FnMut(&str) -> Result<(), String>>>,
    failed: &mut Option<String>,
) -> Result<(), String> {
    let address = gio::UnixSocketAddress::new(Path::new(control));
    let conn = gio::SocketClient::new()
        .connect_future(&address)
        .await
        .map_err(|e| e.message().to_string())?;
    conn.output_stream()
        .write_all_future(b"watch\n", glib::Priority::DEFAULT)
        .await
        .map_err(|(_, e)| e.message().to_string())?;
    if failed.take().is_some() {
        println!("control socket: connected");
    }
    let lines = gio::DataInputStream::new(&conn.input_stream());
    // Until the agent closes the connection, which is no failure of its own:
    // the connection that follows says what is wrong, if anything.
    while let Some(line) = lines
        .read_line_utf8_future(glib::Priority::DEFAULT)
        .await
        .map_err(|e| e.message().to_string())?
    {
        (on_line.borrow_mut())(&line)?;
    }
    Ok(())
}

/// Sends `cmd` to the agent; whether it answered ok within `timeout` seconds.
pub async fn command(control: &str, cmd: &str, timeout: u32) -> bool {
    let client = gio::SocketClient::new();
    client.set_timeout(timeout);
    let address = gio::UnixSocketAddress::new(Path::new(control));
    let Ok(conn) = client.connect_future(&address).await else {
        return false;
    };
    let line = format!("{cmd}\n").into_bytes();
    if conn
        .output_stream()
        .write_all_future(line, glib::Priority::DEFAULT)
        .await
        .is_err()
    {
        return false;
    }
    let reply = gio::DataInputStream::new(&conn.input_stream())
        .read_line_utf8_future(glib::Priority::DEFAULT)
        .await;
    matches!(reply, Ok(Some(line)) if line.starts_with("ok"))
}

#[cfg(test)]
mod tests {
    use super::*;

    static LABELS: [(&str, &str); 2] = [("en", "Hello"), ("de", "Hallo")];

    #[test]
    fn the_device_language_or_english() {
        for (locale, want) in [
            ("de_DE.UTF-8", "Hallo"),
            ("en_GB", "Hello"),
            ("fr_FR", "Hello"),
            ("", "Hello"),
        ] {
            std::env::set_var("LOCALE", locale);
            assert_eq!(*words(&LABELS), want, "{locale}");
        }
    }
}
