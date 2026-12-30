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

import cocoindex as coco

# A note nobody has written for longer than the longest wait (scanLastWait, 30 days) is of a file
# that has gone.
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


def forget(errors: int) -> None:
    """Remove the notes that serve no more, after a full pass: they hold what the pages say.

    A scan handed over whole is in CocoIndex's memo once its file's component has finished, so its
    note goes only when no file of the pass failed. A failure is printed: a note left behind costs
    nothing and is met again at the next pass.
    """
    directory = _dir()
    if directory is None or not directory.is_dir():
        return
    for path in directory.iterdir():
        try:
            if time.time() - path.stat().st_mtime > _FORGET_AFTER_SEC or (errors == 0 and _done(path)):
                path.unlink()
        except (OSError, ValueError) as exc:
            print(f"[scans] {path.name} not removed: {type(exc).__name__}", file=sys.stderr, flush=True)


def _done(path: pathlib.Path) -> bool:
    note = json.loads(path.read_text()) if path.suffix == ".json" else None
    return isinstance(note, dict) and bool(note.get("done"))
