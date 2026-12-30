"""A file that cannot be read says why, and a failed service is never written down as that.

_extract is run as the pipeline runs it, over real files made here: Tika, LibreOffice and
poppler are the image's own. Only the reader of scans, aura-media-index, is a stub, so a test
decides what it answers. The password-protected Office files are fixtures (fixtures/locked):
nothing in the image can write one.
"""

import os
import pathlib
import shutil
import subprocess
import zipfile

import pytest
from pypdf import PdfWriter
from pypdf.generic import DecodedStreamObject, DictionaryObject, NameObject

from ingest import app

LOCKED = pathlib.Path(__file__).parent / "fixtures" / "locked"
TEXT = "Prova fattura Rossi"

STUB = """#!/bin/sh
echo "$*" >> "$STUB_CALLS"
if [ -n "$STUB_EXIT" ]; then echo "$STUB_STDERR" >&2; exit "$STUB_EXIT"; fi
printf %s "$STUB_TEXT"
"""


def stub_reader(tmp_path) -> tuple[str, pathlib.Path]:
    """The stub reader in its own directory: that PATH entry, and the file its calls go to."""
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    stub = bin_dir / "aura-media-index"
    stub.write_text(STUB)
    stub.chmod(0o755)
    log = tmp_path / "calls"
    log.touch()
    return f"{bin_dir}:{os.environ['PATH']}", log


@pytest.fixture
def reader(tmp_path, monkeypatch):
    """The stub reader on PATH: set its answer with `answer`, count its calls with `calls`."""
    path, log = stub_reader(tmp_path)
    monkeypatch.setenv("PATH", path)
    monkeypatch.setenv("STUB_CALLS", str(log))

    class Reader:
        def answer(self, text="", exit_code="", stderr=""):
            monkeypatch.setenv("STUB_TEXT", text)
            monkeypatch.setenv("STUB_EXIT", exit_code)
            monkeypatch.setenv("STUB_STDERR", stderr)

        def calls(self):
            return log.read_text().splitlines()

    found = Reader()
    found.answer()
    return found


def pdf(path, text=TEXT, user_password=None, owner_password=None):
    """A one-page PDF with `text` on it, or with no text layer at all for text=""."""
    writer = PdfWriter()
    page = writer.add_blank_page(width=612, height=792)
    if text:
        font = DictionaryObject({NameObject("/Type"): NameObject("/Font"),
                                 NameObject("/Subtype"): NameObject("/Type1"),
                                 NameObject("/BaseFont"): NameObject("/Helvetica")})
        page[NameObject("/Resources")] = DictionaryObject({NameObject("/Font"): DictionaryObject(
            {NameObject("/F1"): writer._add_object(font)})})
        content = DecodedStreamObject()
        content.set_data(f"BT /F1 12 Tf 72 700 Td ({text}) Tj ET".encode())
        page[NameObject("/Contents")] = writer._add_object(content)
    if owner_password is not None:
        writer.encrypt(user_password or "", owner_password, use_128bit=True)
    with open(path, "wb") as out:
        writer.write(out)
    return path


def office(tmp_path, suffix):
    """A real file of this kind holding TEXT, written by LibreOffice."""
    source = tmp_path / "src" / ("tabella.csv" if suffix in ("xlsx", "xls") else "lettera.txt")
    source.parent.mkdir(exist_ok=True)
    source.write_text(TEXT)
    subprocess.run(["soffice", "--headless", "--convert-to", suffix, "--outdir", str(source.parent), str(source)],
                   check=True, capture_output=True, timeout=300)
    return source.with_suffix("." + suffix)


