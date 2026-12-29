# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# da-dialer: the intercom's dialer, a keypad on the Sway overlay layer that
# places an outgoing call (ADR 0026). Rust and GTK4 (ADR 0024).
{ callPackage }:
callPackage ../../packages/overlays/package.nix {
  workspace = "licensed";
  pname = "da-dialer";
  description = "The Dashboard Assistant intercom's dialer";
}
