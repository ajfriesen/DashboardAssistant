# da-wakeword (packages/da-wakeword/) against real audio. Not a VM test: it
# runs the binary on files.
#
# - Every shipped model loads, and manifests of an unknown version (and the
#   old version 1) are refused with an error that says so.
# - Feature parity: the frontend's output equals pymicro-features' on the
#   speech, music and silence WAVs from pymicro-features' own tests, to within
#   one step of the frontend's output.
# - Positives: each wake word, spoken by several voices, is detected exactly
#   once, and only by its own model. The clips are generated here with Piper
#   from one pinned multi-speaker voice, with Piper's noise turned off so the
#   same text always gives the same audio. Recorded clips committed as
#   packages/da-wakeword/testdata/<wake_word_id>-*.wav count as positives too.
# - Negatives: speech without a wake word (including near misses like "Alex"
#   and "Jarvis Cocker"), music, silence and noise give no detection at all,
#   as do recorded clips committed as testdata/negative-*.wav.
#
# Clips are padded with 1.5 s of silence first: like ESPHome, a model only
# fires after it has seen a second of audio.
{ pkgs, ... }:
let
  da-wakeword = pkgs.callPackage ../packages/da-wakeword/da-wakeword.nix { };
  models = "${da-wakeword}/${da-wakeword.modelsDir}";

  pymicro-features = pkgs.python3Packages.callPackage ../packages/da-wakeword/pymicro-features.nix {
    src = da-wakeword.pymicro-features-src;
  };
  python = pkgs.python3.withPackages (_: [ pymicro-features ]);

  # Only the synthesizer: no training, no HTTP server, no Japanese.
  piper = pkgs.piper-tts.override {
    withAlignment = false;
    withHTTP = false;
    withJapanese = false;
    withTrain = false;
  };

  # One voice with 904 speakers (LibriTTS-R, CC BY 4.0), so "several voices"
  # is one download.
  voiceBase = "https://huggingface.co/rhasspy/piper-voices/resolve/03b8afc6a42ab34599a268d00c874e0024f4345c/en/en_US/libritts_r/medium";
  voice = pkgs.fetchurl {
    url = "${voiceBase}/en_US-libritts_r-medium.onnx";
    hash = "sha256-ELuF4HHWFvz0Bx82nxeZ0EkUkqs8XVUuwZ+1SPrBMZU=";
  };
  voiceConfig = pkgs.fetchurl {
    url = "${voiceBase}/en_US-libritts_r-medium.onnx.json";
    hash = "sha256-tHHcYNLYM16BnDk9GW1vv3koF/QAUSV7Jph4UFvJr7M=";
  };

  # The v1 manifest ESPHome's repository still carries, to prove it is refused.
  v1Manifest = pkgs.writeText "alexa-v1.json" (
    builtins.toJSON {
      type = "micro";
      wake_word = "Alexa";
      model = "alexa.tflite";
      version = 1;
      micro = {
        probability_cutoff = 0.5;
        sliding_window_average_size = 10;
      };
    }
  );

  speakers = [
    "0"
    "60"
    "150"
    "240"
    "300"
  ];

  positives = pkgs.writeText "positives.txt" ''
    okay_nabu	Okay Nabu.
    hey_jarvis	Hey Jarvis.
    alexa	Alexa.
  '';

  negatives = pkgs.writeText "negatives.txt" ''
    Turn on the kitchen light and set it to fifty percent.
    What is the weather going to be like tomorrow morning?
    Please remind me to call my mother at seven.
    Okay, now I know about it.
    Hey, are you coming to dinner tonight?
    Alex said the bus is late again.
    Jarvis Cocker was in a band called Pulp.
  '';
