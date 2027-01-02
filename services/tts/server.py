"""The OpenAI /v1/audio/speech endpoint over Libra's voices, Aura's local speech."""

import json
import logging
import os
import select
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from .speech import FORMATS, Speech

MAX_BODY = 1 << 20
log = logging.getLogger("aura-tts")


class BadRequest(Exception):
    pass


def read_request(raw: bytes, voices: set[str], languages: set[str]) -> dict:
    """The fields Aura sends, checked. "model" and other OpenAI fields are accepted and ignored."""
    try:
        body = json.loads(raw)
    except ValueError as error:
        raise BadRequest("the body is not JSON") from error
    if not isinstance(body, dict):
        raise BadRequest("the body is not an object")
    text, voice = body.get("input"), body.get("voice")
    response_format, language = body.get("response_format", "mp3"), body.get("language")
    if not isinstance(text, str) or not text.strip():
        raise BadRequest("input is required")
    if voice not in voices:
        raise BadRequest(f"unknown voice {voice!r}: use one of {', '.join(sorted(voices))}")
    if response_format not in FORMATS:
        raise BadRequest(f"unknown response_format {response_format!r}: use one of {', '.join(FORMATS)}")
    if language is not None and language not in languages:
        raise BadRequest(f"unknown language {language!r}: use one of {', '.join(sorted(languages))}")
    return {"text": text, "voice": voice, "format": response_format, "language": language}


def handler(speech) -> type[BaseHTTPRequestHandler]:
    class Handler(BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def do_GET(self) -> None:
            if self.path == "/health":
                self.answer(200, "application/json", b'{"status":"healthy"}')
            else:
                self.fail(404, "not found")

        def do_POST(self) -> None:
            # An answer given before the body is read leaves it on the connection.
            self.close_connection = True
            if self.path != "/v1/audio/speech":
                return self.fail(404, "not found")
            try:
                size = int(self.headers.get("Content-Length", ""))
            except ValueError:
                return self.fail(411, "Content-Length is required")
            if not 0 <= size <= MAX_BODY:
                return self.fail(413, "the body is too large")
            start = time.monotonic()
            try:
                asked = read_request(self.rfile.read(size), speech.voices, speech.languages)
                sound = speech.speak(asked["text"], asked["voice"], asked["language"], self.caller_left)
                audio = speech.encode(sound, asked["format"])
            except (BadRequest, ValueError) as error:
                return self.fail(400, str(error))
            except ConnectionAbortedError:
                log.info("the caller left")
                return None
            except Exception:
                log.exception("speech failed")
                return self.fail(500, "speech failed")
            # The text is the person's: only its size is logged.
            log.info("spoke %d characters in %.1f s", len(asked["text"]), time.monotonic() - start)
            self.answer(200, FORMATS[asked["format"]][2], audio)

        def caller_left(self) -> bool:
            """The body is read, so the connection has something to read only when it is closed."""
            return bool(select.select([self.connection], [], [], 0)[0])

        def fail(self, status: int, message: str) -> None:
            self.answer(status, "application/json", json.dumps({"error": {"message": message}}).encode())

        def answer(self, status: int, mime: str, body: bytes) -> None:
            self.send_response(status)
            self.send_header("Content-Type", mime)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *args) -> None:
            pass

    return Handler


def main() -> None:
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(message)s")
    speech = Speech(os.environ["LIBRA_MODEL"], os.environ.get("TTS_LANGUAGE", "it"))
    server = ThreadingHTTPServer(("0.0.0.0", 8880), handler(speech))
    log.info("ready")
    server.serve_forever()


if __name__ == "__main__":
    main()
