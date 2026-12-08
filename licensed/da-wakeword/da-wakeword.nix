# Copyright 2026 Andrej Friesen. All rights reserved.
# Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.
#
# da-wakeword: microWakeWord wake word detection on a pipe (see main.cpp), and
# the wake word models the voice assistant ships (licensed/voice.nix).
#
# Inference runs on TensorFlow Lite Micro, the runtime ESPHome uses for the same
# models on an ESP32. Full TensorFlow Lite is in nixpkgs but marked broken
# (its Bazel 5 is gone), and TFLM is plain C++ with flatbuffers as its only
# dependency, so it builds the same way on x86_64 and aarch64.
#
# Everything is fetched at a pinned revision and handed to CMakeLists.txt as a
# directory; nothing is downloaded at build time. When bumping, re-read:
#   - tflite-micro: the flatbuffers and kissfft versions in its MODULE.bazel,
#     and its tensorflow/lite/micro/tools/make/sources.inc (the source globs in
#     CMakeLists.txt mirror it).
#   - pymicro-features: its setup.py (the frontend source list in
#     CMakeLists.txt mirrors it).
#   - the models: each manifest's "version" (main.cpp reads only 2), and
#     ESPHome's components/micro_wake_word for the frontend settings, the op
#     list and the detection logic main.cpp mirrors.
{
  lib,
  stdenv,
  fetchFromGitHub,
  cmake,
  nlohmann_json,
}:

let
  tflite-micro = fetchFromGitHub {
    owner = "tensorflow";
    repo = "tflite-micro";
    # No release tags; main as of 2026-11-24.
    rev = "8efacb0447638d7a29bae947526d27535a4bd1e2";
    hash = "sha256-fm2qFmP3i8L5GohJ3y3Aqd9AHZx8kcQCWeT67SkKOlk=";
  };

  # The version tflite-micro's MODULE.bazel pins. The generated schema header
  # static_asserts on it.
  flatbuffers = fetchFromGitHub {
    owner = "google";
    repo = "flatbuffers";
    tag = "v25.9.23";
    hash = "sha256-A9nWfgcuVW3x9MDFeviCUK/oGcWJQwadI8LqNR8BlQw=";
  };

  # The audio frontend: TensorFlow's microfrontend and kissfft as the Open Home
  # Foundation's pymicro-features carries them, which is what Home Assistant's
  # own microWakeWord stack computes features with (see CMakeLists.txt for why
  # not TensorFlow's copy).
  pymicro-features-src = fetchFromGitHub {
    owner = "rhasspy";
    repo = "pymicro-features";
    tag = "v2.0.2";
    hash = "sha256-bCvrsvifUxM7jfqBePmcYviZ5pIy1ZApq48Pu/5b7AM=";
  };

  # ESPHome's microWakeWord models. No release tags; main as of 2026-10-01.
  models = fetchFromGitHub {
    owner = "esphome";
    repo = "micro-wake-word-models";
    rev = "40ff33f57f8fc6ad71a75ef085abbf742495b225";
    hash = "sha256-oImYUK3a8LjpjxsHUIcOgiB6HuHYXXgRITdBuYshErU=";
  };

  # The wake words the image ships. Each is a manifest plus its .tflite, from
  # the models' v2 directory.
  wakeWords = [
    "okay_nabu"
    "hey_jarvis"
    "alexa"
  ];
in
stdenv.mkDerivation {
  pname = "da-wakeword";
  version = "0.1.0";

  src = lib.fileset.toSource {
    root = ./.;
    fileset = lib.fileset.unions [
      ./CMakeLists.txt
      ./main.cpp
    ];
  };

  nativeBuildInputs = [ cmake ];
  buildInputs = [ nlohmann_json ];

  cmakeFlags = [
    (lib.cmakeFeature "TFLM_DIR" "${tflite-micro}")
    (lib.cmakeFeature "FRONTEND_DIR" "${pymicro-features-src}")
    (lib.cmakeFeature "FLATBUFFERS_DIR" "${flatbuffers}")
  ];

  postInstall = ''
    mkdir -p $out/share/da-wakeword/models
    for w in ${lib.escapeShellArgs wakeWords}; do
      cp ${models}/models/v2/$w.json ${models}/models/v2/$w.tflite $out/share/da-wakeword/models/
    done
  '';

  passthru = {
    inherit wakeWords;
    modelsDir = "share/da-wakeword/models";
    # tests/wakeword.nix builds pymicro-features from the same source, so the
    # parity check compares against exactly the frontend version built here.
    inherit pymicro-features-src;
  };

  meta = {
    description = "microWakeWord wake word detection reading PCM on stdin";
    license = with lib.licenses; [
      asl20 # TFLM, the microfrontend, pymicro-features, the models
      bsd3 # kissfft
    ];
    platforms = lib.platforms.linux;
    mainProgram = "da-wakeword";
  };
}
