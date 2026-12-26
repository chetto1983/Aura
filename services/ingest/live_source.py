"""The bucket as a CocoIndex LiveMapView: a rare full pass, and between passes the changes Aura recorded.

amazon_s3 has no live mode, so the walker alone can only be re-listed, and on a bucket of
20,000 objects a re-list every minute pinned the ingest and ArcadeDB (spec
2026-12-16-ingest-live-changes-design.md). This view takes the shape of the connector kit's
oci_object_storage live view: the walker's listing is the scan, and watch() runs one full pass,
marks the map ready, then applies each recorded change with subscriber.update or .delete, keyed
exactly as the walker keys the object.

The cursor lives in memory. It is read before each full pass and moved to that value once the
pass completes: a change made during the pass is applied again after it, which the memo makes
harmless; the pass covers everything up to the cursor, so a row that cannot be applied stops
blocking the rows behind it at the next pass; a restart runs the pass again, which covers
whatever changed while the ingest was down.

A changes run (AURA_INGEST_RUN=changes) is the supervisor's short run: it applies the rows in
(after, until] the way the live loop does, waits for every one, and lists nothing. The
supervisor sends one only after a clean full pass, which covered every row up to `after`.
"""

from __future__ import annotations

import asyncio
import dataclasses
import functools
import sys
import time
from collections.abc import AsyncIterator, Awaitable, Callable, Mapping
from typing import Any

from cocoindex.connectorkits import SingleWatcherGuard

from ingest.changes import Change, ChangeRows

# The longest a change waits when its notification is lost.
_POLL_S = 30.0
_BATCH = 500
# Changes dispatched whose processing has not finished, as localfs's _MAX_APPLYING bounds them.
_MAX_PENDING = 1024
# Failed tries of one key, the first dispatch included, after which the per-poll retry stops
# and the key waits for the next full pass.
_MAX_TRIES = 4
# Below this a pass would follow the last one at once: the interval is refused, not clamped.
MIN_FULL_PASS_S = 60.0


@dataclasses.dataclass(slots=True)
class ChangesRun:
    """The rows one changes run applies, (after, until], and how many it dispatched."""

    after: int
    until: int
    applied: int = 0


def changes_run(environ: Mapping[str, str], live: bool) -> ChangesRun | None:
    """AURA_INGEST_RUN: a full pass when unset, empty or "full"; "changes" applies the rows in
    (AURA_INGEST_CHANGES_AFTER, AURA_INGEST_CHANGES_UNTIL] and nothing else."""
    kind = environ.get("AURA_INGEST_RUN", "").strip()
    if kind in ("", "full"):
        return None
    if kind != "changes":
        raise RuntimeError(f"AURA_INGEST_RUN must be full or changes: {kind!r}")
    if live:
        raise RuntimeError("AURA_INGEST_RUN=changes is a one-shot run: AURA_INGEST_LIVE must be false")
    try:
        after = int(environ.get("AURA_INGEST_CHANGES_AFTER", ""))
        until = int(environ.get("AURA_INGEST_CHANGES_UNTIL", ""))
    except ValueError:
        after = until = -1
    if not 0 <= after < until:
        raise RuntimeError("a changes run needs 0 <= AURA_INGEST_CHANGES_AFTER < AURA_INGEST_CHANGES_UNTIL")
    return ChangesRun(after, until)


def full_pass_seconds(raw: str | None) -> float:
    """AURA_INGEST_FULL_PASS_SEC: seconds between full passes, 1800 when unset or empty."""
    if raw is None or not raw.strip():
        return 1800.0
    try:
        seconds = float(raw)
    except ValueError:
        seconds = float("nan")
    if not seconds >= MIN_FULL_PASS_S or seconds == float("inf"):
        raise RuntimeError(
            f"AURA_INGEST_FULL_PASS_SEC must be a number of seconds, at least {MIN_FULL_PASS_S:g}")
    return seconds


