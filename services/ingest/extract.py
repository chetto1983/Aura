"""Text extraction, and the door for the formats Aura could not open at all.

iscc-tika (Apache Tika via a GraalVM native image) is the extractor: measured on a
real corpus it handled 15 formats of 16 with zero failures, 18x faster than Docling
on the same PDF. It is the maintained fork of extractous, which has not been pushed
since 2024-12-21. NEVER import both in one process -- two native images collide with
NoSuchMethodError ... TesseractOCRConfig.setSkipOcr (scripts/ingest_image_contract_test.sh
asserts extractous stays out of sys.modules for this reason).

LibreOffice is here for a narrower reason: internal/documents/filecard/build.go routes
only .xlsx and .xlsm, so an ordinary 2010 .xls has no way into Aura's ETL path at all.
`soffice --convert-to` preserves what filecard needs -- banner rows, the real header
below them, and numeric cells that stay numeric.

Source files and .txt bypass both (prd.md §11, 2026-10-16): Tika routes on sniffed content,
so a .tsx holding markup lost its code to the HTML parser and a Go test opening with a %PDF
literal failed in the PDF parser. They are plain text, and _read_text reads them as such.

A file that cannot be read says why: prepared() and media.index_text answer Unreadable for it,
and its record carries the reason. A fault of a service is never one: it raises and is retried.
"""

import codecs
import contextlib
import hashlib
import pathlib
import subprocess
import tempfile
import zipfile

from iscc_tika import Extractor

from ingest.source_extensions import source_extensions

# Everything LibreOffice can turn into the OOXML that BOTH consumers understand.
#
# It started as the three legacy Microsoft formats, for extraction only. The ODF family
# and .rtf are here now because of what a card looked like without them: MEASURED
# 2026-08-08 across the fixture set, .doc/.xls/.ppt/.odt/.ods/.odp/.rtf each produced
# "sample.ods -- file, 12 KB" and nothing else, because filecard routes .xlsx/.docx/.pptx
# and falls through to a bare size for anything else. Converting first means one
# spreadsheet gets the same card whether it arrived as .xlsx, .xls or .ods.
_LEGACY = {
    ".doc": "docx", ".xls": "xlsx", ".ppt": "pptx",
    ".odt": "docx", ".ods": "xlsx", ".odp": "pptx",
    ".rtf": "docx",
}

# This is a builder returning a NEW extractor, not a mutating setter:
# https://github.com/iscc/iscc-tika#python. Discarding it truncated the
# 1,133-page ArcadeDB manual to 500,000 of its 1,944,898 characters.
_extractor = Extractor().set_extract_string_max_length(50_000_000)


# The formats the extractor is PROVEN on, from the measured matrix in this module's
# docstring plus everything LibreOffice normalises into them.
#
# Routing on this set is the whole fix for a live failure: Tika raises on a format it
# cannot parse -- `.png` gives "image/png parse error" -- and the raise killed the whole
# CocoIndex component, so ONE holiday photo in a bucket stopped that file being indexed at
# all. Deciding before the call, rather than catching after it, is the same shape the
# library's own image example uses (a path matcher choosing the processor per file type),
# and it keeps a genuine I/O failure loud instead of swallowing it in a bare except.
#
# A file outside this set is NOT skipped: it still gets a row, so it is searchable by name
# and openable. That is Aura's own rule, already stated where the card is decoded -- "a
# document that cannot be described still exists, is still searchable by name, and can
# still be opened" -- and it is why a photo belongs in the index with no text rather than
# outside it.
_TEXTUAL = {
    ".pdf", ".docx", ".xlsx", ".xlsm", ".pptx", ".txt", ".md", ".markdown",
    ".csv", ".tsv", ".json", ".xml", ".html", ".htm", ".epub", ".rst",
} | set(_LEGACY)

class Unreadable(str):
    """Why a file cannot be read: "password", "empty", "broken", "no_text", "too_long" or "later",
    for a scan that is asked for again by itself (scans.py).

    It stands where the file's text, or the path to read, would: an empty string to all but
    whoever asks for the reason.
    """

    reason: str

    def __new__(cls, reason: str):
        found = super().__new__(cls, "")
        found.reason = reason
        return found


# The formats that are a zip when they open at all. A password wraps an OOXML file in an OLE
# container instead, as an encrypted stream of this name; an OLE file without one is an old
# Office file under a new name, and Tika reads it.
_ZIPPED = {".docx", ".xlsx", ".xlsm", ".pptx", ".odt", ".ods", ".odp", ".epub"}
_ZIP_MAGIC = b"PK\x03\x04"
_OLE_MAGIC = b"\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"
_ENCRYPTED_STREAM = "EncryptedPackage".encode("utf-16-le")


def is_parse_error(error: TypeError) -> bool:
    """iscc-tika 0.6.0 raises TypeError("ParseError ...") for a file its parser cannot read."""
    return "ParseError" in str(error)


def _head(path: str) -> bytes:
    with open(path, "rb") as file:
        return file.read(len(_OLE_MAGIC))


