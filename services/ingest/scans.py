"""What the reader of scans remembers between passes, and when a scan it left alone is asked again.

A scan is read one billed call per page, and one page that never answers used to fail the whole
file, so every full pass paid for the pages before it again. aura-media-index keeps a note per scan
(cmd/aura-media-index/scan_note.go): the pages it has, the passes that failed, and, once those are
enough, when to ask again. The notes are beside CocoIndex's state, named after the scan's content.
"""

import json
import os
import pathlib
import sys
import time
from collections.abc import Callable

import cocoindex as coco

# A note nobody has written for longer than the longest wait (scanLastWait, 30 days) is of a file
# that has gone, whatever the passes say.
_FORGET_AFTER_SEC = 45 * 24 * 3600


def _dir() -> pathlib.Path | None:
    state = os.environ.get("COCOINDEX_DB", "").strip()
    return pathlib.Path(state).parent / "scans" if state else None


def note_for(content_sha256: str) -> pathlib.Path | None:
    """The scan's note, or None outside the supervisor, where nothing is remembered."""
    directory = _dir()
    return directory / f"{content_sha256}.json" if directory else None


def _still_left_alone(_note: str, retry_at: int) -> coco.MemoStateOutcome:
    return coco.MemoStateOutcome(state=retry_at, memo_valid=time.time() < retry_at)


# A file's memo holds until the file changes, so a scan written down with pages missing would never
# be asked again. This makes the entries of that one file, and of no other, end with the wait: the
# next full pass reads it anew. An entry whose kind is gone or changed is read anew too.
_LEFT_ALONE = coco.DataDep("aura.scan_left_alone", validate=_still_left_alone)


def ask_again_later(note: pathlib.Path) -> None:
    """Make the calling file's record last only until the time in the scan's note."""
    coco.use_data_dep(_LEFT_ALONE, key=str(note), state=int(json.loads(note.read_text())["retry_at"]))


def left_alone(note: pathlib.Path | None) -> bool:
    """Whether the scan was handed over with pages missing, to be asked for again."""
    try:
        kept = _read(note) if note else {}
    except (OSError, ValueError):
        return False
    return bool(kept.get("retry_at")) and not kept.get("done")


def forget(clean: bool, indexed: Callable[[set[str]], set[str]]) -> None:
    """Remove the notes that serve no more, after a full pass: they hold what the pages say.

    After a clean pass, with no file failed and none missing, every file has its row and is in
    CocoIndex's memo. A scan handed over whole needs its note no longer, and one whose content is
    not among those indexed() finds has gone, to the Trash or for good. A failure is printed: a note
    left behind costs nothing and is met again at the next pass.
    """
    directory = _dir()
    paths = list(directory.iterdir()) if directory and directory.is_dir() else []
    live = None
    if clean and paths:
        try:
            live = indexed({_content(path) for path in paths})
        except Exception as exc:  # the pass is over and good: notes that stay do not make it fail
            print(f"[scans] the index was not asked for the scans: {exc}", file=sys.stderr, flush=True)
    for path in paths:
        try:
            old = time.time() - path.stat().st_mtime > _FORGET_AFTER_SEC
            if old or (live is not None and (_content(path) not in live or _done(path))):
                path.unlink()
        except (OSError, ValueError) as exc:
            print(f"[scans] {path.name} not removed: {type(exc).__name__}", file=sys.stderr, flush=True)


def _content(path: pathlib.Path) -> str:
    """The hash a note, or a draft of one, is named after."""
    return path.name.partition(".")[0]


def _read(path: pathlib.Path) -> dict:
    note = json.loads(path.read_text())
    return note if isinstance(note, dict) else {}


def _done(path: pathlib.Path) -> bool:
    return path.suffix == ".json" and bool(_read(path).get("done"))
