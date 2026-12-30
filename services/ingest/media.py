import hashlib
import os
import pathlib
import subprocess

import cocoindex as coco

from ingest import extract, scans

_IMAGE_EXTENSIONS = frozenset({".gif", ".jpeg", ".jpg", ".png", ".webp"})
_AUDIO_EXTENSIONS = frozenset({".aac", ".flac", ".m4a", ".mp3", ".oga", ".ogg", ".opus", ".wav"})
# The formats internal/assets calls video (limits.go videoExts), indexed by metadata only
# (operator, 2026-09-24; PRD media paragraph): on the lab VM seven 3-minute videos failed
# speech-to-text every cycle and kept aura-stt saturated, holding the documents family
# out of the new embedding space.
_VIDEO_EXTENSIONS = frozenset({".mp4", ".webm"})
_PDF_EXTENSION = ".pdf"

# The bridge's own exit code for "no configured route accepts images" (see
# cmd/aura-media-index exitNoVisionRoute). Distinct from any other failure on purpose.
_EXIT_NO_VISION_ROUTE = 3
# exitCannotOpen: poppler cannot open the PDF, for its password or for its damage.
_EXIT_CANNOT_OPEN = 4
# exitTooLong: a scan with more pages than are read.
_EXIT_TOO_LONG = 5
# exitLeftAlone: some pages of the scan gave no answer over several passes; stdout is the others.
_EXIT_LEFT_ALONE = 6

_BINARY = "aura-media-index"

# cmd/aura-media-index maxScannedPDFPages: a scan is read one page per vision call, and the
# renderer probes one page past the cap.
_SCANNED_PDF_PAGE_LIMIT = 20


def kind(file_name: str) -> str | None:
    suffix = pathlib.PurePath(file_name).suffix.lower()
    if suffix in _IMAGE_EXTENSIONS:
        return "image"
    if suffix in _AUDIO_EXTENSIONS:
        return "audio"
    if suffix in _VIDEO_EXTENSIONS:
        return "video"
    return None


class NoVisionRoute(RuntimeError):
    """No configured route can read an image, which is a fact about the configuration.

    Separate from every other failure because the answers differ: this one degrades the
    file to card-only, an unreachable endpoint keeps raising so the next cycle retries it.
    Degrading on an outage would let CocoIndex memoize a blank answer and the image would
    never be read again after the endpoint came back.
    """


class CannotOpen(RuntimeError):
    """The file itself cannot be opened; the message is poppler's own."""


class TooLong(RuntimeError):
    """The scan has more pages than the reader reads."""


class LeftAlone(RuntimeError):
    """Some pages of the scan could not be read, and are not asked for again for a while."""

    def __init__(self, text: str):
        super().__init__("some pages of the scan could not be read")
        self.text = text


def _run(args: list[str], timeout: float) -> str:
    try:
        done = subprocess.run(
            [_BINARY, *args], check=False, capture_output=True, timeout=timeout,
        )
    except (OSError, subprocess.SubprocessError) as exc:
        raise RuntimeError(f"media indexer could not run: {exc}") from exc
    text = done.stdout.decode("utf-8", "replace").strip()
    if done.returncode != 0:
        detail = done.stderr.decode("utf-8", "replace").strip()
        if done.returncode == _EXIT_NO_VISION_ROUTE:
            raise NoVisionRoute(detail or "no configured route accepts images")
        if done.returncode == _EXIT_CANNOT_OPEN:
            raise CannotOpen(detail)
        if done.returncode == _EXIT_TOO_LONG:
            raise TooLong(detail)
        if done.returncode == _EXIT_LEFT_ALONE:
            raise LeftAlone(text)
        raise RuntimeError(
            f"media indexer exited {done.returncode}" + (f": {detail}" if detail else "")
        )
    return text


def derive(path: str, file_name: str, media_kind: str) -> str:
    """Describe an image, transcribe a recording, or OCR an image-only PDF ("pdf").

    A scan's budget is a call per page: on the image budget a long scan was killed every
    cycle, and every cycle read its first pages again on the owner's plan. Each call stays
    bounded by MULTIMODAL_TIMEOUT_SEC in the indexer itself. A scan stopped by its budget all the
    same goes on from the pages in its note at the next pass.
    """
    request_timeout = max(1, int(os.environ.get("MULTIMODAL_TIMEOUT_SEC", "120")))
    calls = _SCANNED_PDF_PAGE_LIMIT + 1 if media_kind == "pdf" else 3
    note = scans.note_for(_content_sha256(path)) if media_kind == "pdf" else None
    try:
        return _run(
            ["-kind", media_kind, "-name", file_name, *(["-note", str(note)] if note else []), path],
            timeout=(calls * request_timeout) + 30,
        )
    except LeftAlone as left:
        scans.ask_again_later(note)
        return left.text