in
pkgs.runCommand "wakeword"
  {
    nativeBuildInputs = [
      da-wakeword
      piper
      pkgs.sox
    ];
  }
  ''
    set -euo pipefail
    export HOME=$TMPDIR
    fail=0
    all="--model ${models}/okay_nabu.json --model ${models}/hey_jarvis.json --model ${models}/alexa.json"

    # 16 kHz mono S16LE with 1.5 s of silence in front and 1 s behind.
    pcm() { sox "$1" -t raw -r 16000 -c 1 -b 16 -e signed - pad 1.5 1 2>/dev/null; }

    echo "== every shipped model loads"
    for id in ${pkgs.lib.escapeShellArgs da-wakeword.wakeWords}; do
      da-wakeword --model ${models}/$id.json </dev/null || { echo "FAIL: $id does not load"; fail=1; }
    done

    echo "== unknown manifest versions are refused"
    mkdir bad
    cp ${models}/alexa.tflite bad/
    sed 's/"version": 2/"version": 3/' ${models}/alexa.json > bad/v3.json
    cp ${v1Manifest} bad/v1.json
    for v in v1 v3; do
      if da-wakeword --model bad/$v.json </dev/null 2>err.txt; then
        echo "FAIL: a version ''${v#v} manifest was accepted"; fail=1
      elif ! grep -q "manifest version ''${v#v} is not supported" err.txt; then
        echo "FAIL: refusing a version ''${v#v} manifest did not say why:"; cat err.txt; fail=1
      fi
    done

    echo "== features match pymicro-features"
    for w in speech music silence; do
      ${python}/bin/python3 -I ${./wakeword/parity.py} "$(command -v da-wakeword)" ${da-wakeword.pymicro-features-src}/tests/$w.wav || fail=1
    done

    expect() { # <label> <expected output> <pcm file>
      got=$(da-wakeword $all < "$3" 2>/dev/null | tr '\n' ' ' | sed 's/ $//')
      if [ "$got" = "$2" ]; then echo "ok $1"; else echo "FAIL $1: got '$got', want '$2'"; fail=1; fi
    }

    # Piper finds the config as <model>.json, whatever -c says.
    cp ${voice} voice.onnx
    cp ${voiceConfig} voice.onnx.json

    echo "== wake words are detected, by their own model only"
    for s in ${toString speakers}; do
      while IFS=$'\t' read -r id text; do
        echo "$text" | piper -m voice.onnx -s $s --noise-scale 0 --noise-w-scale 0 -f clip.wav 2>piper.log || { cat piper.log; exit 1; }
        pcm clip.wav > clip.pcm
        expect "$id, speaker $s" "detected $id" clip.pcm
      done < ${positives}
    done

    echo "== speech without a wake word, music, silence and noise are not"
    n=0
    for s in ${toString speakers}; do
      while IFS= read -r text; do
        n=$((n + 1))
        echo "$text" | piper -m voice.onnx -s $s --noise-scale 0 --noise-w-scale 0 -f clip.wav 2>piper.log || { cat piper.log; exit 1; }
        pcm clip.wav > clip.pcm
        expect "negative $n (speaker $s): $text" "" clip.pcm
      done < ${negatives}
    done
    for w in speech music silence; do
      pcm ${da-wakeword.pymicro-features-src}/tests/$w.wav > clip.pcm
      expect "pymicro-features $w.wav" "" clip.pcm
    done
    for noise in whitenoise pinknoise brownnoise; do
      sox -R -n -t raw -r 16000 -c 1 -b 16 -e signed clip.pcm synth 30 $noise vol 0.3 2>/dev/null
      expect "30 s of $noise" "" clip.pcm
    done

    echo "== recorded clips"
    shopt -s nullglob
    for f in ${../packages/da-wakeword/testdata}/*.wav; do
      name=$(basename "$f" .wav)
      pcm "$f" > clip.pcm
      case "$name" in
        negative-*) expect "$name" "" clip.pcm ;;
        *) expect "$name" "detected ''${name%%-*}" clip.pcm ;;
      esac
    done

    [ "$fail" = 0 ] || exit 1
    touch $out
  ''
