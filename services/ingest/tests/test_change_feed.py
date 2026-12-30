"""The change feed: one full pass, or the changes Aura recorded in a seq range, applied in order.

Aura appends a row to aura.object_changes for each write it makes to the bucket; a changes run
applies them instead of re-listing 160,000 objects
(spec 2026-12-16-ingest-live-changes-design.md). Every collaborator here is a fake: the
subscriber is CocoIndex's LiveMapSubscriber, the rows are changes.ChangeRows, and the bucket
matcher is the walker's own.
"""

import asyncio
import datetime
import functools

import pytest
from botocore.exceptions import ClientError

from ingest import live_source, source
from ingest.changes import Change
from ingest.tests import fake_s3

FILE = object()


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

    def __init__(self, calls, table):
        self.calls = calls
        self.table = table  # every row there is, or the error reading them raises

    async def after(self, seq, limit=500):
        self.calls.append(("after", seq))
        if isinstance(self.table, Exception):
            raise self.table
        return [change for change in self.table if change.seq > seq][:limit]

    async def close(self):
        self.calls.append(("close",))


def run_feed(table=(), *, changes=None, files=None, head_file=None, processing=processed_at_once,
             on_end=None):
    """Watch to the end: the calls every fake saw, in order, and the rows.

    `on_end` runs once the watch has ended and the tasks it cancelled have had their turn."""
    calls: list[tuple] = []
    rows = Rows(calls, table)
    present = files or {}

    async def head(key, _relative):
        return present.get(key)

    feed = live_source.ChangeFeed(
        walker=None, rows=rows, head_file=head_file or head,
        included_key=functools.partial(source.included_key, fake_s3.config()), changes=changes,
    )

    async def watch():
        try:
            await feed.watch(Subscriber(calls, processing))
        finally:
            if on_end is not None:
                await asyncio.sleep(0)
                on_end()

    # The real mark_ready ends the run by cancelling it; the fake one returns.
    asyncio.run(watch())
    return calls, rows


def apply_rows(table, **kwargs):
    """A changes run over every row of the table."""
    return run_feed(table, changes=live_source.ChangesRun(after=0, until=table[-1].seq), **kwargs)


def applied(calls):
    return [call for call in calls if call[0] in ("update", "delete")]


def test_a_full_pass_reads_no_change_rows():
    calls, _ = run_feed([Change(5, "put", "notes/a.txt")])

    assert calls == [("update_all",), ("mark_ready",), ("close",)]


def test_put_row_updates_with_the_head_file():
    calls, _ = apply_rows([Change(5, "put", "notes/a.txt")], files={"notes/a.txt": FILE})

    assert applied(calls) == [("update", "notes/a.txt", FILE)]


def test_delete_row_deletes():
    calls, _ = apply_rows([Change(5, "delete", "notes/a.txt")])

    assert applied(calls) == [("delete", "notes/a.txt")]


def test_put_row_for_a_gone_object_deletes():
    # A row is written when the write succeeds; the object can be deleted before the row is read.
    calls, _ = apply_rows([Change(5, "put", "notes/a.txt")])

    assert applied(calls) == [("delete", "notes/a.txt")]


@pytest.mark.parametrize("key", [
    "a/",
    "identity/abcd/original",
    ".aura-trash/0193/uploads/0194/[aura-misura] cambi.txt",
    ".aura-reports/0195.md",
    ".aura-previews/v1/0f1e2d.png",
    "progetti/reel.aura-video.json",
])
def test_feed_skips_keys_the_walker_would_skip(key):
    calls, _ = apply_rows([Change(5, "put", key), Change(6, "delete", key)], files={key: FILE})

    assert applied(calls) == []


def test_rows_apply_in_seq_order():
    rows = [Change(5, "put", "a.txt"), Change(6, "delete", "b.txt"), Change(7, "put", "c.txt")]
    calls, _ = apply_rows(rows, files={"a.txt": FILE, "c.txt": FILE})

    assert applied(calls) == [("update", "a.txt", FILE), ("delete", "b.txt"), ("update", "c.txt", FILE)]


def test_a_slow_change_does_not_hold_the_next_one():
    release = asyncio.Event()

    async def processing(key):
        if key == "slow.pdf":
            await release.wait()
        else:
            release.set()  # reached only if b.txt is dispatched while slow.pdf is still running

    rows = [Change(5, "put", "slow.pdf"), Change(6, "delete", "b.txt")]
    calls, _ = apply_rows(rows, files={"slow.pdf": FILE}, processing=processing)

    assert applied(calls) == [("update", "slow.pdf", FILE), ("delete", "b.txt")]
    assert calls.index(("ready", "b.txt")) < calls.index(("ready", "slow.pdf"))


def test_dispatched_changes_are_bounded(monkeypatch):
    monkeypatch.setattr(live_source, "_MAX_PENDING", 1)

    async def processing(key):
        if key == "a.txt":
            await asyncio.sleep(0.01)

    rows = [Change(5, "delete", "a.txt"), Change(6, "delete", "b.txt"), Change(7, "delete", "c.txt")]
    calls, _ = apply_rows(rows, processing=processing)

    assert calls.index(("ready", "a.txt")) < calls.index(("delete", "c.txt")), (
        "past the bound the feed waits for a change to finish before taking the next")


def test_a_change_that_fails_processing_is_logged_by_type(capsys):
    async def processing(key):
        raise RuntimeError(f"extract failed for {key}")

    apply_rows([Change(5, "delete", "notes/a.txt")], processing=processing)

    err = capsys.readouterr().err
    assert "change not processed: RuntimeError" in err
    assert "notes/a.txt" not in err, "a key is never logged"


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

    async def head(key, _relative):
        if key == "b.txt":
            await asyncio.sleep(0)  # the first change is running by now
            raise ClientError({"Error": {"Code": "503"}, "ResponseMetadata": {"HTTPStatusCode": 503}},
                              "HeadObject")
        return FILE

    with pytest.raises(ClientError):
        apply_rows([Change(5, "delete", "slow.pdf"), Change(6, "put", "b.txt")], head_file=head,
                   processing=processing, on_end=lambda: seen_at_end.append(list(cancelled)))

    assert seen_at_end == [["slow.pdf"]], "a change still in flight outlives its feed"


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
    feed = live_source.ChangeFeed(walker, None, None, None)

    async def listed():
        return [pair async for pair in feed]

    assert asyncio.run(listed()) == [("a.txt", FILE)]