class ChangeFeed:
    def __init__(
        self,
        walker: Any,
        rows: ChangeRows,
        head_file: Callable[[str, str], Awaitable[Any | None]],
        included_key: Callable[[str], str | None],
        full_pass_s: float,
        after_full_pass: Callable[[], Awaitable[None]],
        *,
        live: bool,
        changes: ChangesRun | None = None,
        clock: Callable[[], float] = time.monotonic,
    ) -> None:
        self._walker = walker
        self._rows = rows
        self._head_file = head_file
        self._included_key = included_key
        self._full_pass_s = full_pass_s
        self._after_full_pass = after_full_pass
        self._live = live
        self._changes = changes
        self._clock = clock
        self._guard = SingleWatcherGuard("ingest change feed")
        self._cursor = 0
        self._next_pass = 0.0
        self._pending: set[asyncio.Task[None]] = set()
        # Keys whose change was dispatched and failed in processing: tried again at the next poll,
        # until _MAX_TRIES failures; the full pass clears both.
        self._failed: set[str] = set()
        self._failures: dict[str, int] = {}
        self._failing: type[Exception] | None = None

    def __aiter__(self) -> AsyncIterator[tuple[str, Any]]:
        return self._walker.items()

    async def watch(self, subscriber: Any) -> None:
        # In catch-up mode mark_ready never returns: the task is cancelled there, so the
        # connections close in this finally whichever way watch ends.
        with self._guard:
            try:
                await self._watch(subscriber)
            finally:
                for task in self._pending:
                    task.cancel()
                self._pending.clear()
                self._failed.clear()
                self._failures.clear()
                await self._rows.close()

    async def _watch(self, subscriber: Any) -> None:
        if self._changes is not None:
            await self._apply_range(subscriber, self._changes)
            await subscriber.mark_ready()
            return
        if not self._live:
            await subscriber.update_all()
            await subscriber.mark_ready()
            return
        await self._full_pass(subscriber)
        await subscriber.mark_ready()
        while True:
            try:
                await self._apply_recorded(subscriber)
                self._failing = None
            except Exception as exc:  # the rows stay after the cursor and are read again
                # Once per kind of failure: a database without the table fails every poll.
                if type(exc) is not self._failing:
                    self._log("changes not applied", exc)
                self._failing = type(exc)
            if self._clock() >= self._next_pass:
                await self._full_pass(subscriber)
            await self._rows.wait(max(0.0, min(_POLL_S, self._next_pass - self._clock())))

    async def _covered_seq(self) -> int:
        try:
            return await self._rows.max_seq()
        except Exception as exc:  # the cursor stays where it is: the rows are applied after the pass
            self._log("change cursor not read, replaying from the cursor", exc)
            return 0

    async def _full_pass(self, subscriber: Any) -> None:
        covered = await self._covered_seq()
        await subscriber.update_all()
        # Reached only when the pass completed: one that raised moves nothing.
        self._cursor = max(self._cursor, covered)
        self._failed.clear()
        self._failures.clear()
        self._next_pass = self._clock() + self._full_pass_s
        try:
            await self._after_full_pass()
        except Exception as exc:  # the next pass runs it again
            self._log("after the full pass", exc)

    async def _retry_failed(self, subscriber: Any) -> int:
        """Dispatch again each key whose last change failed in processing, as the object is now.

        One try per poll, and _MAX_TRIES failures end it until the next full pass, so a key that
        always fails never spins and never runs an extraction for ever. It is dispatched as a
        put: no object means a delete, and an object put back since is indexed instead of
        deleted again.
        """
        retried = 0
        for key in sorted(self._failed):
            self._failed.discard(key)  # put back by _processed if this try fails too
            if self._failures.get(key, 0) >= _MAX_TRIES:
                continue
            try:
                retried += await self._apply(subscriber, Change(seq=self._cursor, op="put", key=key))
            except Exception:
                self._failures[key] = self._failures.get(key, 0) + 1
                self._failed.add(key)
                raise
        return retried

    async def _apply_recorded(self, subscriber: Any) -> None:
        applied = await self._retry_failed(subscriber)
        while True:
            batch = await self._rows.after(self._cursor, _BATCH)
            for change in batch:
                applied += await self._apply(subscriber, change)
                self._cursor = change.seq
            if len(batch) < _BATCH:
                break
        if applied:
            print(f"[changes] {self._rows.identity_id}: {applied} applied", flush=True)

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
        task.add_done_callback(functools.partial(self._processed, change.key))
        return True

    def _processed(self, key: str, task: asyncio.Task[None]) -> None:
        self._pending.discard(task)
        if task.cancelled():
            return
        if task.exception() is None:
            self._failures.pop(key, None)
        else:
            # The memo keeps no result for a failed file; the next poll tries it again.
            self._failed.add(key)
            self._failures[key] = self._failures.get(key, 0) + 1
            self._log("change not processed", task.exception())

    def _log(self, what: str, exc: BaseException) -> None:
        # The type, not the message: a botocore or path error carries the object key.
        print(f"[changes] {self._rows.identity_id}: {what}: {type(exc).__name__}",
              file=sys.stderr, flush=True)
