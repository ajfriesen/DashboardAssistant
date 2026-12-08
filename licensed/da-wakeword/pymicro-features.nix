# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# pymicro-features: the Open Home Foundation's Python binding of TensorFlow's
# microfrontend, which Home Assistant's own wake word stack (pymicro-wakeword,
# wyoming-microwakeword) computes its features with. Not in nixpkgs; packaged
# here only for tests/wakeword.nix, which checks that da-wakeword's features
# match it. Nothing on the device uses it.
{
  lib,
  buildPythonPackage,
  setuptools,
  wheel,
  # The pinned source da-wakeword builds its frontend from
  # (da-wakeword.passthru.pymicro-features-src).
  src,
}:

buildPythonPackage rec {
  pname = "pymicro-features";
  version = "2.0.2";
  pyproject = true;

  inherit src;

  build-system = [
    setuptools
    wheel
  ];

  pythonImportsCheck = [ "pymicro_features" ];

  # Its test WAVs (speech, music, silence) are reused by tests/wakeword.nix.
  passthru.testAudio = "${src}/tests";

  meta = {
    description = "Speech features using TensorFlow Lite Micro's audio frontend";
    homepage = "https://github.com/rhasspy/pymicro-features";
    license = lib.licenses.asl20;
  };
}
