# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# da-intercom-overlay: the intercom's ring screen, on the Sway overlay layer
# while a call rings or is under way (ADR 0023). Rust and GTK4 (ADR 0024).
{ callPackage }:
callPackage ../../packages/overlays/package.nix {
  workspace = "licensed";
  pname = "da-intercom-overlay";
  description = "The Dashboard Assistant intercom's ring screen";
}
