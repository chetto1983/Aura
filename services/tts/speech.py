"""Text to audio bytes with Libra, on the CPU."""

import io
import os
from collections.abc import Callable
from concurrent.futures import ThreadPoolExecutor

import numpy as np
import soundfile as sf
from libra_tts import LibraTTS
from onnxruntime import InferenceSession, SessionOptions
from py3langid.langid import MODEL_FILE, LanguageIdentifier

from .hiss import clean

GAP = 0.3  # seconds between two sentences, as Libra leaves
# Under this the text is too short or too mixed to tell its language.
SURE = 0.9
# response_format -> (container, encoding, MIME type)
FORMATS = {
    "mp3": ("MP3", "MPEG_LAYER_III", "audio/mpeg"),
    "opus": ("OGG", "OPUS", "audio/ogg"),
    "wav": ("WAV", "PCM_16", "audio/wav"),
    "flac": ("FLAC", "PCM_16", "audio/flac"),
}


def single_thread(path: str) -> InferenceSession:
    options = SessionOptions()
    options.intra_op_num_threads = 1
    return InferenceSession(path, options, providers=["CPUExecutionProvider"])


def identifier(languages: set[str]) -> LanguageIdentifier:
    it = LanguageIdentifier.from_model_file(MODEL_FILE, norm_probs=True)
    it.set_languages(languages)
    return it


class Speech:
    def __init__(self, model: str, language: str, workers: int | None = None) -> None:
        # A sentence on each core. The predictor runs 16 tiny steps for each 80 ms of voice, which
        # more threads only slow. On 4 cores, seconds of work for a second of voice: 1.5 for one
        # sentence, 0.8 for three, 0.6 for six; with one thread for everything 2.0, 1.1 and 0.7.
        self.libra = LibraTTS(model, backend="onnx", threads=2)
        self.libra.backend.predictor = single_thread(self.libra.cfg.file("onnx", "predictor.onnx"))
        self.pool = ThreadPoolExecutor(workers or os.cpu_count())
        self.language = language
        self.languages = set(self.libra.cfg.languages)
        self.voices = set(self.libra.voices)
        self.identifier = identifier(self.languages)

    def language_of(self, text: str) -> str:
        language, probability = self.identifier.classify(text)
        return language if probability >= SURE else self.language

    def speak(
        self, text: str, voice: str, language: str | None = None, gone: Callable[[], bool] = lambda: False
    ) -> np.ndarray:
        """The sound of the text. Once `gone` says that nobody waits for it, no sentence is begun."""
        language = language or self.language_of(text)
        sentences = self.libra.front.utterances(text, language)
        if not sentences:
            raise ValueError("the text has nothing to speak")

        def sentence(words: str) -> np.ndarray:
            if gone():
                raise ConnectionAbortedError
            sound = self.libra.synthesize(words, voice=voice, lang=language)
            return clean(sound, self.libra.sample_rate) if len(sound) else sound

        spoken = list(self.pool.map(sentence, sentences))
        pause = np.zeros(int(GAP * self.libra.sample_rate))
        return np.concatenate([part for sound in spoken for part in (sound, pause)][:-1])

    def encode(self, sound: np.ndarray, response_format: str) -> bytes:
        container, encoding, _ = FORMATS[response_format]
        out = io.BytesIO()
        sf.write(out, np.clip(sound, -1, 1), self.libra.sample_rate, format=container, subtype=encoding)
        return out.getvalue()
