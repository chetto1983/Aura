"""Takes the hiss out of a synthetic voice.

Two kinds were measured on Libra's voices: a steady one, also in the pauses, and one that sounds
only over the vowels, above 5 kHz. What is left alone matters as much: s, f and z are noise too.
"""

import numpy as np

WINDOW, HOP = 1024, 256
VOWEL_HISS_FROM = 5000  # Hz
VOWEL_HISS_CUT = 10  # dB; 18 dB made a recogniser miss a word
PAUSE = 38  # dB under the loudest speech
FLOOR = 0.03


def clean(voice: np.ndarray, rate: int) -> np.ndarray:
    window = np.sqrt(np.hanning(WINDOW + 1)[:-1])
    padded = np.pad(voice, (WINDOW, WINDOW + HOP))
    starts = range(0, len(padded) - WINDOW + 1, HOP)
    spectra = np.fft.rfft(np.stack([padded[s : s + WINDOW] * window for s in starts]), axis=1)
    hertz = np.fft.rfftfreq(WINDOW, 1 / rate)
    power = np.abs(spectra) ** 2

    spectra *= _steady_gain(power)
    spectra *= _vowel_gain(power, hertz)

    out = np.zeros(len(padded))
    for start, frame in zip(starts, np.fft.irfft(spectra, WINDOW, axis=1), strict=True):
        out[start : start + WINDOW] += frame * window
    return out[WINDOW : WINDOW + len(voice)] * 2 * HOP / WINDOW


def _smooth(values: np.ndarray, width: int) -> np.ndarray:
    return np.convolve(values, np.ones(width) / width, "same")


def _steady_gain(power: np.ndarray) -> np.ndarray:
    """Subtracts the noise heard in the pauses, and closes the pauses. Without a pause, nothing."""
    level = 10 * np.log10(power.sum(1) + 1e-12)
    loud = np.percentile(level, 95)
    # Under 75 dB it is digital silence, which says nothing about the noise.
    pause = (level < loud - PAUSE) & (level > loud - 75)
    if pause.sum() < 5:
        return np.ones_like(power)
    noise = np.median(power[pause], axis=0) * 2.5
    gain = np.sqrt(np.clip(1 - noise / (power + 1e-15), 0.01, 1))
    gain = np.apply_along_axis(_smooth, 1, gain, 5)
    # A frame takes the next one's gain when that is higher, so that no consonant loses its start.
    gain = np.maximum(gain, np.vstack([gain[1:], gain[-1:]]))
    speech = _smooth(np.clip((level - (loud - 45)) / 8, 0, 1), 9)
    return gain * (FLOOR + (1 - FLOOR) * np.minimum(1, 2 * speech))[:, None]


def _vowel_gain(power: np.ndarray, hertz: np.ndarray) -> np.ndarray:
    low = power[:, hertz < 1200].sum(1) + 1e-9
    high = power[:, hertz >= VOWEL_HISS_FROM].sum(1) + 1e-9
    vowel = _smooth(np.clip((10 * np.log10(low / high) - 3) / 9, 0, 1), 5)
    above = np.clip(2 * np.log2(np.maximum(hertz, 1) / VOWEL_HISS_FROM) + 0.5, 0, 1)
    return 10 ** (-VOWEL_HISS_CUT * vowel[:, None] * above / 20)
