"""Write a light background track, free of rights: music.py OUT.wav SECONDS [BPM]."""

import sys
import wave

import numpy as np

RATE = 48000
# Four bars, each a chord and its bass note, as MIDI numbers.
BARS = [([60, 64, 67, 71], 36), ([57, 60, 64, 67], 33), ([65, 69, 72, 76], 41), ([67, 71, 74, 77], 43)]


def times(seconds: float) -> np.ndarray:
    return np.arange(int(RATE * seconds)) / RATE


def hertz(note: int) -> float:
    return 440 * 2 ** ((note - 69) / 12)


def pluck(note: int) -> np.ndarray:
    t, w = times(0.5), 2 * np.pi * hertz(note)
    return (np.sin(w * t) + 0.35 * np.sin(2 * w * t)) * np.exp(-7 * t) * np.minimum(1, 400 * t)


def bass(note: int, seconds: float) -> np.ndarray:
    t = times(seconds)
    return np.tanh(1.6 * np.sin(2 * np.pi * hertz(note) * t)) * np.exp(-3 * t) * np.minimum(1, 200 * t)


def kick() -> np.ndarray:
    t = times(0.28)
    return np.sin(2 * np.pi * (48 * t + 4.4 * (1 - np.exp(-32 * t)))) * np.exp(-15 * t)


def noise(random: np.random.Generator, seconds: float, decay: float) -> np.ndarray:
    t = times(seconds)
    return np.diff(random.normal(size=len(t) + 1)) * np.exp(-decay * t)


def pad(chord: list[int], seconds: float) -> np.ndarray:
    t = times(seconds)
    swell = np.minimum(1, 3 * t) * np.minimum(1, 4 * (seconds - t))
    return sum(np.sin(2 * np.pi * hertz(n) * t + i) for i, n in enumerate(chord)) * swell


def track(seconds: float, bpm: float) -> np.ndarray:
    beat, random = 60 / bpm, np.random.default_rng(3)
    mix = np.zeros((int(RATE * seconds), 2))

    def add(sound: np.ndarray, at: float, gain: float, side: float = 0) -> None:
        start = int(at * RATE)
        sound = sound[: max(0, len(mix) - start)]
        mix[start : start + len(sound)] += sound[:, None] * gain * np.array([1 - side, 1 + side])

    for index in range(int(seconds / beat) + 1):
        at, (chord, low) = index * beat, BARS[index // 4 % 4]
        if index % 4 == 0:
            add(pad(chord, 4 * beat), at, 0.035)
        for half in range(2):
            add(pluck(chord[(index * 2 + half * 3) % 4] + 12), at + half * beat / 2, 0.1, 0.35 - 0.7 * half)
        # The first bars stay light, so that the opening words are heard alone.
        if index < 6:
            continue
        add(kick(), at, 0.55)
        add(bass(low, 0.9 * beat), at, 0.2)
        for half in range(2):
            add(noise(random, 0.05, 90), at + half * beat / 2, 0.03)
        if index % 2:
            add(noise(random, 0.16, 28), at, 0.07)
    tail = min(len(mix), int(1.1 * RATE))
    mix[-tail:] *= np.linspace(1, 0, tail)[:, None]
    return mix / np.abs(mix).max() * 0.6


def main() -> None:
    bpm = float(sys.argv[3]) if len(sys.argv) > 3 else 112
    with wave.open(sys.argv[1], "wb") as out:
        out.setnchannels(2)
        out.setsampwidth(2)
        out.setframerate(RATE)
        out.writeframes((track(float(sys.argv[2]), bpm) * 32767).astype("<i2").tobytes())


if __name__ == "__main__":
    main()
