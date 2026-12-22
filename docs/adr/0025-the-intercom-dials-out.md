---
status: proposed
---

# The intercom dials out

The intercom answers the door station and any other call its registrar puts through ([0023](0023-the-intercom-is-a-baresip-agent-on-the-device.md)). It can now also call: a number typed on a keypad, or a name picked from a quick-dial list, through the same account and the same registrar. The device takes the place of a phone on the wall for the calls inside a home: the other rooms, the Fritz!Box's phones, an Asterisk's extensions. It is not a full phone: no call history, no contacts of its own, no voicemail. It is part of the licensed intercom, and needs nothing that the intercom does not already hold.

A prototype on branch `prototype/dialer` showed that dialling out through the agent works, and settled the layout on 800×480 up to 1920×1200, in landscape and portrait.

**1. The agent places the call.** The control socket takes `dial <number>`, and the agent passes it to baresip's `dial`, which completes a bare number with the account's registrar. A number is 1 to 32 of `0`–`9`, `*` and `#`, with an optional leading `+`; anything else is refused, so no SIP address, host or parameter reaches baresip. The agent refuses `dial` unless it is registered and no call rings or is under way.

baresip reports the call with `CALL_OUTGOING`. The agent's state becomes **`calling`** while the far end rings, with the number as `caller` and `number`, and `ring` false. From `CALL_ESTABLISHED` on it is `in_call`, as for any call, and `CALL_CLOSED` ends it. A call the device placed is never a ring, whatever the number: `door` is refused in it and the ring screen never shows Open door. The agent's status says so with `outgoing: true`, from `calling` to the end of the call.

**2. A call the device placed may last 60 minutes.** A ring and a call that came in keep the 15 minutes of [0023](0023-the-intercom-is-a-baresip-agent-on-the-device.md): a talk at the door is not a phone call, but a call someone chose to make is. The ring screen gets out of the way after the same limit.

**3. Home Assistant sees `in_call`.** The integration's intercom status is an enum of the states it knows, and an OS that sends one it does not know breaks the sensor. Devices update the OS and Home Assistant updates the integration at different times. So the daemon reports `calling` to Home Assistant as `in_call`. Through the whole of a call the device placed, ringing or answered, the caller fields are empty: nobody called the device, and the number dialled is the household's business. `calling` stays between the agent, the dialer and the ring screen. While the device calls out, the intercom is busy: the screen saver stays away and does not come back until the call ends. A call the device placed counts in neither `rings` nor `calls`, and fires no event.

Home Assistant cannot dial in this version.

**4. The quick-dial list is set from Home Assistant.** Up to 20 entries, each a name (1 to 40 characters, no control characters) and a number as in point 1, in the order Home Assistant gives them. `POST /api/ha/intercom` takes `{"quick_dial": [{"name": …, "number": …}, …]}`, refused whole if any entry is invalid, and an empty list clears it. The snapshot's `intercom` section carries the list as set. TLS only, like every intercom setting. The daemon keeps it in `intercom.json` and writes it for the dialer to `quick-dial.json` in its state directory, 0640 and group `intercom-control`, which the kiosk user is in. The list is no secret, but a household's numbers are nobody else's business. An integration too old to set it leaves it empty, and the dialer shows the keypad alone.

In the integration it is a step of the intercom's options, one entry per line as `Name = number`.

**5. The dialer is a layer-shell overlay.** `da-dialer` is a Rust and GTK4 overlay on `da-overlay` ([0024](0024-the-overlays-are-rust-and-gtk4-drawn-in-software.md)), over the whole screen, the bar included:
- the number typed so far, a 3×4 keypad, and a row with Close, Call and backspace
- the quick-dial list beside the keypad, and under it when the screen is taller than wide. It scrolls when it does not fit, and is left out when empty
- a line that says whether the intercom can call: ready, not registered, or busy. Call is taken only while the intercom is idle and a number is typed
- a tap on a quick-dial entry calls it at once
- it hides after 60 seconds without a tap, so a dialer left open never sits over the dashboard or keeps the screen saver away

It starts when the bar's button is tapped, and stays running hidden after that: a later tap shows or hides it, over a socket in the kiosk user's runtime directory. It hides when a call starts, the device's or anyone's, since the ring screen shows every call, and forgets the typed number once the call is placed. Its labels are in English and German.

**6. The bar shows 📞 only when the dialer can be used.** A Waybar module whose `exec` is `da-dialer bar`, which follows the agent's state and prints the button only while the intercom is idle: registered, with no call ringing or under way. It prints nothing otherwise, so the dialer never comes up over a call and its Hang up. The keypad sends no tones during a call (an Asterisk menu, a Fritz!Box `**` code); that is left for later, and would have to be refused in a ring so the door code stays the only way to open the door. A pill like the bar's other buttons, with the icon alone on both bars, as the voice assistant's 🎙: the labelled bar needs all of 800 px already (`tests/kiosk-bar.nix`). On builds without the intercom there is no module.

**7. The ring screen shows `calling`.** The number, "Calling…" ("Wird angerufen…"), and Hang up. Then the call as for any other.

## Considered Options

- **Quick dial from the registrar's phone book** (a Fritz!Box's, over TR-064, or CardDAV). The device would need credentials for one more service, and reach beyond the registrar it is fenced to. Each registrar speaks its own.
- **Quick dial from recent calls.** A history the device would have to keep, of calls that a household may not want on a screen in the hall. Left for later.
- **A new `calling` state in Home Assistant.** More exact, but an older integration would break on it. It can come once the integration knows it, behind a field the integration announces.
- **The dialer in the ring screen's process.** One GTK less, but the ring screen must never get stuck over the dashboard, and a dialer that takes typing is a different surface. [0024](0024-the-overlays-are-rust-and-gtk4-drawn-in-software.md) keeps one program per overlay.
- **A dialer page in the dashboard, or a SIP app** such as GNOME Calls. Declined for the reasons in [0023](0023-the-intercom-is-a-baresip-agent-on-the-device.md): a second SIP stack, a second ring, and a browser holding the microphone.

## Consequences

- The intercom is still fenced to the LAN, so a number outside the home is reached only if the registrar routes it out.
- `CONTEXT.md` gains **Dialer**, **Outgoing call** and **Quick dial**. An outgoing call is not a **Call** in that sense: a call is someone calling the device.
- The work goes on `feat/intercom`, as commits after the intercom's own, since neither is released. `just vm-res` and the Sway hook it needs land first, as their own `chore`.
- `tests/intercom.nix` dials an Asterisk extension and checks `calling`, `in_call`, hang-up, the refused door code and the state Home Assistant sees. `tests/intercom-overlay.nix` taps the dialer and the ring screen through a call.
- The dev VM keeps Asterisk as registrar and its own unit that runs the agent with a fixed account and a quick-dial list, bypassing the daemon and the license (`modules/vm.nix`), so `just vm` can place a call without a Fritz!Box or Home Assistant. The daemon's part (`in_call` for Home Assistant, the screen saver, `quick-dial.json`) is covered by the NixOS tests instead.
- Left for later: tones from the keypad during a call, recent calls, dialling from Home Assistant, a `calling` state in Home Assistant, and calls between devices by name.
