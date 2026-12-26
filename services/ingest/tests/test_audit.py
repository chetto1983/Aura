"""The reconciliation that turns a lost document into a failure instead of a silence.

An ingest pass that drops a file still exits 0: CocoIndex catches the component failure,
prints "component build failed" and carries on. On 2026-08-09 two separate defects did
exactly that on the same 130-document corpus and both were found by comparing the bucket
against the index BY HAND. These tests cover that comparison without a daemon, because
the parts that can be wrong are pure: which keys count as expected, and how the index's
answer is parsed.
"""

import asyncio
import json
from types import SimpleNamespace

import pytest

from ingest import app, arcade, source
from ingest.tests import fake_s3


def test_expected_keys_excludes_the_prefixes_the_walker_excludes(monkeypatch):
    # RESERVED_PATTERNS keeps Aura's own layout out of the pipeline, so counting those
    # objects here would invent a discrepancy on every single pass: they are never
    # supposed to produce a document row.
    fake_s3.install(monkeypatch, [{"Contents": [
        {"Key": "laws/statute.pdf"},
        {"Key": "identity/abcd/original"},
        {"Key": "share/token/thing.pdf"},
        {"Key": "laws/table.csv"},
    ]}])

    assert source.expected_keys(fake_s3.config()) == {"laws/statute.pdf", "laws/table.csv"}


def test_expected_keys_skips_folder_markers(monkeypatch):
    # A zero-byte key ending in "/" is what a UI writes so an empty prefix appears in a
    # listing. The walker never offers one to the pipeline, so expecting a row for it
    # invents a discrepancy that can never clear. MEASURED 2026-08-16: one "test/" marker
    # made every catch-up run exit 1.
    fake_s3.install(monkeypatch, [{"Contents": [
        {"Key": "test/"},
        {"Key": "test/statute.pdf"},
    ]}])

    assert source.expected_keys(fake_s3.config()) == {"test/statute.pdf"}


def test_expected_keys_still_counts_an_empty_file(monkeypatch):
    # The test is the trailing slash, not the size: an empty file a person uploaded is a
    # document, gets a row, and must still be audited.
    fake_s3.install(monkeypatch, [{"Contents": [{"Key": "vuoto.txt", "Size": 0}]}])

    assert source.expected_keys(fake_s3.config()) == {"vuoto.txt"}


def test_expected_keys_spans_pages(monkeypatch):
    fake_s3.install(monkeypatch, [
        {"Contents": [{"Key": "a.pdf"}]},
        {"Contents": [{"Key": "b.pdf"}]},
        {},
    ])

    assert source.expected_keys(fake_s3.config()) == {"a.pdf", "b.pdf"}


def test_indexed_source_keys_reads_the_rows(monkeypatch):
    captured = {}

    def fake_post(base_url, path, payload, auth, timeout_s):
        captured.update(base_url=base_url, path=path, payload=payload)
        return {"result": [{"source_key": "laws/a.pdf"}, {"source_key": "laws/b.csv"}]}

    monkeypatch.setattr("ingest.arcade._post", fake_post)

    keys = arcade.indexed_source_keys("http://arcadedb:2480", "mem_x", ("root", "pw"), 60.0)

    assert keys == {"laws/a.pdf", "laws/b.csv"}
    assert captured["path"] == "/api/v1/query/mem_x"
    assert arcade.DOCUMENT_TYPE in captured["payload"]["command"]


@pytest.mark.parametrize("body", [{}, {"result": []}, {"result": [{"source_key": None}]}])
def test_indexed_source_keys_treats_an_empty_index_as_empty_not_as_success(monkeypatch, body):
    # An empty answer must read as "nothing is indexed", never as "nothing is missing".
    # Returning a full set here would make the audit pass loudest exactly when the whole
    # pass has failed.
    monkeypatch.setattr("ingest.arcade._post", lambda *a, **k: body)

    assert arcade.indexed_source_keys("http://x", "mem_x", ("root", "pw"), 1.0) == set()


