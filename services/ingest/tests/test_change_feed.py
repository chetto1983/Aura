"""The change feed: one full pass, then the changes Aura recorded, applied in seq order.

Aura appends a row to aura.object_changes for each write it makes to the bucket; the feed
applies them between rare full passes instead of re-listing 160,000 objects every minute
(spec 2026-12-16-ingest-live-changes-design.md). Every collaborator here is a fake: the
subscriber is CocoIndex's LiveMapSubscriber, the rows are changes.ChangeRows, the clock is
the feed's, and the bucket matcher is the walker's own.
"""

import asyncio
import contextlib
import datetime
import functools

import pytest
from botocore.exceptions import ClientError

from ingest import live_source, source
from ingest.changes import Change
from ingest.tests import fake_s3

FILE = object()
START = 4


class Stop(BaseException):
    """Ends the feed's endless loop from inside a fake wait, as a cancellation would."""


class Handle:
    def __init__(self, calls, key, processing):
        self.calls = calls
        self.key = key
        self.processing = processing

    async def ready(self):
        await self.processing(self.key)
        self.calls.append(("ready", self.key))


async def processed_at_once(_key):
    return None


class Subscriber:
    def __init__(self, calls, processing=processed_at_once):
        self.calls = calls
        self.processing = processing

    async def update_all(self):
        self.calls.append(("update_all",))

    async def mark_ready(self):
        self.calls.append(("mark_ready",))

    async def update(self, key, value):
        self.calls.append(("update", key, value))
        return Handle(self.calls, key, self.processing)

    async def delete(self, key):
        self.calls.append(("delete", key))
        return Handle(self.calls, key, self.processing)


class Rows:
    identity_id = "11111111-1111-1111-1111-111111111111"

    def __init__(self, calls, clock, answers, waits_before_stop, table=None, max_seqs=None):
        self.calls = calls
        self.clock = clock
        self.answers = list(answers)
        self.table = table  # every row there is: after() then answers like the database does
        self.max_seqs = list(max_seqs or [])
        self.waits: list[float] = []
        self.waits_before_stop = waits_before_stop

    async def max_seq(self):
        self.calls.append(("max_seq",))
        answer = self.max_seqs.pop(0) if self.max_seqs else START
        if isinstance(answer, Exception):
            raise answer
        return answer

    async def after(self, seq, limit=500):
        self.calls.append(("after", seq))
        if self.table is not None:
            return [change for change in self.table if change.seq > seq][:limit]
        answer = self.answers.pop(0) if self.answers else []
        if isinstance(answer, Exception):
            raise answer
        return answer

    async def wait(self, timeout_s):
        self.waits.append(timeout_s)
        self.clock.now += timeout_s
        for _ in range(3):  # the dispatched changes run, and their callbacks, while the feed waits
            await asyncio.sleep(0)
        if len(self.waits) >= self.waits_before_stop:
            raise Stop

    async def close(self):
        self.calls.append(("close",))


class Clock:
    now = 0.0

    def __call__(self):
        return self.now


def run_feed(answers, *, files=None, waits=1, full_pass_s=1800.0, head_file=None, live=True,
             processing=processed_at_once, on_end=None, table=None, max_seqs=None, changes=None):
    """Watch until the `waits`-th wait; the calls every fake saw, in order, and the rows.

    `on_end` runs once the watch has ended and the tasks it cancelled have had their turn."""
    calls: list[tuple] = []
    clock = Clock()
    rows = Rows(calls, clock, answers, waits, table, max_seqs)
    present = files or {}

    async def head(key, _relative):
        return present.get(key)

    async def after_full_pass():
        calls.append(("after_full_pass",))

    feed = live_source.ChangeFeed(
        walker=None, rows=rows, head_file=head_file or head,
        included_key=functools.partial(source.included_key, fake_s3.config()),
        full_pass_s=full_pass_s, after_full_pass=after_full_pass, live=live, changes=changes,
        clock=clock,
    )

    async def watch():
        try:
            await feed.watch(Subscriber(calls, processing))
        finally:
            if on_end is not None:
                await asyncio.sleep(0)
                on_end()

    # The real mark_ready ends a catch-up run by cancelling it; the fake one returns.
    with pytest.raises(Stop) if live and changes is None else contextlib.nullcontext():
        asyncio.run(watch())
    return calls, rows


