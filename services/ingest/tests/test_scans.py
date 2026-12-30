"""A scan left alone comes back, and costs nothing while it waits.

The production indexing path (space_driver.py) over one CocoIndex state and a real ArcadeDB, with
aura-media-index replaced by a stub that keeps the scan's note as the real one does.
"""

import os
import re
import time

import pytest

from ingest import arcade, media, scans
from ingest.tests import disposable
from ingest.tests.test_unreadable import pdf

DATABASE = "aura_t_scans"

# "$6" is the note, after -kind pdf -name NAME -note. A scan named buona is always read.
STUB = """#!/bin/sh
echo "$4" >> "$STUB_CALLS"
case "$4" in buona*) echo "PDF page 1: preventivo"; exit 0;; esac
if [ "$STUB_EXIT" = 6 ]; then mkdir -p "$(dirname "$6")"; echo "{\\"retry_at\\": $STUB_RETRY_AT}" > "$6"; fi
printf %s "$STUB_TEXT"
exit "$STUB_EXIT"
"""


@pytest.fixture
def run(tmp_path):
    """One pass over the two scans: which of them the reader was asked for."""
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    stub = bin_dir / "aura-media-index"
    stub.write_text(STUB)
    stub.chmod(0o755)
    calls = tmp_path / "calls"
    calls.touch()
    files = [f"{name}=@{pdf(tmp_path / name, text='')}" for name in ("buona.pdf", "lenta.pdf")]
    disposable.drop(DATABASE)

    def one(exit_code, text="", retry_at=0):
        before = len(calls.read_text().splitlines())
        disposable.space_driver_pass(
            DATABASE, files, tmp_path / "state" / "coco.db", PATH=f"{bin_dir}:{os.environ['PATH']}",
            STUB_CALLS=str(calls), STUB_EXIT=str(exit_code), STUB_TEXT=text, STUB_RETRY_AT=str(retry_at))
        return calls.read_text().splitlines()[before:]

    (tmp_path / "state").mkdir()
    try:
        yield one
    finally:
        disposable.drop(DATABASE)


def rows():
    found = disposable.query(DATABASE, "SELECT source_key, unreadable, passage_count FROM IndexedDocument")
    return {row["source_key"]: (row["unreadable"], row["passage_count"] > 0) for row in found}


READ = ("", True)


def test_a_scan_left_alone_has_a_reason_and_comes_back(run):
    # While its passes fail it has no record, and the other scan is not paid for again.
    started = time.time()
    assert sorted(run(1)) == ["buona.pdf", "lenta.pdf"]
    assert run(1) == ["lenta.pdf"]
    assert rows() == {"buona.pdf": READ}

    # The two passes below have to end inside the wait, on a slow runner too: six times the two above.
    retry_at = int(time.time() + max(15, 6 * (time.time() - started)))
    assert run(6, retry_at=retry_at) == ["lenta.pdf"]
    assert rows() == {"buona.pdf": READ, "lenta.pdf": ("later", False)}
    assert run(0, text="mai chiesta") == []
    assert time.time() < retry_at, "the pass above did not end inside the wait"

    # Its time has come and the reader still fails: what the person sees stays, and it is asked again.
    time.sleep(max(0, retry_at + 1 - time.time()))
    assert run(1) == ["lenta.pdf"]
    assert rows()["lenta.pdf"] == ("later", False)
    assert run(0, text="PDF page 1: cancello") == ["lenta.pdf"]
    assert rows() == {"buona.pdf": READ, "lenta.pdf": READ}
    assert run(1) == []

    # What a pass asks the index before it removes a note.
    known = {row["raw_sha256"] for row in disposable.query(DATABASE, "SELECT raw_sha256 FROM IndexedDocument")}
    asked = arcade.indexed_hashes(disposable.ARCADE_HTTP, DATABASE, disposable.AUTH, known | {"0" * 64}, 30)
    assert asked == known and known


