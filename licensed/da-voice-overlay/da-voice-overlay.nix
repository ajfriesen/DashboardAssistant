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

  # Every language the overlay speaks has every label, and German is one of
  # them. Read from the source rather than imported, which would need a
  # display for GTK.
  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck
    ${pythonEnv.interpreter} - overlay.py <<'PY'
    import ast, sys
    tree = ast.parse(open(sys.argv[1]).read())
    labels = next(
        ast.literal_eval(n.value) for n in tree.body
        if isinstance(n, ast.Assign) and getattr(n.targets[0], "id", "") == "LABELS"
    )
    assert "de" in labels, "no German labels"
    keys = {lang: sorted(words) for lang, words in labels.items()}
    assert len({tuple(k) for k in keys.values()}) == 1, keys
    PY
    runHook postInstallCheck
  '';

  meta = {
    description = "The Dashboard Assistant voice assistant's on-screen avatar";
    mainProgram = "da-voice-overlay";
    platforms = lib.platforms.linux;
  };
}
