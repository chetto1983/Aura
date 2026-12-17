"""The status row is written when the state changes, not on every snapshot."""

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