def _unopenable(path: str) -> str:
    """Why nothing can open the file, as far as its bytes say by themselves; "" when they do not."""
    file = pathlib.Path(path)
    if file.stat().st_size == 0:
        return "empty"
    if file.suffix.lower() not in _ZIPPED:
        return ""
    head = _head(path)
    if head.startswith(_ZIP_MAGIC) and not zipfile.is_zipfile(path):
        return "broken"
    if head == _OLE_MAGIC and _ENCRYPTED_STREAM in file.read_bytes():
        return "password"
    return ""


def _why_not_loaded(path: str) -> str:
    """Why LibreOffice could not load a file, on Tika's word too; "" when Tika reads it.

    LibreOffice says the same of a locked file and of a cut one. Tika fails on the cut one and
    answers nothing for the locked one: an OLE file, or an OpenDocument one that names its
    encryption in its manifest.
    """
    try:
        text, _ = _extractor.extract_file_to_string(path)
    except TypeError as error:
        if not is_parse_error(error):
            raise
        return "broken"
    if text.strip():
        return ""
    if _head(path) == _OLE_MAGIC:
        return "password"
    if zipfile.is_zipfile(path):
        with zipfile.ZipFile(path) as archive:
            if b"encryption-data" in archive.read("META-INF/manifest.xml"):
                return "password"
    return ""


class _NotLoaded(RuntimeError):
    """LibreOffice said the source file could not be loaded."""


def _plain_text(suffix: str) -> bool:
    return suffix == ".txt" or suffix in source_extensions()


def needs_normalisation(path: str) -> bool:
    return pathlib.Path(path).suffix.lower() in _LEGACY


def extractable(path: str) -> bool:
    """Whether this file has text to read at all. See _TEXTUAL and _plain_text."""
    suffix = pathlib.Path(path).suffix.lower()
    return suffix in _TEXTUAL or _plain_text(suffix)


def _read_text(path: str) -> str:
    """A plain-text file's text, or "" when its bytes are not text whatever its name says.

    A NUL byte outside UTF-16 marks a binary -- a .db is a Siemens data block source and far
    more often SQLite -- and "" keeps such a file's row by name, like any file without text.
    cp1252 follows UTF-8 because STEP 7 exports and older Windows sources often carry it.
    """
    data = pathlib.Path(path).read_bytes()
    if data.startswith((codecs.BOM_UTF16_LE, codecs.BOM_UTF16_BE)):
        encodings = ("utf-16",)
    elif b"\x00" in data:
        return ""
    else:
        encodings = ("utf-8-sig", "cp1252")
    for encoding in encodings:
        try:
            return data.decode(encoding)
        except UnicodeDecodeError:
            continue
    return ""


def normalise(path: str, outdir: str) -> str:
    """Convert a legacy Office file to its OOXML equivalent. Returns the new path."""
    target = _LEGACY[pathlib.Path(path).suffix.lower()]
    done = subprocess.run(
        ["soffice", "--headless", "--convert-to", target, "--outdir", outdir, path],
        check=True, capture_output=True, timeout=300,
    )
    out = pathlib.Path(outdir) / (pathlib.Path(path).stem + "." + target)
    if not out.exists():
        # It exits 0 for this too (LibreOffice 7.4, measured 2026-12-30).
        failure = _NotLoaded if b"source file could not be loaded" in done.stderr else RuntimeError
        raise failure(f"soffice produced no {target} for {path}")
    return str(out)


@contextlib.contextmanager
def prepared(path: str):
    """Yield the path every consumer should read: OOXML, converting once if needed.

    Both consumers want the same converted file -- the extractor for its text and
    aura-filecard for its card -- and converting twice would mean running LibreOffice
    twice on the same bytes for one document. Yielding the path instead of hiding the
    conversion inside extract_text is what lets the card share it.

    A file that cannot be opened yields Unreadable instead of a path.
    """
    if reason := _unopenable(path):
        yield Unreadable(reason)
        return
    if not needs_normalisation(path):
        yield path
        return
    with tempfile.TemporaryDirectory() as tmp:
        try:
            ready = normalise(path, tmp)
        except _NotLoaded:
            if not (reason := _why_not_loaded(path)):
                raise
            ready = Unreadable(reason)
        yield ready


def extract_text(path: str) -> str:
    """Extract plain text: plain-text files as they are, documents through Tika."""
    if _plain_text(pathlib.Path(path).suffix.lower()):
        return _read_text(path)
    with prepared(path) as ready:
        text, metadata = _extractor.extract_file_to_string(ready)
        if "true" in metadata.get("X-TIKA:EXCEPTION:write_limit_reached", []):
            raise RuntimeError(f"document text extraction truncated at its write limit: {path}")
        return text


def text_fingerprint(text: str) -> str:
    """The extracted text's hash, and EMPTY when there is no text.

    Hashing nothing is not evidence that two files say the same thing, and every file
    routed away from text extraction has none: a spreadsheet is answered from its card, its
    rows and the file itself, so media.index_text returns "" for all of them. Hashed anyway,
    all of them carry sha256("") = e3b0c442... -- measured 2026-09-09 on the live corpus,
    four unrelated .xlsx did -- and retrieval, which collapses documents that share this
    hash, would have shown one spreadsheet in place of every other.
    """
    if not text:
        return ""
    return hashlib.sha256(text.encode("utf-8")).hexdigest()
