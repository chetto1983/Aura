"""changes.ChangeRows against the migrated Postgres, as the ingest reads it: aura_app under RLS.

Rows are written the way Aura's writer writes them (internal/objectstore/changes_pg.go): in a
transaction that sets app.current_identity, then pg_notify('aura_object_changes', <identity>).
The two identities are made here and deleted at the end; the FK cascades their rows.

Needs AURA_DB_URL (role aura_app) on a database migrated past 0174. Locally a missing one
skips; under $CI it fails, so the job cannot go green without running this.
"""

import asyncio
import contextlib
import os
import time
import uuid

import asyncpg
import pytest

from ingest.changes import CHANNEL, Change, ChangeRows

DAY_MS = 86_400_000


@pytest.fixture
def dsn():
    value = os.environ.get("AURA_DB_URL", "")
    if not value:
        if os.environ.get("CI"):
            pytest.fail("AURA_DB_URL is unset under CI: the change rows were never read")
        pytest.skip("AURA_DB_URL is unset")
    return value


async def _record(conn, identity, event_name, key, queued_at_ms=None):
    async with conn.transaction():
        await conn.execute("SELECT set_config('app.current_identity', $1, true)", identity)
        await conn.execute(
            "INSERT INTO aura.object_changes (identity_id, event_id, event_name, key, queued_at_ms) "
            "VALUES ($1::uuid, $2, $3, $4, $5)",
            identity, str(uuid.uuid4()), event_name, key,
            queued_at_ms if queued_at_ms is not None else int(time.time() * 1000))
        await conn.execute(f"SELECT pg_notify('{CHANNEL}', $1)", identity)


async def _with_identities(dsn, body):
    """Run body(conn, a, b) with two fresh identities, removed afterwards with their rows."""
    a, b = str(uuid.uuid4()), str(uuid.uuid4())
    conn = await asyncpg.connect(dsn)
    try:
        for identity in (a, b):
            await conn.execute(
                "INSERT INTO aura.identities (id, name, kind) VALUES ($1::uuid, $2, 'user')",
                identity, f"ingest-change-rows-{identity}")
        await body(conn, a, b)
    finally:
        await conn.execute("DELETE FROM aura.identities WHERE id = ANY($1::uuid[])", [a, b])
        await conn.close()


def test_rows_come_back_mapped_and_scoped(dsn):
    async def body(conn, a, b):
        await _record(conn, a, "s3:ObjectCreated:Put", f"aura-{a}/notes/a.txt")
        await _record(conn, a, "s3:ObjectCreated:Copy", f"aura-{a}/uploads/1/[aura-misura] cambi.txt")
        await _record(conn, a, "s3:ObjectRemoved:Delete", f"aura-{a}/notes/a.txt")
        await _record(conn, a, "s3:ObjectCreated:Put", f"aura-{b}/notes/other-bucket.txt")
        await _record(conn, a, "s3:ObjectAccessed:Get", f"aura-{a}/notes/read.txt")
        await _record(conn, b, "s3:ObjectCreated:Put", f"aura-{a}/notes/b-row.txt")

        rows = ChangeRows(dsn, a, f"aura-{a}")
        try:
            changes = await rows.after(0)
            assert [(c.op, c.key) for c in changes] == [
                ("put", "notes/a.txt"),
                ("put", "uploads/1/[aura-misura] cambi.txt"),
                ("delete", "notes/a.txt"),
            ]
            assert [c.seq for c in changes] == sorted(c.seq for c in changes)
            assert await rows.max_seq() >= changes[-1].seq
            assert await rows.after(changes[-1].seq) == []
            assert await rows.after(0, limit=2) == changes[:2]
        finally:
            await rows.close()

    asyncio.run(_with_identities(dsn, body))


def test_wait_returns_on_a_notification_for_its_identity_only(dsn):
    async def body(conn, a, b):
        rows = ChangeRows(dsn, a, f"aura-{a}")
        try:
            await rows.wait(0.1)  # opens the listener

            started = time.monotonic()
            other = asyncio.create_task(rows.wait(1.0))
            await asyncio.sleep(0.2)
            await conn.execute(f"SELECT pg_notify('{CHANNEL}', $1)", b)
            await other
            assert time.monotonic() - started >= 1.0, "another identity's change woke this ingest"

            started = time.monotonic()
            mine = asyncio.create_task(rows.wait(20.0))
            await asyncio.sleep(0.2)
            await _record(conn, a, "s3:ObjectCreated:Put", f"aura-{a}/notes/new.txt")
            await mine
            assert time.monotonic() - started < 10.0, "a recorded change waited for the poll"
            assert await rows.after(0) == [Change(seq=(await rows.max_seq()), op="put", key="notes/new.txt")]
        finally:
            await rows.close()

    asyncio.run(_with_identities(dsn, body))


def test_prune_deletes_its_own_rows_older_than_seven_days(dsn):
    async def body(conn, a, b):
        now_ms = int(time.time() * 1000)
        await _record(conn, a, "s3:ObjectCreated:Put", f"aura-{a}/old.txt", now_ms - 8 * DAY_MS)
        await _record(conn, a, "s3:ObjectCreated:Put", f"aura-{a}/fresh.txt", now_ms)
        await _record(conn, b, "s3:ObjectCreated:Put", f"aura-{b}/old.txt", now_ms - 8 * DAY_MS)

        rows_a = ChangeRows(dsn, a, f"aura-{a}")
        rows_b = ChangeRows(dsn, b, f"aura-{b}")
        try:
            assert await rows_a.prune(7) == 1
            assert [c.key for c in await rows_a.after(0)] == ["fresh.txt"]
            assert [c.key for c in await rows_b.after(0)] == ["old.txt"], "a prune reached another identity"
        finally:
            await rows_a.close()
            await rows_b.close()

    asyncio.run(_with_identities(dsn, body))


def test_a_dropped_connection_is_opened_again(dsn):
    async def body(conn, a, _b):
        rows = ChangeRows(dsn, a, f"aura-{a}")
        try:
            assert await rows.max_seq() == 0
            await rows.wait(0.1)
            for victim in (rows._conn, rows._listener):
                await conn.execute("SELECT pg_terminate_backend($1)", victim.get_server_pid())
            await asyncio.sleep(0.2)
            # The drop may surface once; the next query must connect again.
            with contextlib.suppress(asyncpg.PostgresError, asyncpg.InterfaceError, OSError):
                await rows.max_seq()
            await _record(conn, a, "s3:ObjectRemoved:Delete", f"aura-{a}/gone.txt")
            assert [c.op for c in await rows.after(0)] == ["delete"]
            started = time.monotonic()
            waiting = asyncio.create_task(rows.wait(20.0))
            await asyncio.sleep(0.5)
            await _record(conn, a, "s3:ObjectCreated:Put", f"aura-{a}/back.txt")
            await waiting
            assert time.monotonic() - started < 10.0, "the listener was not opened again"
        finally:
            await rows.close()

    asyncio.run(_with_identities(dsn, body))
