# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# da-voice-agent: the device's voice assistant (see main.go and
# docs/adr/0018). Go without cgo and without dependencies outside the
# standard library.
{ lib, buildGoModule }:
buildGoModule {
  pname = "da-voice-agent";
  version = "0.1.0";
  src = lib.fileset.toSource {
    root = ./.;
    fileset = lib.fileset.fileFilter (f: f.hasExt "go" || f.name == "go.mod") ./.;
  };
  vendorHash = null;
  env.CGO_ENABLED = 0;
  meta = {
    description = "Voice assistant for Dashboard Assistant: wake word, Wyoming satellite";
    mainProgram = "da-voice-agent";
  };
}