def test_a_scan_left_alone_keeps_the_pages_that_were_read(run):
    text = "PDF page 1: cancello\n\nPDF page 2: could not be read"
    assert "lenta.pdf" in run(6, text=text, retry_at=int(time.time()) + 3600)
    assert rows()["lenta.pdf"] == READ
    (passage,) = disposable.query(DATABASE, "SELECT text FROM Passage WHERE source_key = 'lenta.pdf'")
    assert re.sub(r"\s+", " ", passage["text"]) == re.sub(r"\s+", " ", text)
    assert run(1) == []


@pytest.fixture
def notes(tmp_path, monkeypatch):
    monkeypatch.setenv("COCOINDEX_DB", str(tmp_path / "coco.db"))
    directory = tmp_path / "scans"
    directory.mkdir()
    old = time.time() - 46 * 24 * 3600
    for name, content, age in (("fatta.json", '{"done": true}', None), ("aspetta.json", '{"retry_at": 9}', None),
                               ("aspetta.json.12.tmp", '{"re', None), ("andata.json", '{"retry_at": 9}', None),
                               ("andata.json.7.tmp", '{"re', None), ("vecchia.json", '{"retry_at": 9}', old),
                               ("rotta.json", '{"done"', None), ("nulla.json", "null", None)):
        path = directory / name
        path.write_text(content)
        if age:
            os.utime(path, (age, age))
    return lambda: sorted(path.name for path in directory.iterdir())


KEPT = ["aspetta.json", "aspetta.json.12.tmp", "nulla.json", "rotta.json"]
LIVE = {"fatta", "aspetta", "rotta", "nulla"}


def test_a_note_goes_once_its_scan_is_written_down_or_its_file_has_gone(notes):
    def not_asked(_hashes):
        raise AssertionError("asked after a pass that was not clean")

    scans.forget(False, not_asked)
    assert notes() == sorted([*KEPT, "andata.json", "andata.json.7.tmp", "fatta.json"])
    asked = []
    scans.forget(True, lambda hashes: asked.append(hashes) or LIVE)
    assert notes() == KEPT
    assert asked == [LIVE | {"andata"}]


def test_no_note_goes_when_the_index_does_not_answer(notes, capsys):
    def down(_hashes):
        raise arcade.ArcadeSchemaError("connection refused")

    before = notes()
    scans.forget(True, down)
    assert notes() == [name for name in before if name != "vecchia.json"]
    assert "connection refused" in capsys.readouterr().err


def test_an_index_with_no_note_beside_it_is_not_asked(tmp_path, monkeypatch):
    monkeypatch.setenv("COCOINDEX_DB", str(tmp_path / "coco.db"))
    (tmp_path / "scans").mkdir()
    scans.forget(True, lambda _hashes: pytest.fail("asked"))


@pytest.mark.parametrize(("note", "reason"), [
    ('{"retry_at": 99}', "later"), ('{"retry_at": 99, "done": true}', "no_text"), ('{"done": true}', "no_text"),
    ("null", "no_text"), ('{"re', "no_text"), (None, "no_text"),
])
def test_a_scan_with_nothing_read_is_not_called_one_without_text(tmp_path, monkeypatch, note, reason):
    monkeypatch.setenv("COCOINDEX_DB", str(tmp_path / "coco.db"))
    monkeypatch.setattr(media, "extract_scanned_pdf", lambda _path, _name: "")
    scan = tmp_path / "scan.pdf"
    scan.write_bytes(b"%PDF")
    if note is not None:
        path = scans.note_for(media._content_sha256(str(scan)))
        path.parent.mkdir()
        path.write_text(note)
    assert media._scan_text(str(scan), "scan.pdf").reason == reason


def test_nothing_is_kept_outside_the_supervisor(monkeypatch):
    monkeypatch.setenv("COCOINDEX_DB", "")
    assert scans.note_for("ab12") is None
    scans.forget(True, lambda _hashes: pytest.fail("asked"))


def test_a_wait_ends_at_its_time():
    now = time.time()
    assert scans._still_left_alone("note", int(now) + 60).memo_valid
    assert not scans._still_left_alone("note", int(now) - 1).memo_valid


def test_a_note_is_named_after_the_content(monkeypatch, tmp_path):
    monkeypatch.setenv("COCOINDEX_DB", str(tmp_path / "coco.db"))
    assert scans.note_for("ab12") == tmp_path / "scans" / "ab12.json"