# A spreadsheet is queried, not read as text. The product contract already says an aggregate
# cannot come from a few passages and points at document_open for counts, sums, groupings and
# cross-column filters, so chunking its extracted text produces passages nothing should ever
# answer from.
#
# Measured 2026-09-09 on eight Italian reference tables (comuni, CAP, province, nazioni):
# 3.4M characters became 981 passages -- more than the entire live corpus -- and the Caraglio
# row landed in a 2,114-character chunk beside fourteen unrelated municipalities from
# Calabria to Piemonte, with no header to say which column a value was, then collapsed into
# ONE vector whose meaning is their average.
#
# A workbook's passages are its rows instead, and they do not come from here: aura-filecard
# hands them over with the card, each under its sheet's headers, and rows.py groups them (spec
# 2026-10-17; prd.md §11). This path keeps returning "" for every spreadsheet.
#
# Legacy .xls/.ods arrive here already normalised to .xlsx; the originals are listed anyway
# so the routing does not depend on normalisation having run.
_SPREADSHEET_TYPES = {
    "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
    "application/vnd.ms-excel",
    "application/vnd.ms-excel.sheet.macroenabled.12",
    "application/vnd.oasis.opendocument.spreadsheet",
}
# The extension is the FALLBACK, not the rule: Garage answers the content type on the same
# HEAD the sweep already makes, so a file whose name lies is still routed correctly. An
# object stored without one degrades to octet-stream, and then the suffix is all there is.
_SPREADSHEET_EXTENSIONS = {".xlsx", ".xlsm", ".xls", ".ods"}


def _is_spreadsheet(path: str, content_type: str | None) -> bool:
    if content_type:
        normalised = content_type.split(";")[0].strip().lower()
        if normalised in _SPREADSHEET_TYPES:
            return True
        if normalised not in {"", "application/octet-stream", "binary/octet-stream"}:
            return False
    return pathlib.PurePath(path).suffix.lower() in _SPREADSHEET_EXTENSIONS


def index_text(path: str, file_name: str, content_type: str | None = None) -> str:
    """Text for the index, degrading to "" when nothing in this deployment can read it.

    Returning "" still indexes the file: it keeps its card, its name and its row, so it
    stays findable and the operator can see it exists. Raising here would fail the whole
    component and the file would have no row at all -- which is how two PNGs sat
    unindexed through 470 retries while their OCR sidecar was deliberately switched off.

    A file that cannot be read answers extract.Unreadable, in place of the path that
    extract.prepared yields or in place of the text.
    """
    if isinstance(path, extract.Unreadable):
        return path
    if _is_spreadsheet(path, content_type):
        return ""
    try:
        if extract.extractable(path):
            return _document_text(path, file_name)
        media_kind = kind(file_name or path)
        if media_kind in ("image", "audio"):
            return extract_media(path, file_name, media_kind)
        return ""
    except NoVisionRoute:
        return ""


def _document_text(path: str, file_name: str) -> str:
    """A document's text. LibreChat gives configured OCR precedence over its document parser;
    Hermes extracts text first and hands image-only pages to vision. Aura takes the narrow latter
    boundary: digital PDFs stay on the fast local parser, while a PDF with no text layer, or one
    the parser cannot read, uses the already-selected, DB-overlaid vision route.
    """
    is_pdf = pathlib.Path(path).suffix.lower() == _PDF_EXTENSION
    try:
        text = extract.extract_text(path)
    except TypeError as error:
        if not extract.is_parse_error(error):
            raise
        if not is_pdf:
            return extract.Unreadable("broken")
        text = ""
    if is_pdf and not text.strip():
        return _scan_text(path, file_name)
    return text


def _scan_text(path: str, file_name: str) -> str:
    """What the reader of scans finds on a PDF's pages."""
    try:
        text = extract_scanned_pdf(path, file_name)
    except CannotOpen as error:
        return extract.Unreadable("password" if "Incorrect password" in str(error) else "broken")
    except TooLong:
        return extract.Unreadable("too_long")
    if text:
        return text
    # Asked of the note, for the memo of extract_scanned_pdf keeps the text alone.
    left_alone = scans.left_alone(scans.note_for(_content_sha256(path)))
    return extract.Unreadable("later" if left_alone else "no_text")


def _content_sha256(path: str) -> str:
    with open(path, "rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()


# The billed calls are memoized on the bytes and the name, and on nothing else: a file is
# read again only when it changes (operator, prd.md §11, 2026-10-16). _extract writes the
# bytes to a random temporary file, so a memo keyed on the path missed whenever _extract ran
# again and billed every image and every scan once more; and a scan was read again on every
# change of the media route. Outside a CocoIndex component, as in the unit tests, a memo is a
# plain call.
#
# A change to the routing in index_text or kind() -- a new image extension, say -- reaches a
# stored file only when _extract's own code changes: a plain function is not part of a
# memo's key (cocoindex _compute_logic_fingerprint).
@coco.fn(memo=True, memo_key={"path": _content_sha256})
def extract_media(path: str, file_name: str, media_kind: str) -> str:
    return derive(path, file_name, media_kind)


@coco.fn(memo=True, version=1, memo_key={"path": _content_sha256})
def extract_scanned_pdf(path: str, file_name: str) -> str:
    return derive(path, file_name, "pdf")
