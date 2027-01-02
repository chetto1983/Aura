"""Speak lines of text into WAV files: voice.py OUT_DIR LINES.json VOICE LANGUAGE.

Runs in its own virtual environment, which reel.py makes the first time.
"""

import json
import pathlib
import sys

import numpy as np
import soundfile as sf
from supertonic import TTS

WINDOW, HOP = 1024, 256
HISS_FROM = 5000  # Hz
HISS_CUT = 14  # dB


def without_hiss(voice: np.ndarray, rate: int) -> np.ndarray:
    """Lowers the electronic hiss the model puts over vowels, and leaves s, f and z their breath."""
    window = np.sqrt(np.hanning(WINDOW + 1)[:-1])
    padded = np.pad(voice, (WINDOW, WINDOW + HOP))
    starts = range(0, len(padded) - WINDOW + 1, HOP)
    spectra = np.fft.rfft(np.stack([padded[s : s + WINDOW] * window for s in starts]), axis=1)
    hertz = np.fft.rfftfreq(WINDOW, 1 / rate)
    power = np.abs(spectra) ** 2
    low, high = power[:, hertz < 1200].sum(1) + 1e-9, power[:, hertz >= HISS_FROM].sum(1) + 1e-9
    vowel = np.convolve(np.clip((10 * np.log10(low / high) - 3) / 9, 0, 1), np.ones(5) / 5, "same")
    above = np.clip(2 * np.log2(np.maximum(hertz, 1) / HISS_FROM) + 0.5, 0, 1)
    spectra *= 10 ** (-HISS_CUT * vowel[:, None] * above / 20)
    clean = np.zeros(len(padded))
    for start, frame in zip(starts, np.fft.irfft(spectra, WINDOW, axis=1), strict=True):
        clean[start : start + WINDOW] += frame * window
    return clean[WINDOW : WINDOW + len(voice)] * 2 * HOP / WINDOW


def main() -> None:
    out, lines, voice, language = pathlib.Path(sys.argv[1]), sys.argv[2], sys.argv[3], sys.argv[4]
    speaker = TTS(model_dir=pathlib.Path(sys.prefix) / "model", auto_download=True)
    style = speaker.get_voice_style(voice_name=voice)
    for index, text in json.loads(pathlib.Path(lines).read_text()).items():
        spoken, _ = speaker.synthesize(text, voice_style=style, lang=language, total_steps=12, speed=1.1)
        audio = without_hiss(np.asarray(spoken).reshape(-1), speaker.sample_rate)
        loud = np.where(np.abs(audio) > 0.01)[0]
        sf.write(out / f"voice-{index}.wav", audio[max(0, loud[0] - 400) : loud[-1] + 2000], speaker.sample_rate)


if __name__ == "__main__":
    main()
