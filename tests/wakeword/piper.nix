# Piper and one pinned voice, for generating spoken test clips (tests/wakeword.nix,
# tests/voice.nix). The voice has 904 speakers (LibriTTS-R, CC BY 4.0), so
# "several voices" is one download. With its noise turned off
# (--noise-scale 0 --noise-w-scale 0) the same text always gives the same audio.
{ pkgs }:
let
  base = "https://huggingface.co/rhasspy/piper-voices/resolve/03b8afc6a42ab34599a268d00c874e0024f4345c/en/en_US/libritts_r/medium";
  onnx = pkgs.fetchurl {
    url = "${base}/en_US-libritts_r-medium.onnx";
    hash = "sha256-ELuF4HHWFvz0Bx82nxeZ0EkUkqs8XVUuwZ+1SPrBMZU=";
  };
  config = pkgs.fetchurl {
    url = "${base}/en_US-libritts_r-medium.onnx.json";
    hash = "sha256-tHHcYNLYM16BnDk9GW1vv3koF/QAUSV7Jph4UFvJr7M=";
  };
in
{
  # Only the synthesizer: no training, no HTTP server, no Japanese.
  piper = pkgs.piper-tts.override {
    withAlignment = false;
    withHTTP = false;
    withJapanese = false;
    withTrain = false;
  };

  # Piper finds the config as <model>.json, whatever -c says, so the two files
  # sit side by side under those names.
  voice = pkgs.linkFarm "piper-voice" [
    {
      name = "voice.onnx";
      path = onnx;
    }
    {
      name = "voice.onnx.json";
      path = config;
    }
  ];
}
