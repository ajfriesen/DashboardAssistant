# Dashboard Assistant OS

The operating system image that turns a mini-PC or Raspberry Pi into a dedicated Home Assistant dashboard, which Home Assistant can in turn see and control.

## Language

**Dashboard Assistant**:
The product: this OS plus its Home Assistant integration. In code and package names it is `dashboard-assistant`; `dashboardassistant.org` is only the domain.
_Avoid_: DashboardAssistant, DashboardAssistant.org (as a product name)

### The device

**Device**:
One physical unit running Dashboard Assistant OS: a mini-PC or Raspberry Pi with a display.
_Avoid_: tablet, screen, kiosk (for the unit)

**Kiosk**:
The display layer of a device: a locked-down compositor showing a single fullscreen browser.
_Avoid_: using it for the whole device

**Dashboard**:
The Home Assistant page the kiosk shows.

**App**:
A capability built into the image and switched on per device, like Sendspin. Apps ship in a generation; a device never installs one at runtime.
_Avoid_: add-on, plugin, service

**Sendspin**:
The music player running on a device that lets audio be streamed to it.

**Bluetooth proxy**:
The app that makes a device one more of Home Assistant's Bluetooth adapters: it passes on the Bluetooth Low Energy advertisements the device hears.
_Avoid_: BLE proxy, Bluetooth bridge, Bluetooth gateway

**FIRMWARE partition**:
The small FAT partition every board has, readable from any computer, where the boot files and seed file live.
_Avoid_: ESP, seed drop zone (in prose)

**Board**:
A hardware target the OS is built for: `x86_64`, `rpi4` or `rpi5`.
_Avoid_: arch, board token, platform

### Licensing

**Licensed feature**:
A feature that needs a license key on the device, such as the voice assistant. Its code lives in `licensed/`, under `licensed/LICENSE.md` rather than PolyForm (ADR 0021).
_Avoid_: premium, pro, paid feature, enterprise

**License key**:
What the owner buys and Home Assistant sets on a device to license it: every licensed feature at once.
_Avoid_: bare "key", license file, sponsor token

**License server**:
The service a device with a license key asks, once a day, whether the key licenses it.
_Avoid_: activation server, licensing backend

**Grant**:
The license server's signed answer: that a license key licenses one device, and until when. Kept on the device, so it outlasts a few weeks without the license server.
_Avoid_: license (for the answer), token, entitlement

**Trial**:
There is none: no free trial in the store and no published trial key, which would give every newly flashed card a new trial. A grant's `trial` field is never set.
_Avoid_: demo, test key, trial token

### The intercom

**Intercom**:
The app that makes a device the indoor station of a SIP door intercom: it rings, and answers, talks to and opens the door station (ADR 0023). A licensed feature.
_Avoid_: doorbell app, softphone, SIP client, phone

**Door station**:
The unit outside at the door, with the bell button, a microphone and speaker, and usually a camera and a door relay, such as a 2N IP Verso.
_Avoid_: doorbell (for the unit), outdoor station, intercom (for the unit)

**Registrar**:
The SIP server a device's intercom registers with and every call comes through, usually the home's Fritz!Box.
_Avoid_: PBX, SIP server, proxy

**Ring**:
A door station calling a device: one press of the bell, however many devices it rings. Told apart from any other call by the door station's number, as the registrar presents it.
_Avoid_: incoming call, doorbell press, event

**Call**:
Anyone but the door station calling a device through its registrar, such as another indoor station or a phone on the same Fritz!Box. Answered and talked to like a ring, but it never gets the door code. While any call rings or is under way, a ring included, the intercom is _in a call_.
_Avoid_: internal call, intercom call, phone call

**Outgoing call**:
The device calling a number through its registrar, typed on the dialer or picked from quick dial (ADR 0026). Never a ring, whatever the number, so it never gets the door code. Not a _call_ in the sense above, which is someone calling the device.
_Avoid_: phone call, dial-out, outbound call

**Dialer**:
The intercom's keypad overlay that places an outgoing call, opened from the bar's Call button.
_Avoid_: phone app, softphone, keypad (for the overlay)

**Quick dial**:
The names and numbers set from Home Assistant that the dialer calls with one tap.
_Avoid_: contacts, phone book, favourites, speed dial

**Door code**:
The DTMF digits that make the door station open the door during a call.
_Avoid_: PIN, DTMF code, open code