def applied(calls):
    return [call for call in calls if call[0] in ("update", "delete")]


def test_catch_up_makes_one_pass_and_reads_no_change_rows():
    calls, _ = run_feed([[Change(5, "put", "notes/a.txt")]], live=False)

    assert calls == [("update_all",), ("mark_ready",), ("close",)]


def test_feed_takes_the_cursor_before_the_first_pass():
    calls, _ = run_feed([[]])

    assert calls == [
        ("max_seq",), ("update_all",), ("after_full_pass",), ("mark_ready",),
        ("after", START), ("close",),
    ], "a write made during the pass must be read after it, so the cursor predates the pass"


def test_put_row_updates_with_the_head_file():
    calls, _ = run_feed([[Change(5, "put", "notes/a.txt")]], files={"notes/a.txt": FILE})

    assert applied(calls) == [("update", "notes/a.txt", FILE)]


def test_delete_row_deletes():
    calls, _ = run_feed([[Change(5, "delete", "notes/a.txt")]])

    assert applied(calls) == [("delete", "notes/a.txt")]


def test_put_row_for_a_gone_object_deletes():
    # A row is written when the write succeeds; the object can be deleted before the row is read.
    calls, _ = run_feed([[Change(5, "put", "notes/a.txt")]])

    assert applied(calls) == [("delete", "notes/a.txt")]


@pytest.mark.parametrize("key", [
    "a/",
    "identity/abcd/original",
    ".aura-trash/0193/uploads/0194/[aura-misura] cambi.txt",
    "progetti/reel.aura-video.json",
])
def test_feed_skips_keys_the_walker_would_skip(key):
    calls, _ = run_feed([[Change(5, "put", key), Change(6, "delete", key)]], files={key: FILE})

    assert applied(calls) == []


def test_rows_apply_in_seq_order_and_the_cursor_advances():
    rows = [Change(5, "put", "a.txt"), Change(6, "delete", "b.txt"), Change(7, "put", "c.txt")]
    calls, _ = run_feed([rows, []], files={"a.txt": FILE, "c.txt": FILE}, waits=2)

    assert applied(calls) == [("update", "a.txt", FILE), ("delete", "b.txt"), ("update", "c.txt", FILE)]
    assert [call for call in calls if call[0] == "after"] == [("after", START), ("after", 7)]


def test_a_burst_larger_than_a_batch_is_drained_before_waiting():
    burst = [Change(START + n, "delete", f"f{n}.txt") for n in range(1, 501)]
    calls, rows = run_feed([burst, [Change(505, "delete", "last.txt")], []])

    assert len(applied(calls)) == 501
    assert [call for call in calls if call[0] == "after"] == [("after", START), ("after", 504)]
    assert len(rows.waits) == 1, "a full batch means more rows are waiting: read them before sleeping"


def test_full_pass_repeats_after_the_interval():
    calls, rows = run_feed([], waits=70, full_pass_s=1800.0)

    passes = [call[0] for call in calls if call[0] in ("update_all", "after_full_pass")]
    assert passes == ["update_all", "after_full_pass"] * 2
    assert max(rows.waits) <= 30.0, "a lost notification must cost 30 s at most"
    assert sum(rows.waits[:60]) == 1800.0, "the second pass starts when it is due, not a poll later"


def test_feed_survives_a_read_error(capsys):
    calls, _ = run_feed(
        [RuntimeError("connection refused"), [Change(5, "put", "notes/a.txt")]],
        files={"notes/a.txt": FILE}, waits=2,
    )

    assert [call for call in calls if call[0] == "after"] == [("after", START), ("after", START)]
    assert applied(calls) == [("update", "notes/a.txt", FILE)]
    assert "RuntimeError" in capsys.readouterr().err


