import numpy as np

from tts.hiss import clean

RATE = 24000
RANDOM = np.random.default_rng(1)


def tone(seconds: float) -> np.ndarray:
    t = np.arange(int(seconds * RATE)) / RATE
    return 0.3 * np.sin(2 * np.pi * 220 * t)


def noise(seconds: float, level: float) -> np.ndarray:
    return RANDOM.normal(size=int(seconds * RATE)) * level


def above_5k(sound: np.ndarray) -> float:
    spectrum = np.abs(np.fft.rfft(sound)) ** 2
    return spectrum[np.fft.rfftfreq(len(sound), 1 / RATE) > 6000].sum()


def test_a_steady_hiss_leaves_the_pauses():
    hissing = np.concatenate([tone(1), np.zeros(RATE // 2), tone(1)]) + noise(2.5, 0.0005)
    pause = slice(int(1.15 * RATE), int(1.35 * RATE))
    cleaned = clean(hissing, RATE)
    assert np.std(cleaned[pause]) < np.std(hissing[pause]) / 20
    assert len(cleaned) == len(hissing)


def test_the_hiss_over_a_vowel_is_lowered_and_the_vowel_is_not():
    vowel = tone(1)
    hissing = vowel + noise(1, 0.003)
    cleaned = clean(hissing, RATE)
    assert above_5k(cleaned) < above_5k(hissing) / 5
    middle = slice(RATE // 4, 3 * RATE // 4)
    assert abs(np.std(cleaned[middle]) / np.std(vowel[middle]) - 1) < 0.02


def test_an_s_keeps_its_breath():
    sibilant = noise(0.3, 0.1)
    speech = np.concatenate([tone(0.6), sibilant, tone(0.6)])
    inside = slice(int(0.68 * RATE), int(0.82 * RATE))
    assert above_5k(clean(speech, RATE)[inside]) > 0.9 * above_5k(speech[inside])


def test_silence_and_a_very_short_sound_pass():
    assert not clean(np.zeros(RATE), RATE).any()
    assert len(clean(tone(0.005), RATE)) == int(0.005 * RATE)
