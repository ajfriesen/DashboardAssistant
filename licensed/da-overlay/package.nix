# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# One overlay (docs/adr/0024) from the Rust workspace in licensed/: Rust and
# GTK4 with gtk4-layer-shell, the toolkit the image already carries. Its tests
# run in the build: the labels, and how it reads the agent's lines.
{
  lib,
  rustPlatform,
  pkg-config,
  wrapGAppsHook4,
  gtk4,
  gtk4-layer-shell,
  pname,
  description,
}:

rustPlatform.buildRustPackage {
  inherit pname;
  version = "0.1.0";

  # The workspace's members, and nothing else of licensed/: a change to the
  # Go code does not rebuild the overlays.
  src = lib.fileset.toSource {
    root = ./..;
    fileset = lib.fileset.unions [
      ../Cargo.toml
      ../Cargo.lock
      (lib.fileset.fileFilter (f: f.hasExt "rs" || f.name == "Cargo.toml") ../da-overlay)
      (lib.fileset.fileFilter (f: f.hasExt "rs" || f.name == "Cargo.toml") ../da-voice-overlay)
      (lib.fileset.fileFilter (f: f.hasExt "rs" || f.name == "Cargo.toml") ../da-intercom-overlay)
      (lib.fileset.fileFilter (f: f.hasExt "rs" || f.name == "Cargo.toml") ../da-dialer)
    ];
  };
  cargoLock.lockFile = ../Cargo.lock;

  cargoBuildFlags = [ "-p" pname ];
  cargoTestFlags = [
    "-p"
    pname
    "-p"
    "da-overlay"
  ];

  nativeBuildInputs = [
    pkg-config
    wrapGAppsHook4
  ];
  buildInputs = [
    gtk4
    gtk4-layer-shell
  ];

  # GTK draws an overlay in software. Its default renderer loads the GPU's
  # driver into the process, which keeps it once the overlay has been on
  # screen: the ring screen took 61 MB after one ring instead of 30 MB on the
  # bench Pi 5 (docs/adr/0024). What an overlay draws is cheap in software.
  preFixup = ''
    gappsWrapperArgs+=(--set-default GSK_RENDERER cairo)
  '';

  meta = {
    inherit description;
    mainProgram = pname;
    platforms = lib.platforms.linux;
  };
}