def test_a_row_that_fails_is_read_again_and_the_rows_before_it_are_not(capsys):
    failed = []

    async def head(key, _relative):
        if key == "b.txt" and not failed:
            failed.append(key)
            raise ClientError({"Error": {"Code": "503"}, "ResponseMetadata": {"HTTPStatusCode": 503}},
                              "HeadObject")
        return FILE

    rows = [Change(5, "put", "a.txt"), Change(6, "put", "b.txt")]
    calls, _ = run_feed([rows, [Change(6, "put", "b.txt")]], waits=2, head_file=head)

    assert applied(calls) == [("update", "a.txt", FILE), ("update", "b.txt", FILE)]
    assert [call for call in calls if call[0] == "after"] == [("after", START), ("after", 5)]
    assert "b.txt" not in capsys.readouterr().err, "a key is never logged"


def test_a_slow_change_does_not_hold_the_next_one():
    release = asyncio.Event()

    async def processing(key):
        if key == "slow.pdf":
            await release.wait()

    rows = [Change(5, "put", "slow.pdf"), Change(6, "delete", "b.txt")]
    calls, _ = run_feed([rows], files={"slow.pdf": FILE}, processing=processing)

    assert applied(calls) == [("update", "slow.pdf", FILE), ("delete", "b.txt")]
    assert ("ready", "b.txt") in calls
    assert ("ready", "slow.pdf") not in calls, "the slow extraction is still running when the feed waits"


def test_dispatched_changes_are_bounded(monkeypatch):
    monkeypatch.setattr(live_source, "_MAX_PENDING", 1)

    async def processing(key):
        if key == "a.txt":
            await asyncio.sleep(0.01)

    rows = [Change(5, "delete", "a.txt"), Change(6, "delete", "b.txt"), Change(7, "delete", "c.txt")]
    calls, _ = run_feed([rows], processing=processing)

    assert calls.index(("ready", "a.txt")) < calls.index(("delete", "c.txt")), (
        "past the bound the feed waits for a change to finish before taking the next")


def test_a_change_that_fails_processing_is_logged_by_type(capsys):
    async def processing(key):
        raise RuntimeError(f"extract failed for {key}")

    calls, _ = run_feed([[Change(5, "delete", "notes/a.txt")], []], processing=processing, waits=2)

    err = capsys.readouterr().err
    assert "change not processed: RuntimeError" in err
    assert "notes/a.txt" not in err, "a key is never logged"
    assert [call for call in calls if call[0] == "after"] == [("after", START), ("after", 5)]


def test_a_change_that_failed_processing_is_tried_again_at_the_next_poll():
    attempts = []

    async def processing(key):
        attempts.append(key)
        if len(attempts) == 1:
            raise RuntimeError("extract failed")

    calls, _ = run_feed([[Change(5, "delete", "a.txt")], [], []], processing=processing, waits=3)

    assert applied(calls) == [("delete", "a.txt"), ("delete", "a.txt")], (
        "the failed key is dispatched again by the poll after it failed, and once it succeeded not again")
    assert attempts == ["a.txt", "a.txt"]


def failing_once():
    attempts = []

    async def processing(key):
        attempts.append(key)
        if len(attempts) == 1:
            raise RuntimeError("extract failed")

    return processing


def test_a_retry_follows_the_object_as_it_is_now():
    # The delete failed and the object is still gone: deleted again.
    calls, _ = run_feed([[Change(5, "delete", "a.txt")], []], processing=failing_once(), waits=2)
    assert applied(calls) == [("delete", "a.txt"), ("delete", "a.txt")]

    # The delete failed and the object was put back before the retry: indexed, not deleted again.
    calls, _ = run_feed([[Change(5, "delete", "a.txt")], []], processing=failing_once(), waits=2,
                        files={"a.txt": FILE})
    assert applied(calls) == [("delete", "a.txt"), ("update", "a.txt", FILE)]


def test_a_change_that_keeps_failing_waits_for_the_poll_and_does_not_spin(capsys):
    async def processing(_key):
        raise RuntimeError("extract failed")

    calls, rows = run_feed([[Change(5, "delete", "a.txt")]], processing=processing, waits=4)

    assert len(applied(calls)) == 4, "one try per poll: the first dispatch, then one retry at each later poll"
    assert len(rows.waits) == 4
    assert "a.txt" not in capsys.readouterr().err


def unavailable():
    return ClientError({"Error": {"Code": "503"}, "ResponseMetadata": {"HTTPStatusCode": 503}}, "HeadObject")


