---
status: proposed
---

# The intercom is a baresip agent on the device

The intercom is an app: the device is the indoor station of a SIP door intercom. The door station rings, the screen wakes, and whoever is at the device answers, talks to the visitor and opens the door. Home Assistant sees each ring and the call, and can answer, hang up and open the door too. It is a licensed feature ([0021](0021-licensed-features-live-in-licensed-and-are-checked-online.md)), so everything below lives in `licensed/`.

SIP carries audio. A separate, optional RTSP stream supplies door video. Several devices ringing together needs nothing from us: the registrar rings a group of devices at once and cancels the others when one answers, as a Fritz!Box does with a group of internal numbers.

**1. baresip, run by an agent of our own.** `da-intercom-agent` is Go without cgo, like the voice agent ([0018](0018-voice-assistant-speaks-wyoming-through-the-daemon.md)). It writes baresip's configuration into its runtime directory, starts baresip as its child, and drives it over baresip's `ctrl_tcp` module (JSON in netstrings). baresip comes from nixpkgs, built with only the modules an intercom needs:
- `account`, `menu`, `ctrl_tcp` and `netroam`
- `pipewire`, `auconv` and `auresamp`
- the codecs `g711`, `g722` and `opus`
- `stun` and `ice`

baresip and its libraries add about 5.5 MiB to an image that already has PipeWire, and the agent about 3.6 MiB. The nixpkgs default would bring ffmpeg, GTK, GStreamer and SDL with it. The `boards-ship-intercom` check holds the total under 10 MiB.

**2. The agent holds the microphone and the network.** Every other process keeps these apart: the daemon is on the network and may not reach PipeWire, and the voice agent records but has no network at all. A phone needs both, so the agent is contained instead:
- **LAN only.** `IPAddressDeny=any`, with `IPAddressAllow=` the private, link-local and loopback ranges. The door station and the registrar are on the LAN, like Home Assistant ([0002](0002-home-assistant-talks-to-devices-over-https-not-mqtt.md)). baresip speaks IPv4 only (`net_af ipv4`): a home's global IPv6 prefix changes and cannot be named in the allow list.
- **Calls only through its registrar.** baresip's `filter_registrar udp`, with the account's `check_origin`, rejects a request from any address but the registrar's, so nobody on the LAN can ring the device directly. With `call_max_calls 1`, a second ring during a call is answered busy.
- **It never answers by itself** (`answermode=manual`).
- **The microphone is open only during a call.** baresip opens its capture stream when a call is answered and closes it at hang-up. The ring only plays.
- **Only the agent reaches baresip.** `ctrl_tcp` listens on loopback TCP and accepts one connection, and a new one replaces the old. A firewall rule rejects every connection to its port that does not come from the `intercom` user (`iptables … -m owner ! --uid-owner intercom -j REJECT`). Otherwise any local process could take the connection over and answer a call.

**3. Home Assistant still dials the device.** The device registers with its registrar, which is the device talking to the Fritz!Box, not to Home Assistant. Sendspin streams out of band the same way. Home Assistant reaches the intercom through the device API, as every other app does.

**4. Set from Home Assistant, over TLS only.** The integration sets the registrar, user name, password, door code and door station with `POST /api/ha/intercom`. It is refused on the cleartext listener, as the voice settings are, because whoever could set them there could listen in. The daemon keeps them in `intercom.json`. The agent gets them from `intercom.env`, which systemd reads before the sandbox applies, as `voice.env` today. Both hold the password, so both are 0600 and the daemon's alone. The values in `intercom.env` are single-quoted, and a value with a quote, a backslash, a space or one of baresip's separators (`;`, `,`, `<`, `>`) is refused rather than escaped: baresip has no quoting for them. The password and the door code never appear in a snapshot.

**5. Only the door station's calls are rings, and only they get the door code.** The registrar puts any phone through to the device, not only the door station: another indoor station, a phone on the same Fritz!Box. Treated as the door, such a call would show Open door and send the door code to whoever placed it. So the door station is named by its number, as the registrar presents it (on a Fritz!Box, its internal number), and the agent compares the user part of each caller's SIP address with it. Only the registrar can put a number there, because the device takes calls from nobody else (`filter_registrar`). A call from that number is a ring. Any other call is answered, talked to and hung up the same way, but the agent refuses `door` in it, the ring screen never offers Open door, and Home Assistant counts and announces it apart from the rings. Without a door station set, every call is such a call and nobody can open the door from the device.

**6. The ring screen is a layer-shell overlay.** `da-intercom-overlay` is drawn above the dashboard, the bar and the keyboard whatever page is open, for the reasons in [0019](0019-the-voice-overlay-is-a-layer-shell-surface.md). It is mapped only while a call rings or is under way: Answer and Decline while it rings, Open door and Hang up during the call. A call from anyone but the door station says "Incoming call" instead of "Someone is at the door", and never shows Open door. A tap on Open door says what came of it for 3 seconds, in place of the call's duration: "Door code sent", with the button turned green and taking no second tap meanwhile, or "Could not open the door" when the agent refused, with the button ready for another try. A surface that swallows every tap must never get stuck, so it leaves when the agent's control socket closes or sends something it cannot read.

A ring, or anyone else's call, also turns the display on and stops the screen saver, as a voice request does. The saver does not come back while a call rings or is under way.

**7. Found by name through the system resolver.** baresip resolves names with its own DNS client by default, which knows neither `/etc/hosts` nor mDNS. The agent sets `dns_getaddrinfo yes`, so the registrar may be `fritz.box`, a `.local` name or an address. The account names port 5060 unless the registrar gives one. Without a port, baresip first asks DNS for NAPTR and SRV records (RFC 3263), and those still go to the resolver rather than `getaddrinfo`: a home resolver may take seconds to refuse each one, or sit outside the LAN the agent is kept to. A registrar on the LAN needs neither. SIP is on UDP 5060 and RTP on UDP 10000–10099, and the device's firewall opens both.

