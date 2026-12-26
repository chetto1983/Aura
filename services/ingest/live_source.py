"""The bucket as a CocoIndex LiveMapView whose watch() either reconciles once or applies a seq range.

The view takes the shape of the connector kit's oci_object_storage live view: the walker's
listing is the scan. A full pass is the engine's update_all. A changes run
(AURA_INGEST_RUN=changes) applies the rows Aura recorded in (after, until] with
subscriber.update or .delete, keyed exactly as the walker keys the object, waits for every one,
and lists nothing (spec 2026-12-16-ingest-live-changes-design.md). The supervisor sends one only
after a clean full pass, which covered every row up to `after`. Either way mark_ready ends the run.
"""

from __future__ import annotations

import asyncio
import dataclasses
import sys
from collections.abc import AsyncIterator, Awaitable, Callable, Mapping
from typing import Any

from cocoindex.connectorkits import SingleWatcherGuard

from ingest.changes import Change, ChangeRows

_BATCH = 500
# Changes dispatched whose processing has not finished, as localfs's _MAX_APPLYING bounds them.
_MAX_PENDING = 1024


@dataclasses.dataclass(slots=True)
class ChangesRun:
    """The rows one changes run applies, (after, until], and how many it dispatched."""

    after: int
    until: int
    applied: int = 0


def changes_run(environ: Mapping[str, str]) -> ChangesRun | None:
    """AURA_INGEST_RUN: a full pass when unset, empty or "full"; "changes" applies the rows in
    (AURA_INGEST_CHANGES_AFTER, AURA_INGEST_CHANGES_UNTIL] and nothing else."""
    kind = environ.get("AURA_INGEST_RUN", "").strip()
    if kind in ("", "full"):
        return None
    if kind != "changes":
        raise RuntimeError(f"AURA_INGEST_RUN must be full or changes: {kind!r}")
    try:
        after = int(environ.get("AURA_INGEST_CHANGES_AFTER", ""))
        until = int(environ.get("AURA_INGEST_CHANGES_UNTIL", ""))
    except ValueError:
        after = until = -1
    if not 0 <= after < until:
        raise RuntimeError("a changes run needs 0 <= AURA_INGEST_CHANGES_AFTER < AURA_INGEST_CHANGES_UNTIL")
    return ChangesRun(after, until)


class ChangeFeed:
    def __init__(
        self,
        walker: Any,
        rows: ChangeRows,
        head_file: Callable[[str, str], Awaitable[Any | None]],
        included_key: Callable[[str], str | None],
        changes: ChangesRun | None = None,
    ) -> None:
        self._walker = walker
        self._rows = rows
        self._head_file = head_file
        self._included_key = included_key
        self._changes = changes
        self._guard = SingleWatcherGuard("ingest change feed")
        self._pending: set[asyncio.Task[None]] = set()

    def __aiter__(self) -> AsyncIterator[tuple[str, Any]]:
        return self._walker.items()

    async def watch(self, subscriber: Any) -> None:
        # mark_ready never returns: the task is cancelled there, so the connections close in
        # this finally whichever way watch ends.
        with self._guard:
            try:
                if self._changes is None:
                    await subscriber.update_all()
                else:
                    await self._apply_range(subscriber, self._changes)
                await subscriber.mark_ready()
            finally:
                for task in self._pending:
                    task.cancel()
                self._pending.clear()
                await self._rows.close()

    async def _apply_range(self, subscriber: Any, run: ChangesRun) -> None:
        """Dispatch every row in (run.after, run.until], then wait for all of them.

        A row that cannot be read raises, and the run fails: the supervisor sends a full pass
        next. A key changed twice is dispatched twice, and the engine keeps them in seq order.
        """
        cursor = run.after
        while True:
            page = await self._rows.after(cursor, _BATCH)
            batch = [change for change in page if change.seq <= run.until]
            for change in batch:
                run.applied += await self._apply(subscriber, change)
                cursor = change.seq
            if len(page) < _BATCH or len(batch) < len(page):
                break
        if self._pending:
            await asyncio.wait(set(self._pending))

    async def _apply(self, subscriber: Any, change: Change) -> bool:
        relative = self._included_key(change.key)
        if relative is None:
            return False
        file = await self._head_file(change.key, relative) if change.op == "put" else None
        # Dispatched, not awaited: one slow extraction must not hold every later change. The
        # engine runs one op at a time per key, the latest queued winning, so two changes to
        # one key still land in seq order (cocoindex 1.4.0, rust/core/src/engine/
        # live_component.rs, LiveComponentController::update and dispatch).
        handle = await (subscriber.update(relative, file) if file is not None else subscriber.delete(relative))
        if len(self._pending) >= _MAX_PENDING:
            await asyncio.wait(self._pending, return_when=asyncio.FIRST_COMPLETED)
        task = asyncio.ensure_future(handle.ready())
        self._pending.add(task)
        task.add_done_callback(self._processed)
        return True

    def _processed(self, task: asyncio.Task[None]) -> None:
        self._pending.discard(task)
        if task.cancelled() or task.exception() is None:
            return
        # The type, not the message: a botocore or path error carries the object key.
        print(f"[changes] {self._rows.identity_id}: change not processed: {type(task.exception()).__name__}",
              file=sys.stderr, flush=True)
