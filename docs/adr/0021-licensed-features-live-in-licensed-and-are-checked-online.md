---
status: accepted
---

# Licensed features live in `licensed/` and are checked online

Some features need a license key: for now the Immich screen saver (ADR 0022) and the intercom (ADR 0023). The rest of Dashboard Assistant stays as it is, under PolyForm Noncommercial (ADR 0006).

The voice assistant (ADR 0018) was the first licensed feature and is now free, under PolyForm: see [Voice is free](#voice-is-free).

## A folder under its own license

Everything a licensed feature is made of lives in `licensed/`, under its own license, `licensed/LICENSE.md`. You may read the code and run it unchanged on a device with a license key. You may not change it, and in particular you may not move, change, disable or get around the license check. The root `LICENSE.md` and the README say the folder is excluded from PolyForm, and every source file in it carries a two-line header saying so.

A separate license only protects the code it covers. If only the check were in `licensed/` and the intercom stayed under PolyForm, anyone could legally delete the one call to the check. So the whole feature goes in:

- `licensed/license/`: the license check (Go).
- `licensed/intercom/`: the intercom's state, switch and settings (Go, used by the daemon).
- `licensed/da-intercom-agent/`, `licensed/da-intercom-overlay/`, `licensed/da-dialer/`: the agent, the ring screen and the dialer.
- `licensed/immich/`: the Immich screen saver, its client and its page ([0022](0022-the-screen-saver-is-its-own-browser-window.md)).
- `licensed/intercom.nix`, `licensed/license.nix`: the NixOS modules.

Licensed code may use free code, never the other way round, except where the daemon wires a licensed feature in: the intercom's overlays build on `da-overlay` in `packages/overlays/` (ADR 0024).

The daemon (`daemon/`, PolyForm) imports `licensed/` as a Go module through a `replace` in `daemon/go.mod`. The daemon's `intercom.go`, `immich.go` and `license.go` only wire them to the device API. The Nix build copies `licensed/` into the vendor directory at build time, so the daemon's `vendorHash` only changes when go.mod does or a new licensed package is imported, not with every change to `licensed/`.

evcc does the same with an MIT repository and about 90 files marked "NOT covered by the MIT license. All rights reserved." (its `LICENSES/exclusions.md`). It puts both the check and the sponsor-only drivers under that marking. A folder does the same thing with one place to look.

## The check is online

A device with a license key asks the license server about it: when the key is set, at daemon start, and once a day (once an hour while the last check failed). The server answers with a grant: the key, the device and a `valid_until`. The grant is signed twice, with Ed25519 and with ML-DSA-65 (FIPS 204, which a quantum computer can't break). The daemon takes it only if both signatures check against the public keys the image carries (`licensed/keys/`, as `dashboardAssistant.license.publicKeys`), and the grant names this key and this device. It keeps the grant in `/var/lib/dashboard-assistant/license.json`, readable by the daemon alone.

- **Licensed or not.** A grant unlocks every licensed feature; it names none. One license sells one thing, so a list of features in the grant would only be a way to get a device's license wrong.
- **Without a key nothing calls out.** The license server is the first thing a device asks on its own, besides updates. A device whose owner never set a key never asks it.
- **The device is a hash.** The request carries an HMAC of `/etc/machine-id`, never the machine-id itself, so the id the license server sees is not one anything else sees. The machine-id survives updates and factory resets, so the license does too. A newly flashed card is a new device and needs the key moved.
- **Offline for a while is fine.** A device that can't reach the license server keeps its grant until `valid_until` (30 days from the last good check, as the server sets it). A server that refuses the key (a 4xx) takes the grant away at once.
- **Signed, so it can't be faked.** A local stand-in for the license server can't sign a grant, and a grant copied from another device names the other device.
- **Signed twice.** ML-DSA-65 guards against a quantum computer, Ed25519 against a flaw in ML-DSA, which is young. For signatures, a quantum computer only matters from the day it exists, and the keys can be replaced by an update, so this is cheap insurance rather than urgent. ML-DSA comes from Cloudflare's CIRCL (Go's standard library has none yet). It accepts signatures made by OpenSSL 3.5 or later, which the license server can use; the VM test signs with OpenSSL.
- **No trial.** There is no published trial key: one, even counted per device, gives a newly flashed card a new trial. The grant's `trial` field stays readable, but the license server never sets it.
- **A purchase that ends takes the license with it.** Creem leaves a key active when its subscription is canceled or its payment refunded, so the license server revokes it itself, from Creem's webhook, and refuses it with a 403 at the next check.
- **The intercom's switch stays.** Without a license, the intercom can't be switched on (403). When a license goes, the agent stops and the snapshot shows `unlicensed`, but the switch stays on, so the agent comes back with the license.

The license server answers `POST {"key", "device"}` with `{"grant": base64(JSON), "signature_ed25519": base64, "signature_mldsa65": base64}`, both signatures over exactly the grant's bytes, ML-DSA with an empty context. A refused key is a 4xx with the reason as plain text.

Home Assistant sets the key with `POST /api/ha/license {"key": "…"}`, over TLS only, like the intercom's settings. The daemon asks the license server before it answers, so an unknown key comes back as a 400 with the server's reason. An empty key removes it. The snapshot's `license` section shows whether a key is set, its last 4 characters, whether the device is licensed and until when, never the whole key.

`licensed/license/license_test.go` holds the check against a stand-in server. `daemon/license_test.go` holds the device API. `tests/intercom.nix` holds it on a booted device: the intercom is refused without a key, nothing is asked before one is set, the machine-id is not sent, and the agent starts once the key is set.

## Voice is free

Voice needed a license from #170 until it was made free, before either was released. It is part of what every device does, and a license adds to that. Its code went back out of `licensed/`, to `daemon/voice/`, `modules/core/voice.nix`, `packages/da-voice-agent/`, `packages/da-wakeword/` and `packages/overlays/`, because `licensed/LICENSE.md` forbids using what is in the folder without a key. Leaving it there with an exception would have made the folder mean two things. `TestVoiceNeedsNoLicense` and `tests/voice.nix` hold that it runs with no key.

## Consequences

- The license server is its own repo (`license-server`, next to this one): a Go service on a NixOS server, in front of Creem, which sells the keys and keeps track of which devices each is activated on (two per key, one household). It runs at `license.dashboardassistant.org`. The key pairs exist: the private keys are in KeePassXC, the public keys in `licensed/keys/`. Losing the private keys means no grants until every device has an update with new public keys.
- The integration has a place to enter the key (Configure → License) and a License sensor.
- The privacy policy has to say that a device with a license key sends the key and a hash of its machine-id to the license server once a day.

## Considered Options

- **Ed25519 alone, or ML-DSA alone.** Ed25519 alone is not safe against a quantum computer; ML-DSA alone rests on a scheme with little time in the field yet. Signing with both costs a 3.3 KB signature once a day. Declined.
- **Offline license files.** A license signed for one machine-id, checked with no network. Needs no server, but a key can never be revoked or moved without asking the owner to paste a new file. Declined in favour of the online check.
- **Per-file license headers, as evcc does.** Works, but it scatters the excluded code across the tree and makes it easy to miss a file. Declined for one folder.
- **Elastic License 2.0 for the folder.** Widely used and has the clause against getting around license keys, but allows modification otherwise. A short all-rights-reserved license fits "run it unchanged" better. Open for the lawyer to revisit.
- **Only the check in the folder.** Leaves the gated feature under PolyForm, so the call to the check could be removed legally. Declined.
