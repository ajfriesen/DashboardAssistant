# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# da-intercom-agent: the device's intercom (see main.go and docs/adr/0023). Go
# without cgo and without dependencies outside the standard library.
{ lib, buildGoModule }:
buildGoModule {
  pname = "da-intercom-agent";
  version = "0.1.0";
  src = lib.fileset.toSource {
    root = ./.;
    fileset = lib.fileset.fileFilter (f: f.hasExt "go" || f.name == "go.mod") ./.;
  };
  vendorHash = null;
  env.CGO_ENABLED = 0;
  meta = {
    description = "Intercom for Dashboard Assistant: answers a SIP door station through baresip";
    mainProgram = "da-intercom-agent";
  };
}