def test_a_row_that_keeps_failing_stops_blocking_the_rows_behind_it_after_the_next_pass():
    async def head(key, _relative):
        if key == "bad.txt":
            raise unavailable()
        return FILE

    table = [Change(5, "put", "bad.txt"), Change(6, "put", "good.txt")]
    calls, _ = run_feed([], waits=5, full_pass_s=90.0, head_file=head, table=table, max_seqs=[START, 6])

    reads = [call for call in calls if call[0] == "after"]
    assert reads[:2] == [("after", START), ("after", START)], "before the pass the row blocks the feed"
    assert reads[-1] == ("after", 6), "the second pass covered both rows and the cursor moved past them"
    assert applied(calls) == []


def test_the_cursor_never_moves_backwards_at_a_pass():
    calls, _ = run_feed([], waits=5, full_pass_s=90.0, max_seqs=[START, 9, 3])

    assert [call for call in calls if call[0] == "after"][-1] == ("after", 9)


def test_an_unreadable_cursor_at_a_pass_leaves_the_cursor_where_it_is():
    calls, _ = run_feed([], waits=5, full_pass_s=90.0, max_seqs=[START, RuntimeError("down")])

    assert [call for call in calls if call[0] == "after"][-1] == ("after", START)


def test_a_pass_that_fails_moves_neither_the_cursor_nor_the_failed_keys():
    class SecondPassFails(Subscriber):
        passes = 0

        async def update_all(self):
            self.passes += 1
            if self.passes == 2:
                raise RuntimeError("listing failed")

    async def processing(_key):
        raise RuntimeError("extract failed")

    calls: list[tuple] = []
    clock = Clock()
    rows = Rows(calls, clock, [], 5, table=[Change(5, "delete", "a.txt")], max_seqs=[START, 50])

    async def after_full_pass():
        return None

    feed = live_source.ChangeFeed(
        walker=None, rows=rows, head_file=None,
        included_key=functools.partial(source.included_key, fake_s3.config()),
        full_pass_s=60.0, after_full_pass=after_full_pass, live=True, clock=clock,
    )
    seen = {}

    async def watch():
        task = asyncio.ensure_future(feed.watch(SecondPassFails(calls, processing)))
        while not task.done():
            seen.update(cursor=feed._cursor, failed=set(feed._failed))
            await asyncio.sleep(0)
        return task.exception()

    assert isinstance(asyncio.run(watch()), RuntimeError)
    assert seen["cursor"] == 5, "the failed pass did not take 50 as the cursor"
    assert seen["failed"] == {"a.txt"}, "the failed pass did not clear the failed keys"


def test_a_key_that_always_fails_is_retried_a_few_times_then_waits_for_the_pass():
    async def processing(_key):
        raise RuntimeError("extract failed")

    calls, _ = run_feed([[Change(5, "delete", "a.txt")]], processing=processing, waits=9,
                        full_pass_s=100000.0)

    assert len(applied(calls)) == live_source._MAX_TRIES, "the dispatch, then retries until it gave up"


def test_a_key_that_failed_once_and_then_succeeds_is_not_counted_against_a_later_failure():
    attempts = []

    async def processing(key):
        attempts.append(key)
        if len(attempts) in (1, 3, 4, 5, 6):
            raise RuntimeError("extract failed")

    run_feed([[Change(5, "delete", "a.txt")], [Change(6, "delete", "a.txt")]],
                 processing=processing, waits=12, full_pass_s=100000.0)

    assert len(attempts) == 6, "a success resets the count: the second dispatch gets its own four tries"


def test_dispatched_changes_are_cancelled_with_the_feed():
    release = asyncio.Event()
    cancelled: list[str] = []
    seen_at_end: list[list[str]] = []

    async def processing(key):
        try:
            await release.wait()
        except asyncio.CancelledError:
            cancelled.append(key)
            raise

    run_feed([[Change(5, "delete", "slow.pdf")]], processing=processing,
             on_end=lambda: seen_at_end.append(list(cancelled)))

    assert seen_at_end == [["slow.pdf"]], "a change still in flight outlives its feed"


