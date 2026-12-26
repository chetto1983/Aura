"""A changes run: the supervisor's short run over the rows in (after, until], with no listing.

The fakes are test_change_feed's. A failed row reaches the exit code through CocoIndex's error
count (app._apply_changes), not through the feed: a real handle resolves even when its file
failed (measured 2026-12-26, a broken PDF).
"""

import pytest

from ingest import live_source
from ingest.changes import Change
from ingest.tests.test_change_feed import FILE, applied, run_feed


def test_a_changes_run_applies_its_rows_waits_for_them_and_lists_nothing():
    table = [Change(seq, "put", f"notes/{seq}.txt") for seq in range(1, 9)]
    files = {change.key: FILE for change in table}
    run = live_source.ChangesRun(after=3, until=6)

    calls, _ = run_feed([], files=files, table=table, live=False, changes=run)

    assert [call for call in calls if call[0] in ("update_all", "max_seq", "after_full_pass")] == [], (
        "a changes run never lists the bucket, reads the cursor or audits")
    assert applied(calls) == [("update", f"notes/{seq}.txt", FILE) for seq in (4, 5, 6)]
    ready = [call for call in calls if call[0] == "ready"]
    assert calls.index(("mark_ready",)) > max(calls.index(call) for call in ready), (
        "every row is processed before the run reports ready")
    assert run.applied == 3


def test_a_changes_run_pages_until_its_last_row():
    table = [Change(seq, "delete", f"notes/{seq}.txt") for seq in range(1, 1201)]
    run = live_source.ChangesRun(after=0, until=1100)

    calls, _ = run_feed([], table=table, live=False, changes=run)

    assert [call for call in calls if call[0] == "after"] == [("after", 0), ("after", 500), ("after", 1000)]
    assert run.applied == 1100 and applied(calls)[-1] == ("delete", "notes/1100.txt")


def test_a_changes_run_waits_for_a_row_that_fails_and_still_reports_ready():
    async def processing(key):
        if key == "notes/2.txt":
            raise RuntimeError("extract failed")

    table = [Change(seq, "delete", f"notes/{seq}.txt") for seq in (1, 2, 3)]
    run = live_source.ChangesRun(after=0, until=3)

    calls, _ = run_feed([], table=table, live=False, changes=run, processing=processing)

    assert run.applied == 3 and calls[-2:] == [("mark_ready",), ("close",)]


def test_a_changes_run_whose_rows_cannot_be_read_fails():
    run = live_source.ChangesRun(after=0, until=3)

    with pytest.raises(OSError):
        run_feed([OSError("db down")], live=False, changes=run)


@pytest.mark.parametrize(("environ", "live", "expected"), [
    ({}, False, None),
    ({"AURA_INGEST_RUN": " full "}, True, None),
    ({"AURA_INGEST_RUN": "changes", "AURA_INGEST_CHANGES_AFTER": "0", "AURA_INGEST_CHANGES_UNTIL": "7"},
     False, live_source.ChangesRun(0, 7)),
])
def test_the_run_kind_comes_from_the_environment(environ, live, expected):
    assert live_source.changes_run(environ, live) == expected


@pytest.mark.parametrize(("environ", "live"), [
    ({"AURA_INGEST_RUN": "partial"}, False),
    ({"AURA_INGEST_RUN": "changes", "AURA_INGEST_CHANGES_AFTER": "0", "AURA_INGEST_CHANGES_UNTIL": "7"}, True),
    ({"AURA_INGEST_RUN": "changes", "AURA_INGEST_CHANGES_UNTIL": "7"}, False),
    ({"AURA_INGEST_RUN": "changes", "AURA_INGEST_CHANGES_AFTER": "7", "AURA_INGEST_CHANGES_UNTIL": "7"}, False),
    ({"AURA_INGEST_RUN": "changes", "AURA_INGEST_CHANGES_AFTER": "-1", "AURA_INGEST_CHANGES_UNTIL": "7"}, False),
    ({"AURA_INGEST_RUN": "changes", "AURA_INGEST_CHANGES_AFTER": "a", "AURA_INGEST_CHANGES_UNTIL": "7"}, False),
])
def test_a_changes_run_without_a_range_is_refused(environ, live):
    with pytest.raises(RuntimeError):
        live_source.changes_run(environ, live)
