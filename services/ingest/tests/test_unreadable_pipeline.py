"""One unreadable file among readable ones: its own record, and no word about the others.

The production indexing path (space_driver.py) over one CocoIndex state and a real ArcadeDB:
the second pass calls no model, and a new version of a file, locked or not, takes over.
"""

import re

import pytest

from ingest.tests import disposable
from ingest.tests.test_unreadable import TEXT, pdf, stub_reader

DATABASE = "aura_t_unreadable"


@pytest.fixture
def database():
    disposable.drop(DATABASE)
    try:
        yield DATABASE
    finally:
        disposable.drop(DATABASE)


@pytest.fixture
def run(database, tmp_path):
    """One pass over the named files: how many it extracted, embedding requests and reader calls."""
    path, calls = stub_reader(tmp_path)

    def one(files):
        before = len(calls.read_text().splitlines())
        stdout = disposable.space_driver_pass(
            database, [f"{name}=@{file}" for name, file in files.items()], tmp_path / "coco.db",
            PATH=path, STUB_CALLS=str(calls), STUB_EXIT="4",
            STUB_STDERR="cannot open: Command Line Error: Incorrect password")
        requests = int(re.search(r"^REQUESTS (\d+)$", stdout, re.MULTILINE).group(1))
        return stdout.count("[extract] "), requests, len(calls.read_text().splitlines()) - before

    return one


def rows():
    found = disposable.query(DATABASE, "SELECT source_key, unreadable, passage_count FROM IndexedDocument")
    return {row["source_key"]: (row["unreadable"], row["passage_count"] > 0) for row in found}


def test_one_locked_file_among_two_good_ones(run, tmp_path):
    locked = pdf(tmp_path / "chiusa.pdf", user_password="x", owner_password="y")
    good = {name: pdf(tmp_path / name, text=f"{TEXT} {name}") for name in ("una.pdf", "due.pdf")}
    files = {"chiusa.pdf": locked, **good}

    assert run(files)[0] == 3
    assert rows() == {"chiusa.pdf": ("password", False), "una.pdf": ("", True), "due.pdf": ("", True)}
    (record,) = disposable.query(DATABASE, "SELECT file_name, size_bytes FROM IndexedDocument "
                                           "WHERE source_key = 'chiusa.pdf'")
    assert (record["file_name"], record["size_bytes"]) == ("chiusa.pdf", locked.stat().st_size)

    # A second full pass reads nothing, embeds nothing and asks the reader nothing.
    assert run(files) == (0, 0, 0)

    # The same key again without its password, and another one with a password now.
    assert run({**files, "chiusa.pdf": good["una.pdf"]})[0] == 1
    assert rows()["chiusa.pdf"] == ("", True)
    assert run({**files, "due.pdf": locked})[0] == 2
    assert rows() == {"chiusa.pdf": ("password", False), "una.pdf": ("", True), "due.pdf": ("password", False)}