def test_remove_document_deletes_the_passages_before_the_document_row(monkeypatch):
    # The document row is what the audit reads: removed first, a failure before the
    # passages would leave passages no audit can find.
    calls = []
    monkeypatch.setattr("ingest.arcade._post", lambda base_url, path, payload, auth, timeout_s: calls.append(
        (path, payload)) or {})

    arcade.remove_document("http://arcadedb:2480", "mem_x", ("root", "pw"), "chat/gone.md", 60.0)

    assert [path for path, _ in calls] == ["/api/v1/command/mem_x"] * 2
    assert [payload["command"] for _, payload in calls] == [
        f"DELETE FROM {arcade.PASSAGE_TYPE} WHERE source_key = :key",
        f"DELETE FROM {arcade.DOCUMENT_TYPE} WHERE source_key = :key",
    ]
    assert all(payload["params"] == {"key": "chat/gone.md"} for _, payload in calls), (
        "the key is bound, never spliced into the statement"
    )


def snapshot(num_errors: int | None):
    total = SimpleNamespace() if num_errors is None else SimpleNamespace(num_errors=num_errors)
    return SimpleNamespace(stats=SimpleNamespace(total=total))


def catch_up(monkeypatch, last_snapshot, expected: set[str], indexed: set[str],
             pruned: list[str] | None = None, db_url: str = "postgres://aura_app@db/aura",
             before: set[str] | None = None) -> int:
    async def run():
        return last_snapshot

    async def prune(*_):
        if pruned is not None:
            pruned.append("prune")

    monkeypatch.setattr(app, "_update_publishing_status", run)
    monkeypatch.setattr(app, "_bucket_keys", lambda: expected if before is None else before)
    monkeypatch.setattr(app, "_bucket_versus_index", lambda: (expected, indexed))
    monkeypatch.setattr(app.changes, "prune_covered", prune)
    monkeypatch.setattr(app, "_DB_URL", db_url)
    return app._catch_up()


@pytest.mark.parametrize(("errors", "indexed", "db_url", "want"), [
    (0, {"a.pdf"}, "postgres://aura_app@db/aura", ["prune"]),
    (0, set(), "postgres://aura_app@db/aura", []),
    (2, {"a.pdf"}, "postgres://aura_app@db/aura", []),
    (0, {"a.pdf"}, "", []),
])
def test_only_a_clean_catch_up_with_a_database_prunes_the_change_rows(monkeypatch, errors, indexed, db_url, want):
    # Nothing else prunes: without this the rows of every identity grow by one per write for ever.
    pruned: list[str] = []
    catch_up(monkeypatch, snapshot(errors), {"a.pdf"}, indexed, pruned, db_url)
    assert pruned == want


def test_a_prune_that_fails_leaves_the_rows_and_says_so(monkeypatch, capsys):
    identity_id = "11111111-1111-1111-1111-111111111111"

    class Rows:
        closed = False

        def __init__(self, *_):
            pass

        async def prune(self):
            raise ConnectionRefusedError("db down")

        async def close(self):
            Rows.closed = True

    monkeypatch.setattr(app.changes, "ChangeRows", Rows)
    asyncio.run(app.changes.prune_covered("postgres://aura_app@db/aura", identity_id, "aura-x"))
    assert Rows.closed
    assert f"[changes] {identity_id}: not pruned: ConnectionRefusedError" in capsys.readouterr().err


@pytest.mark.parametrize(("errors", "want"), [(0, 0), (2, app.EXIT_DOCUMENT_ERRORS)])
def test_a_changes_run_with_cocoindex_errors_exits_with_document_errors(monkeypatch, errors, want):
    async def run():
        return snapshot(errors)

    def no_audit():
        raise AssertionError("a changes run lists nothing, so it cannot audit")

    monkeypatch.setattr(app, "_update_publishing_status", run)
    monkeypatch.setattr(app, "_bucket_versus_index", no_audit)
    assert app._apply_changes(app.live_source.ChangesRun(0, 3, applied=3)) == want


def test_a_catch_up_with_cocoindex_errors_exits_with_document_errors(monkeypatch):
    # MEASURED 2026-10-17: CocoIndex published errors=19 for an upgrade, the audit counted
    # 33 objects, 33 indexed, 0 missing, and the process exited 0. The index being
    # complete does not make the run clean.
    assert catch_up(monkeypatch, snapshot(2), {"a.pdf"}, {"a.pdf"}) == app.EXIT_DOCUMENT_ERRORS


def test_a_clean_catch_up_exits_zero(monkeypatch):
    assert catch_up(monkeypatch, snapshot(0), {"a.pdf"}, {"a.pdf"}) == 0


