"""da-wakeword's audio features against pymicro-features, on one WAV.

Both run TensorFlow's microfrontend with microWakeWord's settings, from
separately vendored copies: pymicro-features carries its own, da-wakeword
builds TensorFlow's and kissfft's at the versions TensorFlow pins. They must
agree to within `--tolerance` (in pymicro-features' float units, where one
step of the frontend's uint16 output is 0.0390625) on every value, and
produce the same number of feature slices.

usage: parity.py <da-wakeword> <file.wav> [--tolerance 0.0390625]
"""

import argparse
import subprocess
import sys
import wave

from pymicro_features import MicroFrontend

STEP = 0.0390625  # pymicro-features' scale for one uint16 step
CHUNK = 160 * 2  # 10 ms of 16 kHz S16LE, as pymicro-features takes it


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("wakeword")
    parser.add_argument("wav")
    parser.add_argument("--tolerance", type=float, default=STEP)
    args = parser.parse_args()

    with wave.open(args.wav, "rb") as w:
        if (w.getframerate(), w.getsampwidth(), w.getnchannels()) != (16000, 2, 1):
            sys.exit(f"{args.wav}: not 16 kHz 16-bit mono")
        audio = w.readframes(w.getnframes())

    frontend = MicroFrontend()
    ref = []
    for i in range(0, len(audio) - CHUNK + 1, CHUNK):
        out = frontend.process_samples(audio[i : i + CHUNK])
        if out.features:
            ref.append(out.features)

    # Same whole 10 ms chunks pymicro-features saw.
    usable = audio[: (len(audio) // CHUNK) * CHUNK]
    run = subprocess.run(
        [args.wakeword, "--features"], input=usable, capture_output=True, check=True
    )
    ours = [[int(v) * STEP for v in line.split()] for line in run.stdout.decode().splitlines()]

    name = args.wav.rsplit("/", 1)[-1]
    if len(ours) != len(ref):
        print(f"FAIL {name}: {len(ours)} feature slices, pymicro-features made {len(ref)}")
        return 1
    worst = 0.0
    for i, (r, o) in enumerate(zip(ref, ours)):
        if len(r) != len(o):
            print(f"FAIL {name}: slice {i} has {len(o)} features, pymicro-features {len(r)}")
            return 1
        worst = max(worst, max(abs(a - b) for a, b in zip(r, o)))
    status = "ok" if worst <= args.tolerance + 1e-9 else "FAIL"
    print(f"{status} {name}: {len(ours)} slices, max |difference| {worst:.6f} (tolerance {args.tolerance})")
    return 0 if status == "ok" else 1


if __name__ == "__main__":
    sys.exit(main())
