---
title: Use cases
weight: 2
---

Once provisioned, the device boots straight into your Home Assistant dashboard
and stays there. Day-to-day you control it in two places: **on the screen
itself** and **from Home Assistant** through the native integration.

## On the device

A small bar gives you touch controls without leaving the kiosk:

- **Next / Previous page** — cycle through your configured dashboard URLs.
- **⌨ Keyboard** — toggle the on-screen keyboard for text fields on touch-only
  devices *(experimental)*.
- **Touch to wake** — tapping the screen wakes the display when it has slept.

Turn off the **Button bar** switch in Home Assistant to hide the bar and give
the dashboard the whole screen. Its buttons go with it, so the on-screen
keyboard can't be opened while the bar is hidden.

## From Home Assistant

Install the **Dashboard Assistant** integration
([from the Marketplace](../getting-started.md#integration)) and Home Assistant discovers the device over mDNS
as a single device and pairs itself. A device that has not been added yet hands
over its API token automatically, so there is nothing to type. From there you
can:

- Turn the **display** on/off and set **brightness**.
- Adjust **zoom** and flip **dark mode**.
- Show or hide the **button bar**.
- **Rotate** the display to 0, 90, 180 or 270°.
- Show the **screen saver** now, pick its style, or set how long the panel
  waits without a touch before it starts (10 minutes by default; 0 turns it
  off). A tap dismisses it. Give it its own **brightness** to dim the panel
  while it shows — see [Dimming the screen saver](#dimming-the-screen-saver),
  or show your photos — see [Photos from Immich](#immich).
- Take a **screenshot** of the current view on demand.
- Switch the active **page**, and choose the dashboard and pages (any website)
  under **Configure** on the integration card.
- Turn the **Sendspin player** on or off — see [Multi-room audio](#audio).
- Turn the **Bluetooth proxy** on or off — see [Bluetooth proxy](#bluetooth).
- **Reboot** or **shut down** the device.
- Install an **OS update** when one is available.

It also reports sensors — CPU, memory, storage, temperature, uptime, battery
(when present) and idle time — so you can build automations (for example, dim
the panel at night or wake it on motion).

See the [Home Assistant integration](features.md#home-assistant-integration)
reference for the complete entity list.

### Dimming the screen saver

**Screen saver brightness** sets how bright the panel is while the screen saver
shows. The device turns the panel down when the screen saver starts and back to
the **display** brightness when it ends, by a tap or from Home Assistant. At 0,
the default, the screen saver leaves the brightness as it is.

The display brightness stays the level the panel comes back to: moving it while
the screen saver shows changes that level without lighting the screen saver up.

To use different levels by time of day, set both from an automation. This one
keeps the screen saver at 10 % and runs the panel at 100 % by day and 50 % at
night:

```yaml
automation:
  - alias: "Kitchen panel: day and night brightness"
    triggers:
      - trigger: time
        at: "07:00:00"
        id: day
      - trigger: time
        at: "20:00:00"
        id: night
    actions:
      - action: number.set_value
        target:
          entity_id: number.kitchen_panel_screen_saver_brightness
        data:
          value: 10
      - action: light.turn_on
        target:
          entity_id: light.kitchen_panel_display
        data:
          brightness_pct: "{{ 100 if trigger.id == 'day' else 50 }}"
```

### Photos from Immich {#immich}

With a license, the screen saver can show photos from your
[Immich](https://immich.app/) server: a new one every 30 seconds, from one
album or your whole library. Swipe left or right for the next or the previous
photo; tap, or swipe up from the bottom edge, to go back to the dashboard.

1. In Immich, open **Account Settings → API Keys → New API Key**. Tick these
   three permissions, all of them read-only, and nothing else (not **Select
   all**):

   | Permission | What the device uses it for |
   |---|---|
   | `album.read` | the list of albums to pick from |
   | `asset.read` | picking the next photo at random |
   | `asset.view` | loading that photo |

   The key sees what its owner sees: their library, their albums and the
   albums shared with them. Create it as the user whose photos should show.
2. In Home Assistant, open **Configure** on the device's card and pick
   **Immich screen saver**. Enter the address the device reaches Immich at,
   for example `http://192.168.1.20:2283`, and the key.
3. Pick an album, or **All photos**. A shared album is an easy way to choose
   what goes on the wall.
4. Set **Screen saver style** to **Immich photos**.

The device fetches the photos itself, in the size Immich makes for screens, so
Immich must be reachable from the device. The key stays on the device: Home
Assistant never shows it again, and a factory reset removes it.

To show another album, open **Immich screen saver** again. It opens on the
album list and doesn't ask for the key. To change the address or the key, tick
**Change the Immich address or API key** there.

## Updates

OS updates are atomic and surface in Home Assistant as an `update` entity: it
compares the installed version against the latest release and offers a one-tap
install. Every version is kept as a NixOS generation, so if an update misbehaves
you can roll back (see [Recovery](#recovery)).

The device restarts to finish an update. **Updating from 1.3.0 or earlier**,
it doesn't do that on its own yet: press **Reboot** once the update is
installed. Until then, the **Button bar** switch fails with a message asking
you to restart the device.

The device looks for new releases every hour. To look right away, use
**Settings → Updates → ⋮ → Check for updates** in Home Assistant (needs
integration 1.2.1 or later).

## Multi-room audio {#audio}

The dashboard is also a speaker. It ships with a [Sendspin][sendspin] player, so
any device with sound output can join a synchronized multi-room group alongside
your other speakers — the same music, in step to well under a millisecond.

[sendspin]: https://www.sendspin-audio.com/

### What you need

Sendspin splits into a **server** that sources the music and **players** that
receive it. The dashboard is a player only. The server is [Music
Assistant][ma] — install it in Home Assistant if you don't run it already.
Nothing else on the dashboard side needs configuring: the player announces
itself over mDNS on your local network, and Music Assistant finds it and
connects to it.

[ma]: https://www.music-assistant.io/

Audio never leaves your network, and there is no cloud account anywhere in the
path.

The connection is encrypted. Sendspin can make a server **pair** with a player
before it plays, using a code the player shows. The dashboard doesn't ask for
that yet: any Music Assistant on your network can play to it, with nothing to
type.

### Using it

Once the device is on the network, it appears in Music Assistant as a player
named after the device — **Dashboard Assistant (ab12cd)**, matching the name the
Home Assistant integration uses. Send music to it like any other speaker, or add
it to a group and it stays in sync with the rest.

Volume is controlled from Music Assistant, not on the device.

### Controlling music from the dashboard

When Music Assistant is installed as the Home Assistant **add-on**, the
integration adds a **Music Assistant** page to the device automatically. Pick it
from the `Page` select entity, or swipe to it on the tablet, and the full Music
Assistant interface comes up on screen — browse the library, and send what you
pick to the device's own player or to any other speaker in the house.

Nobody has to log in. Music Assistant 2.7 made a login mandatory and keeps its
own accounts, separate from Home Assistant's, but the add-on is reached through
Home Assistant's Ingress: it is told who is signed in and creates a matching
Music Assistant account with no password. The tablet is already signed into Home
Assistant, so it is already signed into Music Assistant.

Two things are worth knowing:

- That account is a regular, non-admin one. If the dashboard shows no speakers or
  no music, an admin may have to grant it access under **Settings → User
  Management** in Music Assistant.
- If the browser is ever signed out of Home Assistant it comes back on the Home
  Assistant dashboard, not this page — same as a fresh boot. Swipe back.

A **standalone** Music Assistant server — one that is not a Home Assistant add-on
— gets no page, because without Ingress there is nothing to sign the tablet in
with. Add its URL as a page by hand (under **Configure**, see
[Choose the pages](../getting-started.md#pages))
and log in once on the device.

### Turning it off

The integration exposes a **Sendspin player** switch. Turning it off stops the
player and the device disappears from Music Assistant; turning it back on brings
it straight back. The choice survives a reboot.

The switch also carries a `status` attribute reporting what the underlying
service is actually doing (`active`, `inactive`, `failed`) — useful when a
device is switched on but has no working sound output.

### Picking a different output

Devices with more than one output, such as HDMI plus a USB DAC or a speaker
HAT, may play to the wrong one. Pick the right one with the **Audio output**
select on the device in Home Assistant. It lists every output the device has,
and a USB speaker shows up there once it is plugged in.

The choice moves all of the device's sound: Sendspin music and sound from the
dashboard itself, like TTS or a media card. It survives a reboot.

### Picking a microphone

The **Audio input** select next to it picks the microphone, such as a USB
microphone, a speakerphone or a sound card's input. It stays unavailable until
the device has one, and fills in once one is plugged in. Nothing on the device
records from it yet; it is there for a voice assistant to use. Like the output,
the choice survives a reboot.

### Build options

`dashboardAssistant.sendspin.name` overrides the player's name, `server` makes
the player connect to one server instead of waiting to be found (useful where
multicast is blocked), `bufferMs` trades latency for smoother playback, and
`output` pins the player to one device instead of the Audio output select
(`sendspin-cli -l` lists them). `dashboardAssistant.sendspin.enable = false`
leaves the audio stack out of the image entirely.

## Remote desktop {#remote-access}

Some things are hard to do on a wall-mounted touchscreen, like signing in to
Google Calendar so a calendar page can show your events. For those, the
dashboard can share its screen as a remote desktop, over VNC. You see it on your computer and use
your own keyboard and mouse, and whatever you do happens on the device.

Remote desktop is **off** until you switch it on in Home Assistant. It switches itself off
again after a timeout, and it is always off after the device restarts.

### Switching it on

The device has two entities in Home Assistant:

- **Remote desktop**: a switch that starts and stops it.
- **Remote desktop timeout**: how many minutes it stays on before it closes by
  itself, 15 by default. Set it to 0 to keep it on until you switch it off.

Turn on the **Remote desktop** switch and open its details. The attributes show
everything you need to connect:

| Attribute   | What it is                                     |
|-------------|------------------------------------------------|
| `address`   | Where to connect, e.g. `192.168.1.50:5900`     |
| `username`  | Always `dashboard`                             |
| `password`  | A new random password, made for this session   |
| `closes_at` | When remote desktop switches itself off        |

Every time remote desktop is switched on, the device makes a new password. Once the
session ends, the old password stops working. Home Assistant keeps the password
out of its history and out of diagnostics downloads.

While remote desktop is on, the device shows a red **● Remote access** marker on its
bottom bar, so anyone in front of it knows the screen may be watched. If you
have hidden the bar with the **Button bar** switch, the marker is hidden too.
Switching remote desktop on also turns the screen on and closes the screen saver.
Otherwise you would be looking at a dark panel.

### Which VNC app to use

The connection is always encrypted, and the device refuses VNC apps that can't
encrypt it. These apps work:

- [TigerVNC](https://tigervnc.org/) 1.13 or newer (Windows, macOS, Linux)
- [RealVNC Viewer](https://www.realvnc.com/en/connect/download/viewer/) (all platforms, including phones)
- [Remmina](https://remmina.org/) (Linux)

The **Screen Sharing** app built into macOS does not work, because it can't
encrypt the connection the way the device requires. Use TigerVNC or RealVNC
Viewer on a Mac.

The first time you connect, your VNC app may ask you to confirm the device's
key or certificate. Accept it. The key stays the same from one session to the
next, so the app only asks again after a factory reset.

### Good to know

- Your mouse and keyboard work, but the device doesn't count them as touches.
  If a Home Assistant automation turns the screen off some time after the last
  touch, it may do so while you're connected. Pause it, or raise its delay,
  while you work.
- Remote desktop only answers on your local network, like the rest of the device.
- If you don't want remote access at all, leave the switch off. Nothing listens
  for VNC connections while it is off.

## Doorbell without SIP {#doorbell}

If Home Assistant can detect a ring and has a camera entity, it can show
the visitor on your device. You can use a separate doorbell button and camera.

1. Create a Home Assistant automation with your doorbell press as the trigger.
2. Add **Dashboard Assistant → Show doorbell camera**
   (`dashboard_assistant.show_doorbell`).
3. Select the device and the camera entity. Save the automation and run its
   actions to test the preview.

The device wakes up and shows refreshed camera images for up to 30 seconds.
Tap anywhere to dismiss. The camera must provide JPEG, PNG or WebP images
up to 2 MiB each. Home Assistant requests up to two images per second.
If updates stop, the device hides the last image after five seconds.

This preview has no microphone or door controls. For live RTSP video with
two-way audio and door release, use the [intercom](#intercom). An incoming
SIP call takes priority over an automation preview.

## Intercom {#intercom}

With a license, the device is the indoor station of your door intercom. When
someone rings at the door, the screen wakes up and shows who is ringing, with
big buttons to answer, talk, open the door and hang up. Every device you set up
rings at once, and the first one answered takes the call.

It works with any door station that speaks SIP through a registrar on your
network. A Fritz!Box is one: it is the telephone system most German homes
already have. The device registers with it like any other IP telephone, so
nothing else needs to run, not even Home Assistant.

### What you need {#intercom-what-you-need}

- A device with a speaker and a microphone. Built-in audio works, but the other
  person hears themselves less with a USB speakerphone, which has its own echo
  cancellation.
- A SIP door station, such as a 2N IP Verso, a DoorBird or an Akuvox, and a
  registrar both talk to, such as a Fritz!Box.
- A license key that includes the intercom.

### Setting it up {#intercom-setting-it-up}

1. In the Fritz!Box, add the device as an IP telephone: **Telephony → Telephony
   Devices → Configure New Device → Telephone → LAN/WLAN (IP telephone)**.
   Pick a user name and a password for it, for example `dashboard-kitchen`.
   Do this once for each device.
2. Set up the door station in the Fritz!Box too, and let its bell button ring
   the devices that should ring. Note its internal number.
3. In Home Assistant, open **Configure** on the device's card and pick
   **Intercom**. Enter the registrar (`fritz.box`, or its address), the user
   name and password from step 1, the door station's number from step 2, and
   the door code.
4. Switch on **Intercom**.

The **door code** is what the device sends to the door station to open the
door, as touch tones during the call. You set it in the door station: on a
2N IP Verso, for example, it is the code of the switch that drives the door
opener.

The **door station's number** tells its calls apart from everyone else's. Only
a call from that number rings as the door, and only such a call gets the door
code. If you're not sure which number the registrar shows for it, ring at the
door and look at the device's **Call** event in Home Assistant: it shows the
number the call came from.

### Door camera {#door-camera}

Under **Configure → Intercom**, enter the **Door camera** RTSP URL, for
example `rtsp://camera:8554/front`. Use a local stream that supports RTSP over
TCP. An H.264 substream at 640 × 360 is a good starting point. The device
decodes video in software and shows up to ten frames per second.

The preview appears when the configured door station calls and stays while
you talk. Other callers never show the camera. Audio still comes from SIP, so
you can answer and open the door even when the camera is offline. The device
retries the stream during the call and disconnects when the call ends.

Leave the address blank to keep it. Select **Remove door camera** to return
to audio only. Use a trusted local network because `rtsp://` is unencrypted.

### Using it {#intercom-using-it}

When it rings, tap **Answer** to talk, or **Decline**. During the call, tap
**Open door** to send the door code, and **Hang up** when you're done. Home
Assistant can do all of this too, and fires a doorbell event on every ring,
for automations such as a notification on your phone or a light in the
hallway.

Anyone else can call the device through the registrar too, for example from
another phone on the Fritz!Box. It rings the same way, but the screen says
**Incoming call** and there is no **Open door**. In Home Assistant, such a call
fires the device's **Call** event instead of the doorbell event.

### Calling out {#intercom-calling-out}

The device can place a call too, to the door station or to any other number the
registrar knows, such as another phone on the Fritz!Box. While the intercom is
idle, the bar shows a **📞** button. Tap it and the dialer opens over the whole
screen: a keypad, **📞** to call, **✕** to close and **⌫** to delete the last
digit. A call to a number you type is an outgoing call.

Quick dial is the list of numbers you call often. It shows beside the keypad,
or under it on a screen taller than wide. A tap on an entry calls at once.

The dialer closes by itself after 60 seconds without a tap, and when any call
starts. An outgoing call then shows on the ring screen as the number you
called, **Calling…** and **Hang up**. Once the other end answers, it is a call
like any other. An outgoing call ends by itself after 60 minutes.

To set up quick dial, open **Configure → Intercom** and fill in **Quick dial**,
one `Name = number` per line, for example `Kitchen = 612`. It takes up to 20
entries. A name is up to 40 characters. A number is digits, `*` and `#`, with
an optional `+` in front. If one entry is wrong, Home Assistant refuses the
whole list and says which. Leave the field empty to clear the list.

> [!NOTE] Give the registrar as an address if your network has no DNS for it
> If you enter the registrar by name, such as `fritz.box`, the device must be
> able to look that name up. If it can't, an outgoing call waits tens of seconds
> before it fails. Enter the registrar's IP address instead.

There's no keypad during a call yet, so you can't send touch tones from the
device. Home Assistant sees an outgoing call as **in call**, without the
number. It doesn't count it, fires no event for it, and can't place one.

### Good to know {#intercom-good-to-know}

- The microphone is only on during a call, never while it rings or is idle.
- Only the registrar can ring the device. A call from anywhere else on the
  network is refused, and nothing outside your network is reachable for it.
- Only the door station gets the door code. Nobody else who calls the device
  can open the door through it, not even when someone taps **Open door** in
  Home Assistant during their call.
- The password and the door code stay on the device. Home Assistant never shows
  them again, and a factory reset removes them.

## Bluetooth proxy {#bluetooth}

A device is on all day, in a room of its own. Turn on its **Bluetooth proxy**
and it becomes one more of Home Assistant's Bluetooth adapters: thermometers,
plant sensors and beacons near the device show up in Home Assistant, as they
do near an ESPHome or Shelly Bluetooth proxy.

1. Turn on the **Bluetooth proxy** switch on the device's page in Home
   Assistant.
2. The device appears under **Settings → Devices & services → Bluetooth**.
   Sensors it hears are discovered by their integrations as usual.

It is off until you turn it on, and so is the device's Bluetooth radio. The
switch's `adapter` attribute shows which adapter it listens with, and is empty
when the device has none.

### What it can do

- It passes on what Bluetooth devices broadcast: enough for most sensors.
- It can't connect to a device yet, so locks, lights and sensors that need a
  connection don't work through it.

### Which adapter

- **Raspberry Pi 4 and 5:** the built-in Bluetooth works. It shares its radio
  with Wi-Fi, so a Pi on Wi-Fi may hear less while the network is busy.
  Ethernet, or a USB adapter, frees the radio.
- **Mini-PCs:** the built-in Bluetooth of most Intel cards works. For the best
  range, plug in a USB adapter on Home Assistant's list of
  [recommended adapters](https://www.home-assistant.io/integrations/bluetooth/#known-working-high-performance-adapters).
  Some Realtek and MediaTek adapters report each sensor only about every ten
  seconds for now.

## Recovery {#recovery}

The device's screen is deliberately dull. It shows your dashboard, a navigation
bar and a read-only info view, and nothing on it can change how the device is
configured. A shared screen gets touched by guests, housemates and children, and
none of them should be able to roll it back or reset it.

So recovery runs from Home Assistant, on the device's page under
**Settings → Devices & services → Dashboard Assistant**. Every request carries
the token the device handed Home Assistant when it paired, and nothing else on
your network can roll the device back or reset it.

[![Open your Home Assistant instance and show the Dashboard Assistant integration.](https://my.home-assistant.io/badges/integration.svg)](https://my.home-assistant.io/redirect/integration/?domain=dashboard_assistant)

### Roll back an update

Every update is kept as a NixOS generation, so the previous version is still
on the device. If an update broke something, press **Roll back**. The device
switches to the generation before the current one and reboots, and keeps
booting that one until it updates again.

On a device that has only one generation, such as a freshly flashed one, the
press is refused: there is nothing to go back to.

> [!NOTE] Automatic rollback isn't on yet
> An update that stops the device from reaching the network cannot be rolled
> back from Home Assistant, because Home Assistant cannot reach it either.
> Booting the previous generation automatically after a failed boot will cover
> that case; until it is switched on, reflash the device, or plug in a keyboard
> and pick an earlier generation from the boot menu.

### Factory reset

**Factory reset** clears the device's pairing, its display preferences, its
page list **and its saved Wi-Fi networks**, then reboots. Home Assistant removes
the device's entry at the same time, because the device comes back with a new
token that the old entry could never use.

A reset is how you move a device to another Home Assistant, or to another house:

- **On Ethernet** it comes back on its own, and Home Assistant discovers it
  again.
- **On Wi-Fi** it reads the [seed file](../getting-started.md#seed-file) again if one is still
  on its boot medium, and joins that network. If you deleted it, or the device
  is moving to another network, write a new one first.

Once it is back on the network, add it again from the discovered card, the way
[Home Assistant integration](../getting-started.md#integration) describes.

### If the entry is already gone

A device pairs once. If its entry was deleted without a factory reset first, or
the Home Assistant it belonged to was reinstalled without a backup, the device
still holds its old pairing and refuses to pair again. Nothing on the network
can undo that, by design: otherwise anyone on your network could adopt your
device. [Reflash it](../getting-started.md#flash) and seed it again.

### If the network is gone

Home Assistant needs to reach the device, so it cannot help one that will not
join the network.

- Drop a [seed file](../getting-started.md#seed-file) on a USB stick and plug it in. The device
  applies it, which is the way back onto Wi-Fi.
- Plug in Ethernet, which needs no configuration at all.
- Pull the card or disk and read the journal directly, or reflash it.