### Getting a device onto Home Assistant

**Seed file**:
The `dashboard-assistant.yaml` file a user places on the device's FIRMWARE partition or a USB stick to give it its Wi-Fi. It carries nothing else: Home Assistant hands over the URL, the kiosk login and the pages when it pairs.
_Avoid_: seed data, config file

**Seeding**:
The device reading a new or changed seed file and applying it.
_Avoid_: import, provisioning (as a verb)

**Provisioned**:
The state of a device that knows its Home Assistant URL. It says nothing about whether Home Assistant knows the device.
_Avoid_: set up, configured

**Integration**:
The Home Assistant custom integration, shipped separately, through which Home Assistant pairs with and controls devices.
_Avoid_: add-on, component

**Device API token**:
The credential Home Assistant uses to talk to a device. Generated per device on first boot.
_Avoid_: bare "token", API key

**Kiosk token**:
The Home Assistant long-lived access token the kiosk logs in with. Normally supplied by the integration.
_Avoid_: bare "token", HA token

**Paired**:
The state of a device whose device API token the integration has used. Pairing happens once; removing the integration does not unpair a device, only a factory reset does.
_Avoid_: connected, enrolled, provisioned (a different state)

### Talking to Home Assistant

**Device API**:
The authenticated API a device serves on the local network for the integration. Home Assistant always opens the connection; a device never calls Home Assistant.
_Avoid_: local API, REST API

**State stream**:
The connection a device holds open to push snapshots to Home Assistant.
_Avoid_: event stream, websocket, push channel

**Snapshot**:
One complete picture of a device's state. Every state message is a whole snapshot, never a delta.
_Avoid_: state update, patch, diff

### Keeping a device alive

**Recovery**:
Bringing a misbehaving device back: rolling back to an earlier generation, or a factory reset. Runs from Home Assistant through the device API. Not a boot mode.
_Avoid_: rescue, recovery mode, admin page

**Generation**:
One bootable version of a device's installed system; recovery can return to an earlier one.

**Good boot**:
A boot after which the device is reachable on the local network, so recovery is possible. A blank screen or an unreachable Home Assistant does not make a boot bad.
_Avoid_: healthy boot, successful boot

**Automatic rollback**:
The device returning by itself to the previous generation after a generation repeatedly fails to reach a good boot.
_Avoid_: auto-recovery, failover

**Rejected release**:
A release a device automatically rolled back from. The device skips it until a newer release ships.
_Avoid_: bad release, failed update

### Builds and releases

**Candidate**:
A release whose images are published but not yet promoted. Devices never see one, and nothing links to it.
_Avoid_: rc (a hyphened tag, which a candidate need not be), build

**Promotion**:
Marking a candidate as the release users get: the newest release devices offer to install, and the one the download links point at. The images do not move; only the pointers do.
_Avoid_: publish (the images already are), release (ambiguous)

**Channel**:
A release stream a device can follow: `release`, `pre-release` or `dev` (branch builds). Never "unstable", which only names the NixOS branch every board is built from.

**Dev image**:
An image built with root SSH access and a root password, for development on real hardware. Unrelated to the dev channel; always say "dev image" or "dev channel", never bare "dev".

**Bench**:
The physical Raspberry Pi 5 rig for running tests on real hardware.
_Avoid_: lab, rig, testbed

**Bench host**:
The always-on machine the bench is plugged into. It owns the hardware and the identity of every part of it, and makes the bench available to whichever machine runs the tests. It is never itself a board under test.
_Avoid_: test server, runner, lab PC

**Bench Home Assistant**:
The Home Assistant the bench's devices pair with, running on the bench host. Pinned, and reset to a known state before each run, so a failure is the image's and never yesterday's leftovers.
_Avoid_: test HA, mock HA, fake HA

**Bench Wi-Fi**:
The dedicated SSID the bench's devices join to exercise Wi-Fi seeding.
_Avoid_: test wifi, lab wifi

**Release gate**:
The suite on the bench a candidate must pass before promotion.
_Avoid_: CI, hardware CI

### Documentation

**Website**:
The public site at dashboardassistant.org, written for users and built from `website/` with Hugo.
_Avoid_: docs, documentation (for the public pages)

**Developer docs**:
Everything in `docs/` — ADRs, agent skills and the contributor guide. Read on GitHub, never published.
_Avoid_: internal docs, dev notes
