"""Speak lines of text into WAV files: voice.py OUT_DIR LINES.json [VOICE].

Runs in its own virtual environment, which reel.py makes the first time.
"""

import hashlib
import json
import pathlib
import sys
import urllib.request

import numpy as np
import soundfile as sf
from kokoro_onnx import Kokoro

RELEASE = "https://github.com/thewh1teagle/kokoro-onnx/releases/download/model-files-v1.0/"
FILES = {
    "kokoro-v1.0.fp16.onnx": "c1610a859f3bdea01107e73e50100685af38fff88f5cd8e5c56df109ec880204",
    "voices-v1.0.bin": "bca610b8308e8d99f32e6fe4197e7ec01679264efed0cac9140fe9c29f1fbf7d",
}
# The first letter of a voice is its language, as Kokoro names them.
LANGUAGES = {"i": "it", "a": "en-us", "b": "en-gb", "e": "es", "f": "fr-fr", "p": "pt-br"}


def fetch(home: pathlib.Path, name: str, digest: str) -> str:
    target = home / name
    if not target.exists():
        part = target.with_suffix(".part")
        urllib.request.urlretrieve(RELEASE + name, part)
        if hashlib.sha256(part.read_bytes()).hexdigest() != digest:
            part.unlink()
            raise SystemExit(f"{name}: the download is not the file expected")
        part.rename(target)
    return str(target)


def main() -> None:
    out, lines = pathlib.Path(sys.argv[1]), json.loads(pathlib.Path(sys.argv[2]).read_text())
    voice = sys.argv[3] if len(sys.argv) > 3 else "if_sara"
    home = pathlib.Path(sys.prefix)
    model, voices = (fetch(home, name, digest) for name, digest in FILES.items())
    kokoro = Kokoro(model, voices)
    for index, text in lines.items():
        audio, rate = kokoro.create(text, voice=voice, speed=1.08, lang=LANGUAGES[voice[0]])
        loud = np.where(np.abs(audio) > 0.01)[0]
        sf.write(out / f"voice-{index}.wav", audio[max(0, loud[0] - 400) : loud[-1] + 1500], rate)


if __name__ == "__main__":
    main()
