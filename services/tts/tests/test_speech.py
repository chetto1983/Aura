import threading

import numpy as np
import pytest

from tts.speech import FORMATS, GAP, Speech, identifier


class FakeLibra:
    sample_rate = 24000

    def __init__(self, together: int = 1) -> None:
        self.front, self.asked = self, []
        self.barrier = threading.Barrier(together)

    def utterances(self, text, language):
        return [s for s in text.split("|") if s]

    def synthesize(self, sentence, voice, lang):
        self.barrier.wait(5)
        self.asked.append((sentence, voice, lang))
        return np.full(2400, len(sentence) / 100)


class FakeIdentifier:
    def __init__(self, language, probability) -> None:
        self.answer = language, probability

    def classify(self, text):
        return self.answer


@pytest.fixture
def speech(monkeypatch):
    from concurrent.futures import ThreadPoolExecutor

    monkeypatch.setattr("tts.speech.clean", lambda sound, rate: sound)
    it = Speech.__new__(Speech)
    it.libra, it.language, it.identifier = FakeLibra(), "it", FakeIdentifier("en", 0.99)
    with ThreadPoolExecutor(4) as it.pool:
        yield it


def test_the_sentences_come_back_in_order_with_a_pause_between(speech):
    speech.libra = FakeLibra(together=3)  # passes only when the three are spoken at the same time
    sound = speech.speak("a|bbb|cc", "nina", "it")
    gap = int(GAP * 24000)
    assert len(sound) == 3 * 2400 + 2 * gap
    assert [sound[0], sound[2400 + gap], sound[-1]] == [0.01, 0.03, 0.02]
    assert not sound[2400 : 2400 + gap].any()


def test_the_language_is_the_text_s_when_sure_and_the_person_s_otherwise(speech):
    speech.speak("hello", "nina")
    speech.identifier = FakeIdentifier("pt", 0.5)
    speech.speak("ok", "nina")
    speech.speak("ok", "nina", "de")
    assert [lang for _, _, lang in speech.libra.asked] == ["en", "it", "de"]


def test_nothing_to_speak_is_the_caller_s_mistake(speech):
    with pytest.raises(ValueError, match="nothing to speak"):
        speech.speak("|", "nina", "it")


@pytest.mark.parametrize(("name", "start"), [("mp3", b"\xff"), ("opus", b"OggS"), ("wav", b"RIFF"), ("flac", b"fLaC")])
def test_every_format_is_written(speech, name, start):
    assert set(FORMATS) == {"mp3", "opus", "wav", "flac"}
    assert speech.encode(np.sin(np.arange(24000) / 20) * 1.5, name).startswith(start)


LIBRA = {"en", "zh", "ja", "ko", "de", "fr", "es", "it", "pt", "ru", "ar", "hi", "pa", "bn", "ur", "id"}


@pytest.mark.parametrize(
    ("text", "language"),
    [
        ("Ho spostato la riunione con Marco Bellini a giovedì alle quindici.", "it"),
        ("You have three meetings today, and the first one starts at nine.", "en"),
        ("Sie haben heute drei Termine, und der erste beginnt um neun.", "de"),
        ("Vous avez trois rendez-vous aujourd'hui, le premier est à neuf heures.", "fr"),
        ("Tiene tres reuniones hoy y la primera empieza a las nueve.", "es"),
        ("Fatto!", "it"),
        ("Ok.", "it"),
        ("Ciao, Elena Rossi.", "it"),
    ],
)
def test_the_language_of_real_texts(speech, text, language):
    speech.identifier = identifier(LIBRA)
    assert speech.language_of(text) == language


def test_no_sentence_is_begun_for_a_caller_who_left(speech):
    with pytest.raises(ConnectionAbortedError):
        speech.speak("a|b|c", "nina", "it", gone=lambda: True)
    assert speech.libra.asked == []
