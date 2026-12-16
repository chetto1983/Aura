"""The bucket as a CocoIndex LiveMapView: a rare full pass, and between passes the changes Aura recorded.

amazon_s3 has no live mode, so the walker alone can only be re-listed, and at 160,000 objects
a re-list every minute pinned the ingest and ArcadeDB (spec
2026-12-16-ingest-live-changes-design.md). This view takes the shape of the connector kit's
oci_object_storage live view: the walker's listing is the scan, and watch() runs one full pass,
marks the map ready, then applies each recorded change with subscriber.update or .delete, keyed
exactly as the walker keys the object.

The cursor lives in memory. It is read before the first pass, so a change made during the pass
is applied again after it, which the memo makes harmless; a restart runs the pass again, which
covers whatever changed while the ingest was down.
"""

from __future__ import annotations

import sys
import time
from collections.abc import AsyncIterator, Awaitable, Callable
from typing import Any

from cocoindex.connectorkits import SingleWatcherGuard

from ingest.changes import Change, ChangeRows

# The longest a change waits when its notification is lost.
_POLL_S = 30.0
_BATCH = 500


class ChangeFeed:
    def __init__(
        self,
        walker: Any,
        rows: ChangeRows,
        head_file: Callable[[str], Awaitable[Any | None]],
        included_key: Callable[[str], str | None],
        full_pass_s: float,
        after_full_pass: Callable[[], Awaitable[None]],
        clock: Callable[[], float] = time.monotonic,
    ) -> None:
        self._walker = walker
        self._rows = rows
        self._head_file = head_file
        self._included_key = included_key
        self._full_pass_s = full_pass_s
        self._after_full_pass = after_full_pass
        self._clock = clock
        self._guard = SingleWatcherGuard("ingest change feed")
        self._cursor = 0
        self._next_pass = 0.0

    def __aiter__(self) -> AsyncIterator[tuple[str, Any]]:
        return self._walker.items()

    async def watch(self, subscriber: Any) -> None:
        # In catch-up mode mark_ready never returns: the task is cancelled there, so the
        # connections close in this finally whichever way watch ends.
        with self._guard:
            try:
                await self._watch(subscriber)
            finally:
                await self._rows.close()

    async def _watch(self, subscriber: Any) -> None:
        self._cursor = await self._first_cursor()
        await self._full_pass(subscriber)
        await subscriber.mark_ready()
        while True:
            try:
                await self._apply_recorded(subscriber)
            except Exception as exc:  # the rows stay after the cursor and are read again
                self._log("changes not applied", exc)
            if self._clock() >= self._next_pass:
                await self._full_pass(subscriber)
            await self._rows.wait(max(0.0, min(_POLL_S, self._next_pass - self._clock())))

    async def _first_cursor(self) -> int:
        try:
            return await self._rows.max_seq()
        except Exception as exc:  # every change still recorded is applied after the pass instead
            self._log("change cursor not read, replaying from the start", exc)
            return 0

    async def _full_pass(self, subscriber: Any) -> None:
        await subscriber.update_all()
        self._next_pass = self._clock() + self._full_pass_s
        try:
            await self._after_full_pass()
        except Exception as exc:  # the next pass runs it again
            self._log("after the full pass", exc)

    async def _apply_recorded(self, subscriber: Any) -> None:
        applied = 0
        while True:
            batch = await self._rows.after(self._cursor, _BATCH)
            for change in batch:
                applied += await self._apply(subscriber, change)
                self._cursor = change.seq
            if len(batch) < _BATCH:
                break
        if applied:
            print(f"[changes] {self._rows.identity_id}: {applied} applied", flush=True)

    async def _apply(self, subscriber: Any, change: Change) -> bool:
        key = self._included_key(change.key)
        if key is None:
            return False
        file = await self._head_file(change.key) if change.op == "put" else None
        handle = await (subscriber.update(key, file) if file is not None else subscriber.delete(key))
        await handle.ready()
        return True

    def _log(self, what: str, exc: Exception) -> None:
        # The type, not the message: a botocore or path error carries the object key.
        print(f"[changes] {self._rows.identity_id}: {what}: {type(exc).__name__}",
              file=sys.stderr, flush=True)
