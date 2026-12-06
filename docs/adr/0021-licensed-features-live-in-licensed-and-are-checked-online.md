---
status: accepted
---

# Licensed features live in `licensed/` and are checked online

Some features need a license key: for now the voice assistant (ADR 0018) and its overlay (ADR 0019). The rest of Dashboard Assistant stays as it is, under PolyForm Noncommercial (ADR 0006).

## A folder under its own license

Everything a licensed feature is made of lives in `licensed/`, under its own license, `licensed/LICENSE.md`. You may read the code and run it unchanged on a device with a license key. You may not change it, and in particular you may not move, change, disable or get around the license check. The root `LICENSE.md` and the README say the folder is excluded from PolyForm, and every source file in it carries a two-line header saying so.

A separate license only protects the code it covers. If only the check were in `licensed/` and the voice assistant stayed under PolyForm, anyone could legally delete the one call to the check. So the whole feature goes in:

- `licensed/license/`: the license check (Go).
- `licensed/voice/`: the voice assistant's state, switch and tunnel end (Go, used by the daemon).
- `licensed/da-voice-agent/`, `licensed/da-wakeword/`, `licensed/da-voice-overlay/`: the agent, the wake word detector and the overlay.
- `licensed/voice.nix`, `licensed/license.nix`: the NixOS modules.

The daemon (`daemon/`, PolyForm) imports `licensed/` as a Go module through a `replace` in `daemon/go.mod`. The daemon's `voice.go` and `license.go` only wire the two to the device API. The Nix build copies `licensed/` into the vendor directory at build time, so the daemon's `vendorHash` only changes when go.mod does or a new licensed package is imported, not with every change to `licensed/`.

evcc does the same with an MIT repository and about 90 files marked "NOT covered by the MIT license. All rights reserved." (its `LICENSES/exclusions.md`). It puts both the check and the sponsor-only drivers under that marking. A folder does the same thing with one place to look.

## The check is online

A device with a license key asks the license server about it: when the key is set, at daemon start, and once a day (once an hour while the last check failed). The server answers with a grant: the key, the device, the features the key unlocks there, and a `valid_until`, signed with the server's Ed25519 key. The daemon checks the signature against the public key the image carries (`dashboardAssistant.license.publicKey`), and that the grant names this key and this device. It keeps the grant in `/var/lib/dashboard-assistant/license.json`, readable by the daemon alone.

- **Without a key nothing calls out.** The license server is the first thing a device asks on its own, besides updates. A device whose owner never set a key never asks it.
- **The device is a hash.** The request carries an HMAC of `/etc/machine-id`, never the machine-id itself, so the id the license server sees is not one anything else sees. The machine-id survives updates and factory resets, so the license does too. A newly flashed card is a new device and needs the key moved.
- **Offline for a while is fine.** A device that can't reach the license server keeps its grant until `valid_until` (30 days from the last good check, as the server sets it). A server that refuses the key (a 4xx) takes the grant away at once.
- **Signed, so it can't be faked.** A local stand-in for the license server can't sign a grant, and a grant copied from another device names the other device.
- **The voice switch stays.** Without a license, voice can't be switched on (403). When a license goes, the agent stops and the snapshot shows `unlicensed`, but the switch stays on, so the agent comes back with the license. The wake word and sensitivity can be set without a license.

Home Assistant sets the key with `POST /api/ha/license {"key": "…"}`, over TLS only, like the voice settings. The daemon asks the license server before it answers, so an unknown key comes back as a 400 with the server's reason. An empty key removes it. The snapshot's `license` section shows whether a key is set, its last 4 characters, the features and until when, never the whole key.

`licensed/license/license_test.go` holds the check against a stand-in server. `daemon/license_test.go` holds the device API. `tests/voice.nix` holds it on a booted device: voice is refused without a key, nothing is asked before one is set, the machine-id is not sent, and the agent starts once the key is set.

## Consequences

- The license server does not exist yet. It has to answer `POST {"key","device"}` with `{"grant": base64(JSON), "signature": base64(Ed25519 over those bytes)}`, and its key pair has to be made. The private key belongs with the other secrets (KeePassXC), the public key in `licensed/license.nix`. Until then no build has a public key, so voice can't be switched on.
- The integration needs a place to enter the key and to show `unlicensed`.
- The privacy policy has to say that a device with a license key sends the key and a hash of its machine-id to the license server once a day.
- Voice has been on `main` under PolyForm since #161 and #164. It was never released, but anyone who copied it then keeps PolyForm's rights to that copy.
- `licensed/LICENSE.md` is a draft and has to be read by a lawyer before a release ships it.

## Considered Options

- **Offline license files.** A license signed for one machine-id, checked with no network. Needs no server, but a key can never be revoked or moved without asking the owner to paste a new file. Declined in favour of the online check.
- **Per-file license headers, as evcc does.** Works, but it scatters the excluded code across the tree and makes it easy to miss a file. Declined for one folder.
- **Elastic License 2.0 for the folder.** Widely used and has the clause against getting around license keys, but allows modification otherwise. A short all-rights-reserved license fits "run it unchanged" better. Open for the lawyer to revisit.
- **Only the check in the folder.** Leaves the gated feature under PolyForm, so the call to the check could be removed legally. Declined.