def cut(path, to):
    data = path.read_bytes()
    to.write_bytes(data[: len(data) // 2])
    return to


def read(path):
    return app._extract(path.read_bytes(), path.suffix, path.name, None)


def assert_unreadable(extracted, reason):
    assert extracted.unreadable == reason
    # Nothing of it is chunked, embedded or searched as text.
    assert (extracted.text, extracted.card, extracted.description, extracted.rows) == ("", "", "", [])


def test_a_pdf_with_a_password(tmp_path, reader):
    reader.answer(exit_code="4", stderr="cannot open: Command Line Error: Incorrect password")
    assert_unreadable(read(pdf(tmp_path / "a.pdf", user_password="x", owner_password="y")), "password")


@pytest.mark.parametrize("suffix", ["docx", "xlsx", "doc", "xls", "odt"])
def test_an_office_file_with_a_password(suffix, reader):
    assert_unreadable(read(LOCKED / f"password.{suffix}"), "password")
    assert reader.calls() == []


@pytest.mark.parametrize("suffix", ["pdf", "docx", "xlsx", "doc", "odt", "png", "m4a", "txt"])
def test_an_empty_file(tmp_path, suffix, reader):
    empty = tmp_path / f"vuoto.{suffix}"
    empty.write_bytes(b"")
    assert_unreadable(read(empty), "empty")
    assert reader.calls() == []


def test_a_cut_pdf(tmp_path, reader):
    reader.answer(exit_code="4", stderr="cannot open: Syntax Error: Couldn't find trailer dictionary")
    assert_unreadable(read(cut(pdf(tmp_path / "a.pdf"), tmp_path / "rotto.pdf")), "broken")


@pytest.mark.parametrize("suffix", ["docx", "xlsx", "doc", "odt"])
def test_a_cut_office_file(tmp_path, suffix, reader):
    assert_unreadable(read(cut(office(tmp_path, suffix), tmp_path / f"rotto.{suffix}")), "broken")
    assert reader.calls() == []


def test_a_scan_the_reader_finds_nothing_in(tmp_path, reader):
    assert_unreadable(read(pdf(tmp_path / "scan.pdf", text="")), "no_text")
    assert len(reader.calls()) == 1


def test_a_scan_too_long_to_be_read(tmp_path, reader):
    reader.answer(exit_code="5", stderr="the scan has more pages than are read")
    assert_unreadable(read(pdf(tmp_path / "scan.pdf", text="")), "too_long")


@pytest.mark.parametrize("stderr", [
    "describe scanned PDF page 1: multimodal sidecar vision: HTTP 402",
    "dial tcp: connection refused",
])
def test_a_reader_that_fails_writes_no_reason(tmp_path, reader, stderr):
    reader.answer(exit_code="1", stderr=stderr)
    with pytest.raises(RuntimeError):
        read(pdf(tmp_path / "scan.pdf", text=""))


def test_a_reader_that_hangs_writes_no_reason(tmp_path, reader, monkeypatch):
    real = subprocess.run

    def hang(args, *rest, **kwargs):
        if args[0] == "aura-media-index":
            raise subprocess.TimeoutExpired(args, kwargs["timeout"])
        return real(args, *rest, **kwargs)

    monkeypatch.setattr(subprocess, "run", hang)
    with pytest.raises(RuntimeError):
        read(pdf(tmp_path / "scan.pdf", text=""))


def test_no_route_to_a_reader_is_not_a_reason(tmp_path, reader):
    reader.answer(exit_code="3", stderr="no configured route accepts images")
    extracted = read(pdf(tmp_path / "scan.pdf", text=""))
    assert (extracted.unreadable, extracted.text) == ("", "")


def test_a_pdf_with_only_an_owners_password_is_read(tmp_path, reader):
    extracted = read(pdf(tmp_path / "a.pdf", owner_password="y"))
    assert extracted.unreadable == "" and TEXT in extracted.text
    assert reader.calls() == []


def test_a_web_page_under_a_pdf_name_is_read(tmp_path, reader):
    page = tmp_path / "scaduto.pdf"
    page.write_bytes(b"<html><body>Accesso scaduto</body></html>")
    extracted = read(page)
    assert extracted.unreadable == "" and "Accesso scaduto" in extracted.text
    assert reader.calls() == []


def test_an_old_word_file_under_a_new_name_is_read(tmp_path, reader):
    """An OLE container that is not encrypted."""
    renamed = tmp_path / "vecchio.docx"
    shutil.copy(office(tmp_path, "doc"), renamed)
    extracted = read(renamed)
    assert extracted.unreadable == "" and TEXT in extracted.text


def test_a_whole_office_file_is_not_broken(tmp_path, reader):
    whole = office(tmp_path, "docx")
    assert zipfile.is_zipfile(whole)
    assert read(whole).unreadable == ""


@pytest.mark.parametrize("suffix", ["doc", "xls"])
def test_a_converter_that_fails_on_a_good_file_writes_no_reason(tmp_path, suffix, reader, monkeypatch):
    good = office(tmp_path, suffix)
    real = subprocess.run

    def nothing(args, *rest, **kwargs):
        if args[0] == "soffice":
            return subprocess.CompletedProcess(args, 0, b"", b"Error: source file could not be loaded")
        return real(args, *rest, **kwargs)

    monkeypatch.setattr(subprocess, "run", nothing)
    with pytest.raises(RuntimeError):
        read(good)
