---
status: accepted
---

# The voice assistant speaks Wyoming through the daemon

The voice assistant is an app: a wake word heard on the device, the spoken request handled by Home Assistant's Assist pipeline, and the reply played on the device. In Home Assistant it is part of the one device the integration already creates, as an Assist satellite entity with a switch and a few selects, never as a second ESPHome or Wyoming device. Five decisions follow from that and from [0002](0002-home-assistant-talks-to-devices-over-https-not-mqtt.md).

**1. Wyoming, tunnelled through the daemon.** The voice agent speaks the Wyoming satellite protocol on a Unix socket only, `/run/da-voice/wyoming.sock`. The daemon adds one route to the device API it already serves over TLS: `GET /api/ha/voice` with `Connection: Upgrade`, `Upgrade: wyoming` and the device API token. It answers `101 Switching Protocols`, takes the connection over (`http.Hijacker`, standard library only) and copies bytes both ways between it and the agent's socket. One tunnel at a time; a second one gets `409`. The tunnel, and `POST /api/ha/voice` that switches voice on and sets it, are served over TLS only: older integrations still send the token in the clear to the cleartext listener, and whoever reads it there could otherwise switch the microphone on. Switching voice off closes an open tunnel, even if systemd refuses to stop the agent; Home Assistant then sees the state `error`, not `off`. Home Assistant still dials the device, as 0002 requires, and the app that streams brings its own protocol, as 0002 foresaw: "an Assist satellite would speak Wyoming". The microphone is out of reach without the device API token, the connection is pinned to the certificate Home Assistant already trusts, and the daemon only relays bytes. It never opens the microphone, so the reason the daemon may not reach PipeWire (it is the process on the network, see `modules/core/audio.nix`) still holds. Nothing advertises `_wyoming._tcp`, so Home Assistant's own Wyoming integration never finds the device and never creates a second one.

**2. The integration owns the satellite entity.** A new `assist_satellite` platform in the integration opens the tunnel and speaks Wyoming with the `wyoming` Python package over the upgraded stream, bridging it to Home Assistant's Assist pipeline the way Home Assistant's own Wyoming satellite does. After the upgrade it checks the peer certificate against the stored fingerprint, as every other request does.

**3. The wake word is detected on the device, natively.** `da-wakeword` (`licensed/da-wakeword/`) runs ESPHome's microWakeWord models: it reads 16 kHz mono PCM on stdin and prints `detected <wake_word_id>` on stdout. Features come from TensorFlow's microfrontend as the Open Home Foundation's pymicro-features builds it, which is what Home Assistant's own microWakeWord stack computes; a check holds the two to the same output. Inference runs on TensorFlow Lite Micro, which builds from source on both boards with flatbuffers as its only dependency; full TensorFlow Lite is in nixpkgs but marked broken. Every model setting (probability cutoff, sliding window, feature step, tensor arena) comes from the model's manifest, and a manifest of any version but 2 is refused. After a detection a model has to see one second of audio under its cutoff before it can fire again, as on ESPHome. The manifest has no field for that; the second is ESPHome's 100 feature slices at the manifest's feature step. The image ships `okay_nabu`, `hey_jarvis` and `alexa`, pinned from ESPHome's micro-wake-word-models repository.

**4. The voice agent is its own process, user and language.** `da-voice-agent` is Go without cgo and runs as the system user `voice` in the `pipewire` group, like the Sendspin player. It records from PipeWire's default source with `pw-record` (so the integration's existing "Audio input" select picks the microphone), feeds `da-wakeword`, keeps a short buffer of the audio before a detection, serves Wyoming on its socket, and plays replies with `pw-play` on the default sink, the same output as Sendspin. While a reply plays it ignores the microphone, so the reply cannot wake it again. It has no network at all (`PrivateNetwork=true`). Its Wyoming socket is 0660 `voice:voice` and only the daemon is in `voice`, so the tunnel is the only way to the microphone's audio. Its control socket (state, push-to-talk, settings) is 0660 `voice:voice-control`, for the daemon and the kiosk user's microphone button. Like Sendspin it is a system service no target wants: the daemon starts and stops it over D-Bus under a polkit rule for that one unit, and persists the on/off choice, which is off until someone switches it on. A microphone is never on because of a default.

