"""The status row is written when the state changes, not on every snapshot."""

import asyncio
import threading
from types import SimpleNamespace

import pytest

from ingest import app
from ingest.status_dedup import OnChange


@pytest.fixture
def writes(monkeypatch):
    calls: list[dict] = []
    monkeypatch.setattr(app, "_status_gate", OnChange())
    monkeypatch.setattr(app.arcade, "record_status", lambda *a, **k: calls.append(k))
    return calls


def snapshot(status="ready", in_progress=0, finished=5, errors=0):
    total = SimpleNamespace(num_in_progress=in_progress, num_finished=finished, num_errors=errors)
    return SimpleNamespace(status=SimpleNamespace(value=status), stats=SimpleNamespace(total=total))


def test_status_published_only_on_change(writes):
    for _ in range(3):
        app._publish_status(snapshot())
    assert len(writes) == 1

    app._publish_status(snapshot(finished=6))
    assert len(writes) == 2
    assert writes[1]["finished"] == 6


@pytest.mark.parametrize(
    "changed",
    [{"status": "running"}, {"in_progress": 1}, {"finished": 9}, {"errors": 2}],
)
def test_a_change_in_any_one_field_publishes(writes, changed):
    app._publish_status(snapshot())
    app._publish_status(snapshot(**changed))
    assert len(writes) == 2


def test_a_failed_publish_is_retried_by_the_next_identical_snapshot(monkeypatch, capsys):
    monkeypatch.setattr(app, "_status_gate", OnChange())
    attempts = []

    def flaky(*args, **kwargs):
        attempts.append(kwargs)
        if len(attempts) == 1:
            raise TimeoutError("timed out")

    monkeypatch.setattr(app.arcade, "record_status", flaky)

    app._publish_status(snapshot())
    app._publish_status(snapshot())
    app._publish_status(snapshot())

    assert len(attempts) == 2
    assert "ingest status not published" in capsys.readouterr().err


def test_again_writes_the_last_status_once_more_whatever_the_counts(writes):
    app._publish_status(snapshot(finished=7))
    app._publish_status(snapshot(finished=7))
    app._republish_status()
    app._republish_status()
    app._publish_status(snapshot(finished=7))

    assert len(writes) == 3
    assert [w["finished"] for w in writes] == [7, 7, 7]
    assert writes[1]["observed_at"] >= writes[0]["observed_at"]


def test_again_writes_nothing_before_the_first_publish(writes):
    app._republish_status()

    assert writes == []


def test_a_failed_again_is_reported_and_swallowed(monkeypatch, capsys):
    monkeypatch.setattr(app, "_status_gate", OnChange())
    attempts = []

    def flaky(*args, **kwargs):
        attempts.append(kwargs)
        if len(attempts) == 2:
            raise TimeoutError("timed out")

    monkeypatch.setattr(app.arcade, "record_status", flaky)
    app._publish_status(snapshot())
    app._republish_status()

    assert len(attempts) == 2
    assert "ingest status not published" in capsys.readouterr().err


def test_the_full_pass_writes_the_status_again(monkeypatch, writes):
    app._publish_status(snapshot())
    monkeypatch.setattr(app, "audit_cycle", lambda: None)

    class Rows:
        identity_id = "x"

        async def prune(self):
            return 0

    asyncio.run(app._after_full_pass(Rows()))

    assert len(writes) == 2


def test_the_full_pass_writes_the_status_on_the_publishing_thread(monkeypatch):
    # A publish runs on the loop thread; a rewrite from another thread could land after a
    # newer publish and put the older counts back.
    monkeypatch.setattr(app, "_status_gate", OnChange())
    threads = []
    monkeypatch.setattr(
        app.arcade, "record_status", lambda *a, **k: threads.append(threading.get_ident())
    )
    monkeypatch.setattr(app, "audit_cycle", lambda: None)

    class Rows:
        identity_id = "x"

        async def prune(self):
            return 0

    async def pass_end():
        app._publish_status(snapshot())
        await app._after_full_pass(Rows())

    asyncio.run(pass_end())

    assert len(threads) == 2
    assert threads[0] == threads[1]