def test_a_catch_up_with_a_missing_object_exits_with_document_errors(monkeypatch):
    assert catch_up(monkeypatch, snapshot(0), {"a.pdf"}, set()) == app.EXIT_DOCUMENT_ERRORS


def test_an_object_written_or_deleted_during_the_pass_is_not_missing(monkeypatch, tmp_path):
    monkeypatch.setenv("COCOINDEX_DB", str(tmp_path / "coco.db"))
    removed = removing(monkeypatch)
    # new.md landed after the walker listed the bucket, gone.md left while the pass ran
    assert catch_up(monkeypatch, snapshot(0), {"a.pdf", "new.md"}, {"a.pdf", "gone.md"},
                    before={"a.pdf", "gone.md"}) == 0
    assert catch_up(monkeypatch, snapshot(0), {"a.pdf", "new.md"}, {"a.pdf", "new.md", "gone.md"},
                    before={"a.pdf", "gone.md"}) == 0
    assert removed == []


@pytest.mark.parametrize("last", [None, snapshot(None)])
def test_no_snapshot_or_no_error_count_counts_as_none(monkeypatch, last):
    assert catch_up(monkeypatch, last, {"a.pdf"}, {"a.pdf"}) == 0


def test_a_snapshot_without_stats_fails_loudly_instead_of_reading_clean(monkeypatch):
    # If CocoIndex's snapshot shape drifts, a silent 0 would be the false clean again.
    with pytest.raises(AttributeError):
        catch_up(monkeypatch, SimpleNamespace(), {"a.pdf"}, {"a.pdf"})


def test_the_audit_line_prints_the_error_count(monkeypatch, capsys):
    monkeypatch.setattr(app, "_bucket_versus_index", lambda: ({"a.pdf", "b.pdf"}, {"a.pdf"}))

    app.audit_pass(19, {"a.pdf", "b.pdf"})

    assert (
        f"[audit] 2 objects in {app._S3_CONFIG.bucket}, 1 indexed, 1 missing, 19 errors"
        in capsys.readouterr().out
    )


def removing(monkeypatch, fails=()):
    removed = []

    def remove(base_url, database, auth, key, timeout_s):
        if key in fails:
            raise OSError("arcadedb down")
        removed.append(key)

    monkeypatch.setattr(app.arcade, "remove_document", remove)
    return removed


def test_an_orphan_is_removed_only_when_two_full_passes_found_it(monkeypatch, tmp_path):
    removed, path = removing(monkeypatch), tmp_path / "orphans.json"

    app._remove_orphans({"gone.md", "late.md"}, path)
    assert removed == [] and sorted(json.loads(path.read_text())) == ["gone.md", "late.md"]

    # late.md's delete row was applied by a changes run in between: CocoIndex owned it.
    app._remove_orphans({"gone.md", "new.md"}, path)
    assert removed == ["gone.md"] and json.loads(path.read_text()) == ["new.md"]


def test_an_orphan_that_could_not_be_removed_is_tried_at_the_next_pass(monkeypatch, tmp_path, capsys):
    path = tmp_path / "orphans.json"
    path.write_text('["gone.md"]')
    removed = removing(monkeypatch, fails={"gone.md"})

    app._remove_orphans({"gone.md"}, path)

    assert removed == [] and json.loads(path.read_text()) == ["gone.md"]
    assert "ORPHAN gone.md not removed" in capsys.readouterr().err


def test_no_orphan_is_removed_without_a_state_or_a_readable_last_pass(monkeypatch, tmp_path, capsys):
    removed, path = removing(monkeypatch), tmp_path / "orphans.json"
    app._remove_orphans({"gone.md"}, None)
    path.write_text("{not json")
    app._remove_orphans({"gone.md"}, path)

    assert removed == [] and json.loads(path.read_text()) == ["gone.md"]
    assert "orphans of the last pass unreadable: JSONDecodeError" in capsys.readouterr().err


def test_the_orphans_file_sits_beside_cocoindex_state(monkeypatch, tmp_path):
    monkeypatch.setenv("COCOINDEX_DB", str(tmp_path / "coco.db"))
    assert app._orphans_file() == tmp_path / "orphans.json"
    monkeypatch.delenv("COCOINDEX_DB")
    assert app._orphans_file() is None
