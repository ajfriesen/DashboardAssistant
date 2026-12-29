# Voice without a license

**Goal:** the voice assistant, with its wake word and avatar, works on every device without a license key.

**Why:** voice is part of what everyone gets; a license adds the Immich screen saver and the intercom. Voice was never released and no license was sold for it, so there is nothing to migrate.

**Approaches:**

- **Move the code out of `licensed/` (chosen).** It falls under PolyForm like the rest. More files move, but "licensed" keeps one meaning.
- **Only drop the check.** `licensed/LICENSE.md` would still forbid using voice without a key. Declined.
- **An exception for voice in `licensed/LICENSE.md`.** The folder would mean two things. Declined.

**Tasks:**

- [x] `TestVoiceNeedsNoLicense` red (403), then green: no license in `daemon/voice/`; `SetLicense` only drives the intercom.
- [x] Move the agent and wake word detector to `packages/`, the module to `modules/core/voice.nix`, and `da-overlay` with the avatar to `packages/overlays/`, a workspace the intercom's overlays in `licensed/` build on.
- [x] `tests/voice.nix` runs with no license server; what it held about the license check moves to `tests/intercom.nix`.
- [x] ADR 0021 and 0024, `CONTEXT.md`, the README, and the website and terms in both languages.
- [x] Integration (its own PR): no license wording for voice, and the License sensor reads `licensed`.