**8. The door camera runs only for a ring.** The agent checks the caller before it starts a decoder. The overlay asks for video on a separate socket, so a slow camera cannot block the buttons. The decoder runs inside the agent’s LAN restrictions and reads the RTSP address from stdin. Only the device stores that address, which can include credentials. The snapshot reports `camera_set`. Setting `camera` to an empty string removes it.

`licensed/door-camera.c` uses the FFmpeg libraries already in the kiosk image. It requests video over TCP, scales it to fit 640 × 360 and sends at most ten frames a second. If frames stop arriving, the decoder exits, the overlay clears the picture and retries while the call is visible. The agent stops the decoder on hangup or disconnect.

## The wire

The snapshot gains an `intercom` section, omitted on builds without the app, and `info` gains `has_intercom`:

```json
"intercom": {
  "on": true,
  "state": "ringing",
  "registrar": "fritz.box",
  "username": "dashboard-kitchen",
  "door_station": "11",
  "caller": "Haustür",
  "number": "11",
  "ring": true,
  "rings": 12,
  "calls": 3,
  "door_code_set": true,
  "camera_set": true,
  "licensed": true
}
```

**`state`** is one of these:
- `off`, `unlicensed` and `unconfigured` (no registrar or user name yet) come from the daemon. The agent runs only when the switch is on, the license covers it and an account is set.
- `unregistered`, `idle`, `ringing`, `in_call` and `error` are the agent's live state.
- It is also `error` when the agent's unit has failed.

**`door_station`** is the door station's number. **`caller`** is the display name of whoever calls, or else its number, and **`number`** is the user part of its SIP address. **`ring`** says the call is from the door station. All three are empty or false unless a call rings or is under way.

**`rings`** counts every ring since the device was set up and survives a reboot, and **`calls`** counts the calls from anyone else the same way. Home Assistant fires its doorbell event when the count changes rather than when `state` becomes `ringing`. A ring that comes and goes between two snapshots is not lost that way, and a stream reconnecting mid-ring does not fire the event twice. A call from anyone else fires a separate call event, which is no doorbell, off `calls`.

**Commands.** `POST /api/ha/intercom` takes any of `{"on"}`, `{"registrar"}`, `{"username"}`, `{"password"}`, `{"door_code"}`, `{"camera"}` and `{"door_station"}`. `POST /api/ha/intercom/call` takes `{"action": "answer"|"hangup"|"door"}`. `door` sends the door code as DTMF and is only valid during an answered ring. Both answer with the snapshot, like every other command, and both are TLS only.

**The agent's control socket** is `/run/da-intercom/control.sock`, 0660 `intercom:intercom-control`, for the daemon and the kiosk user's overlay. It takes one command per line:
- `answer`, `hangup` and `door` answer `ok` or `error <why>`.
- `state` answers with the state.
- `video` returns successive 640 × 360 RGB24 frames when the state advertises `video: true`, otherwise the agent closes the connection.
- `watch` answers with the state, then one more line on each change.

Each state line is a JSON object (`{"state": …, "caller": …, "number": …, "ring": …, "door": …}`), because the state now carries a caller. `door` says whether the door can be opened from this call (a door code is set and the call is a ring), so the overlay offers it only when it can.

## Considered Options

- **A SIP card in the dashboard, with Asterisk on Home Assistant.** This is the Home Assistant community's way to build an intercom: a card such as SIP Core places and takes calls from the browser over WebRTC, through an Asterisk add-on that bridges SIP to WebRTC. It is more mainline, and Chromium brings its own echo cancellation. Declined:
  - It needs an Asterisk (or similar) server next to Home Assistant, which the Fritz!Box already is.
  - The device is only an intercom while the dashboard is open and the card is on the page shown.
  - The ring lives inside someone else's page, with the problems the screen saver had ([0022](0022-the-screen-saver-is-its-own-browser-window.md)).
  - The browser's microphone would have to be granted to the Home Assistant page for good.
- **A SIP stack of our own** (Go's sipgo with pion for RTP). Declined: SIP is decades of edge cases, and baresip is what embedded door stations and indoor stations already run.
- **liblinphone.** A complete stack, but it needs cgo and a far larger closure than baresip, for features (presence, chat, conferences) an intercom does not use.
- **ctrl_dbus instead of ctrl_tcp.** It would put baresip on the system bus, which needs a bus policy of its own. The owner match on the loopback port is one firewall line.

## Consequences

- Like voice, the intercom needs the audio stack: a build with `dashboardAssistant.intercom.enable` and without `dashboardAssistant.sendspin.enable` fails evaluation. It ships on every board with the audio stack and stays off until someone switches it on in Home Assistant.
- **Echo cancellation.** The agent plays to and records from its own pair of PipeWire nodes, made by `libpipewire-module-echo-cancel` with WebRTC's canceller, so the device's other audio keeps its defaults. How well it cancels on a Pi's speaker and microphone has still to be measured. A USB speakerphone with its own canceller is the safe choice, and the website says so.
- **Registration needs the network.** baresip started before the network is up fails its first registration and retries only after the registration interval. `netroam` picks up the network when it comes, and the agent asks for a new registration when the network changes.
- **Left for later:**
  - Do Not Disturb, quick replies, a snapshot on each ring, calls between devices, and TLS/SRTP to the registrar.
- `tests/intercom.nix` runs the journey against Asterisk as registrar and door station: registration, a ring with its caller, answering, the door code arriving at the door, and hanging up. A call from another number on the same registrar is answered too, and the door code never reaches it.