def test_the_same_read_failure_is_logged_once(capsys):
    run_feed([RuntimeError("no table"), RuntimeError("no table"), []], waits=3)

    assert capsys.readouterr().err.count("changes not applied: RuntimeError") == 1


# --- The change path builds the walker's file -------------------------------------------------


class _Pages:
    def __init__(self, pages):
        self._pages = pages

    async def __aiter__(self):
        for page in self._pages:
            yield page


class _Bucket:
    """An aiobotocore client over one stored object, answering what the walker and a HEAD ask."""

    MODIFIED = datetime.datetime(2026, 12, 16, 10, 0, 0, tzinfo=datetime.UTC)

    def __init__(self, key):
        self.key = key

    def get_paginator(self, _name):
        return type("P", (), {"paginate": lambda _self, **_kw: _Pages([{"Contents": [{
            "Key": self.key, "Size": 12, "LastModified": self.MODIFIED, "ETag": '"abc"'}]}])})()

    async def head_object(self, Bucket, Key):
        if Key != self.key:
            raise ClientError({"Error": {"Code": "404"}, "ResponseMetadata": {"HTTPStatusCode": 404}},
                              "HeadObject")
        return {"ContentLength": 12, "LastModified": self.MODIFIED, "ETag": '"abc"'}


@pytest.mark.parametrize("prefix", ["", "docs"])
def test_head_file_builds_the_walkers_file(prefix):
    key = f"{prefix}/uploads/[aura-misura] cambi.txt".lstrip("/")
    client = _Bucket(key)
    config = fake_s3.config(prefix=prefix)

    async def both():
        listed = [pair async for pair in source.walk(client, config).items()]
        return listed, await source.head_file(client, config, key, source.included_key(config, key))

    [(walker_key, walked)], headed = asyncio.run(both())

    assert source.included_key(config, key) == walker_key
    assert headed.file_path.__coco_memo_key__() == walked.file_path.__coco_memo_key__()
    assert headed.file_path.resolve() == key
    assert asyncio.run(headed.content_fingerprint()) == asyncio.run(walked.content_fingerprint())


def test_head_file_is_none_only_when_the_object_is_gone():
    config = fake_s3.config()
    assert asyncio.run(source.head_file(_Bucket("other.txt"), config, "notes/a.txt", "notes/a.txt")) is None

    class _Down(_Bucket):
        async def head_object(self, Bucket, Key):
            raise ClientError({"Error": {"Code": "503"}, "ResponseMetadata": {"HTTPStatusCode": 503}},
                              "HeadObject")

    with pytest.raises(ClientError):
        asyncio.run(source.head_file(_Down("notes/a.txt"), config, "notes/a.txt", "notes/a.txt"))


@pytest.mark.parametrize("key, expected", [
    ("docs/notes/a.txt", "notes/a.txt"),
    ("docsa/b.txt", None),
    ("other/a.txt", None),
    ("docs/notes/", None),
    ("docs/.aura-trash/0193/a.txt", None),
])
def test_included_key_is_the_walkers_relative_key(key, expected):
    assert source.included_key(fake_s3.config(prefix="docs"), key) == expected


def test_feed_iterates_the_walkers_items():
    async def items():
        yield "a.txt", FILE

    walker = type("W", (), {"items": lambda _self: items()})()
    feed = live_source.ChangeFeed(walker, None, None, None, 1800.0, None, live=True)

    async def listed():
        return [pair async for pair in feed]

    assert asyncio.run(listed()) == [("a.txt", FILE)]


@pytest.mark.parametrize("raw, expected", [
    (None, 1800.0), ("", 1800.0), ("  ", 1800.0), ("60", 60.0), ("1800", 1800.0), ("90.5", 90.5),
])
def test_full_pass_interval_accepts_unset_and_numbers_from_the_floor(raw, expected):
    assert live_source.full_pass_seconds(raw) == expected


@pytest.mark.parametrize("raw", ["abc", "0", "59", "59.9", "-5", "nan", "inf", "30s"])
def test_full_pass_interval_refuses_what_is_not_a_number_from_the_floor(raw):
    with pytest.raises(RuntimeError, match="AURA_INGEST_FULL_PASS_SEC must be a number of seconds, at least 60"):
        live_source.full_pass_seconds(raw)
