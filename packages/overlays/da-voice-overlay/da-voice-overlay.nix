# da-voice-overlay: the voice assistant's avatar, on the Sway overlay layer
# while a request is under way (ADR 0019). Rust and GTK4 (ADR 0024).
{ callPackage }:
callPackage ../package.nix {
  pname = "da-voice-overlay";
  description = "The Dashboard Assistant voice assistant's on-screen avatar";
}
