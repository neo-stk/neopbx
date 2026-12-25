"""Measures what integration_test/desktop_sound_test.dart played (tool/ci_desktop_sound_macos.sh).

  python3 -I tool/ci_sound_heard.py <timeline.jsonl> <name>=<recording.wav>:<stop epoch ms> ...

Each recording is one virtual output heard from its input side (16-bit mono), stopped at the
given time. Cases played while nothing recorded ("quiet") are the script's to check. For every other case of the timeline it prints the sound level on each output and whether
that is what the case expects: sound, in every tenth of a second of it (a ring has no pause
between its rounds, #2702), or silence. A case with "once" is a sound of that many milliseconds that
ends by itself: the player starts it when it is ready, so it is looked for around the case and has to
be there in full, without a pause of a tenth of a second (#3038). Exit 1 on any case that does not hold.
"""

import json
import math
import struct
import sys
import wave

# RMS of full scale. The test's tone is about 0.35 at full volume, and the script turns both outputs
# up; a virtual output that hears nothing gives exact zeros
SOUND = 0.003
SILENCE = 0.0003


def read(path):
    with wave.open(path, "rb") as w:
        assert w.getsampwidth() == 2 and w.getnchannels() == 1, f"{path}: not 16-bit mono"
        rate = w.getframerate()
        data = w.readframes(w.getnframes())
    return rate, struct.unpack(f"<{len(data) // 2}h", data)


def rms(samples):
    if not samples:
        return 0.0
    return math.sqrt(sum(s * s for s in samples) / len(samples)) / 32768


def once(samples, rate, length):
    """Whether a sound of length milliseconds is in samples, in full and without a pause, and in words."""
    step = rate // 100
    heard = [i for i in range(0, len(samples) - step + 1, step) if rms(samples[i:i + step]) > SOUND]
    if not heard:
        return False, "nothing heard"
    lasts = (heard[-1] - heard[0] + step) * 1000 // rate
    pause = max((b - a - step for a, b in zip(heard, heard[1:])), default=0) * 1000 // rate
    said = f"heard after {heard[0] * 1000 // rate} ms for {lasts} ms, longest pause {pause} ms"
    # Its edges fade in and out
    return lasts >= length - 50 and pause < 100, said


def main():
    cases = [json.loads(l) for l in open(sys.argv[1]) if l.strip()]
    outputs = {}
    for arg in sys.argv[2:]:
        name, rest = arg.split("=", 1)
        path, stop = rest.rsplit(":", 1)
        rate, samples = read(path)
        start = int(stop) - len(samples) * 1000 // rate
        outputs[name] = (rate, samples, start)
    failed = 0
    for case in cases:
        if case.get("quiet"):
            continue
        length = case["to"] - case["from"]
        # Away from the edges: the recorders' start is known to a few hundred milliseconds
        inset = min(500, length * 15 // 100)
        for name, (rate, samples, start) in outputs.items():
            want = case[name]
            a = (case["from"] + inset - start) * rate // 1000
            b = (case["to"] - inset - start) * rate // 1000
            if a < 0 or b > len(samples) or b <= a:
                print(f"FAIL {case['case']}: {name} not in its recording ({a}..{b} of {len(samples)})")
                failed += 1
                continue
            level = rms(samples[a:b])
            if want and case.get("once"):
                # The recorders' start is known to a few hundred milliseconds
                around = samples[max(0, a - (inset + 300) * rate // 1000):b + (inset + 300) * rate // 1000]
                ok, found = once(around, rate, case["once"])
                said = f"{found}, a sound of {case['once']} ms"
            elif want:
                tenth = rate // 10
                parts = [rms(samples[i:i + tenth]) for i in range(a, b - tenth + 1, tenth)] or [level]
                ok = min(parts) > SOUND
                said = f"sound, quietest tenth of a second {min(parts):.4f}"
            else:
                ok = level < SILENCE
                said = "silence"
            print(f"{'ok  ' if ok else 'FAIL'} {case['case']}: {name} {level:.4f} ({said} expected)")
            failed += not ok
    sys.exit(1 if failed else 0)


if __name__ == "__main__":
    main()