**5. On-screen feedback is a Waybar module, for now.** It shows a microphone in four states (idle, listening, processing, responding) and is hidden while the voice assistant is off. A tap starts a request without the wake word: the agent asks Home Assistant to run the pipeline from speech-to-text, which is how a Wyoming satellite is triggered. A full-screen overlay reads the same state feed ([0019](0019-the-voice-overlay-is-a-layer-shell-surface.md)).

## The wire

The snapshot gains a `voice` section, omitted on builds without the app, and `info` gains `has_voice`:

```json
"voice": {
  "on": true,
  "state": "idle",
  "wake_word": "okay_nabu",
  "wake_words": [{"id": "okay_nabu", "phrase": "Okay Nabu", "languages": ["en"]}],
  "sensitivity": 0.0
}
```

`state` is `off` while switched off, otherwise the agent's live state: `idle`, `listening`, `processing`, `responding`, or `error` (also when the agent's unit has failed). `sensitivity` is added to the model's probability cutoff, so a negative value makes the wake word easier to trigger; the device accepts −0.5 to 0.5. `POST /api/ha/voice` takes any of `{"on"}`, `{"wake_word"}` and `{"sensitivity"}` and answers with the snapshot, like every other command. All three are stored by the daemon, so they can be changed while the assistant is off and survive a reboot.

Inside the tunnel the agent behaves as a Wyoming satellite with a local wake word: it answers `describe` with an `info` whose `satellite` section lists the active wake word and `supports_trigger: true`, waits for `run-satellite`, answers `ping` with `pong`, and on a detection sends `detection`, `run-pipeline` from `asr` to `tts`, `audio-start` and `audio-chunk`s until Home Assistant sends `transcript`, `voice-stopped` or `error`. The reply comes as `audio-start`, `audio-chunk`s and `audio-stop`; the agent plays it and answers `played`. With no client connected it keeps listening for the wake word and streams nothing.

## Considered Options

- **ESPHome's native API, through linux-voice-assistant.** The Open Home Foundation's linux-voice-assistant makes a Linux box look like an ESPHome voice satellite, and Home Assistant supports that best of all. Declined: ESPHome's API is a device of its own, found over `_esphomelib._tcp`, so Home Assistant would show the dashboard twice, once as Dashboard Assistant and once as an ESPHome device, each with half the entities. It is also another unauthenticated-by-default listener on the LAN.
- **Plain Wyoming on a LAN port**, as wyoming-satellite does. Declined: Wyoming has no authentication, so anyone on the network could connect and stream the microphone. Home Assistant's Wyoming integration would also find it and create a second device.
- **Audio frames on the state stream.** Declined by 0002: the stream carries whole snapshots one way, device to Home Assistant, and a voice request needs audio both ways at a rate no snapshot stream should carry.

## Consequences

- The voice assistant needs the audio stack, so a build with `dashboardAssistant.voice.enable` and without `dashboardAssistant.sendspin.enable` fails evaluation.
- Every board with the audio stack ships it (`dashboardAssistant.voice.enable` follows `sendspin.enable`, held by the boards-ship-voice check): about 4 MiB (the agent, and the detector with its models; the rest of their closure is glibc and gcc's runtime, which every image already has), because a device that lacks it can only gain it by reflashing. Shipped is not on: it stays off until someone switches it on in Home Assistant.
- Echo cancellation only works when the reply and any music play through the same board the microphone is on. The integration raises a repair when the audio output and input are on different cards.
- The tunnel is a long-lived connection on the device API listener, which has no write timeout for the same reason the state stream needs none.
- The image ships three wake words. Others, and openWakeWord, would be more models in the same package; the protocol already lists what the device offers.
