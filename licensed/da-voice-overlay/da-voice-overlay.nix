# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# da-voice-overlay: the voice assistant's avatar, on the Sway overlay layer
# while a request is under way (ADR 0019). Python and GTK3 with
# gtk-layer-shell, the stack the image already ships for vboard and Waybar.
{
  lib,
  stdenv,
  wrapGAppsHook3,
  gobject-introspection,
  gtk3,
  gtk-layer-shell,
  pango,
  python3,
}:

let
  pythonEnv = python3.withPackages (ps: [
    ps.pygobject3
    ps.pycairo
  ]);
in
stdenv.mkDerivation {
  pname = "da-voice-overlay";
  version = "0.1.0";

  src = ./.;

  nativeBuildInputs = [
    wrapGAppsHook3
    gobject-introspection
  ];

  buildInputs = [
    gtk3
    gtk-layer-shell
    pango
    pythonEnv
  ];

  dontConfigure = true;
  dontBuild = true;

  installPhase = ''
    runHook preInstall
    install -Dm755 overlay.py $out/bin/da-voice-overlay
    substituteInPlace $out/bin/da-voice-overlay \
      --replace-fail '#!/usr/bin/env python3' '#!${pythonEnv.interpreter}'
    runHook postInstall
  '';

  meta = {
    description = "The Dashboard Assistant voice assistant's on-screen avatar";
    mainProgram = "da-voice-overlay";
    platforms = lib.platforms.linux;
  };
}
