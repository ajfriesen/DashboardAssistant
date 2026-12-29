# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# da-voice-overlay: the voice assistant's avatar, on the Sway overlay layer
# while a request is under way (ADR 0019). Rust and GTK4 (ADR 0024).
{ callPackage }:
callPackage ../da-overlay/package.nix {
  pname = "da-voice-overlay";
  description = "The Dashboard Assistant voice assistant's on-screen avatar";
}
