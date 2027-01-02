import json
import socket
import threading
import time
import urllib.error
import urllib.request
from http.server import ThreadingHTTPServer

import numpy as np
import pytest

from tts.server import BadRequest, handler, read_request

VOICES, LANGUAGES = {"nina", "jon"}, {"it", "en"}


def ask(**changes) -> bytes:
    body = {"input": "Ciao", "voice": "nina", "response_format": "opus"} | changes
    return json.dumps({k: v for k, v in body.items() if v is not None}).encode()


def test_it_reads_what_aura_sends():
    assert read_request(ask(model="any"), VOICES, LANGUAGES) == {
        "text": "Ciao", "voice": "nina", "format": "opus", "language": None,
    }
    assert read_request(ask(response_format=None), VOICES, LANGUAGES)["format"] == "mp3"


@pytest.mark.parametrize(
    ("raw", "why"),
    [
        (b"{", "not JSON"),
        (b"[]", "not an object"),
        (ask(input="  "), "input is required"),
        (ask(input=3), "input is required"),
        (ask(voice="if_sara"), "unknown voice 'if_sara': use one of jon, nina"),
        (ask(voice=None), "unknown voice"),
        (ask(response_format="aac"), "unknown response_format"),
        (ask(language="xx"), "unknown language"),
    ],
)
def test_it_says_what_is_wrong(raw, why):
    with pytest.raises(BadRequest, match=why):
        read_request(raw, VOICES, LANGUAGES)


class FakeSpeech:
    voices, languages = VOICES, LANGUAGES

    def __init__(self):
        self.waiting, self.left = threading.Event(), threading.Event()

    def speak(self, text, voice, language, gone):
        assert not gone()
        if text == "wait":
            self.waiting.set()
            while not gone():
                time.sleep(0.01)
            self.left.set()
            raise ConnectionAbortedError
        if text == "boom":
            raise RuntimeError("secret detail")
        return np.zeros(10)

    def encode(self, sound, response_format):
        return b"audio-" + response_format.encode()


@pytest.fixture
def speech():
    return FakeSpeech()


@pytest.fixture
def url(speech):
    server = ThreadingHTTPServer(("127.0.0.1", 0), handler(speech))
    thread = threading.Thread(target=server.serve_forever)
    thread.start()
    yield f"http://127.0.0.1:{server.server_port}"
    server.shutdown()
    thread.join()
    server.server_close()


def call(url, path, data=None):
    try:
        with urllib.request.urlopen(urllib.request.Request(url + path, data=data), timeout=5) as answer:
            return answer.status, answer.headers["Content-Type"], answer.read()
    except urllib.error.HTTPError as error:
        with error:
            return error.code, error.headers["Content-Type"], error.read()


def test_the_endpoint(url):
    assert call(url, "/health")[0] == 200
    assert call(url, "/v1/audio/speech", ask()) == (200, "audio/ogg", b"audio-opus")
    assert call(url, "/v1/audio/speech", ask(input=""))[0] == 400
    assert call(url, "/nowhere", ask())[0] == 404


def test_a_failure_does_not_tell_its_cause(url):
    status, _, body = call(url, "/v1/audio/speech", ask(input="boom"))
    assert status == 500
    assert b"secret" not in body


def test_it_stops_when_the_caller_leaves(url, speech):
    body = ask(input="wait")
    with socket.create_connection(("127.0.0.1", int(url.rsplit(":", 1)[1]))) as caller:
        caller.sendall(b"POST /v1/audio/speech HTTP/1.1\r\nContent-Length: %d\r\n\r\n" % len(body) + body)
        assert speech.waiting.wait(5)
        assert not speech.left.is_set()
    assert speech.left.wait(5)
