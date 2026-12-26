"""The changes Aura recorded to one identity's bucket, read from aura.object_changes.

Aura appends one row per Put, Copy and Delete it makes, under the identity's RLS
(internal/objectstore/changes_pg.go, migration 0174). The ingest reads them with the daemon's
aura_app role from AURA_DB_URL. Every query runs in a transaction that sets
app.current_identity first: the policy keys on it, so this reader sees its own rows and no other.
"""

from __future__ import annotations

import contextlib
import dataclasses
import sys
import time
from collections.abc import AsyncIterator
from typing import Literal

import asyncpg

_PUT = "s3:ObjectCreated:"
_DELETE = "s3:ObjectRemoved:"
_CONNECT_TIMEOUT_S = 10.0
# A query stuck on a lock or a dead peer raises instead of holding the run forever.
_COMMAND_TIMEOUT_S = 30.0

# Filtered here, before the LIMIT: a page of rows this reader would drop afterwards would come
# back empty, and a cursor that only moves past returned rows would never pass it.
_AFTER = """
SELECT seq, event_name, key FROM aura.object_changes
 WHERE identity_id = $1::uuid AND seq > $2 AND starts_with(key, $3)
   AND (starts_with(event_name, $4) OR starts_with(event_name, $5))
 ORDER BY seq
 LIMIT $6"""


@dataclasses.dataclass(frozen=True, slots=True)
class Change:
    seq: int
    op: Literal["put", "delete"]
    # The object key, without the "<bucket>/" the row carries.
    key: str


class ChangeRows:
    """One identity's change rows and their pruning."""

    def __init__(self, dsn: str, identity_id: str, bucket: str) -> None:
        self.identity_id = identity_id
        self._dsn = dsn
        self._bucket_prefix = bucket + "/"
        self._conn: asyncpg.Connection | None = None

    async def after(self, seq: int, limit: int = 500) -> list[Change]:
        async with self._identity_tx() as conn:
            rows = await conn.fetch(_AFTER, self.identity_id, seq, self._bucket_prefix, _PUT, _DELETE, limit)
        return [Change(seq=row["seq"], op="put" if row["event_name"].startswith(_PUT) else "delete",
                       key=row["key"][len(self._bucket_prefix):]) for row in rows]

    async def prune(self, older_than_days: int = 7) -> int:
        cutoff_ms = int((time.time() - older_than_days * 86400) * 1000)
        async with self._identity_tx() as conn:
            status = await conn.execute(
                "DELETE FROM aura.object_changes WHERE identity_id = $1::uuid AND queued_at_ms < $2",
                self.identity_id, cutoff_ms)
        return int(status.split()[-1])

    async def close(self) -> None:
        conn, self._conn = self._conn, None
        if conn is None or conn.is_closed():
            return
        try:
            await conn.close(timeout=5)
        except Exception:  # a connection that cannot say goodbye is dropped instead
            conn.terminate()

    @contextlib.asynccontextmanager
    async def _identity_tx(self) -> AsyncIterator[asyncpg.Connection]:
        if self._conn is None or self._conn.is_closed():
            self._conn = await self._connect()
        async with self._conn.transaction():
            await self._conn.execute("SELECT set_config('app.current_identity', $1, true)", self.identity_id)
            yield self._conn

    async def _connect(self) -> asyncpg.Connection:
        return await asyncpg.connect(self._dsn, timeout=_CONNECT_TIMEOUT_S, command_timeout=_COMMAND_TIMEOUT_S)


async def prune_covered(dsn: str, identity_id: str, bucket: str) -> None:
    """Drop the identity's change rows older than a week, after a clean catch-up pass.

    The pass listed the whole bucket, so it covered every row older than itself. A prune that
    fails leaves the rows to the next clean pass and does not change the run's result.
    """
    rows = ChangeRows(dsn, identity_id, bucket)
    try:
        pruned = await rows.prune()
    except Exception as exc:  # see the docstring
        print(f"[changes] {identity_id}: not pruned: {type(exc).__name__}", file=sys.stderr, flush=True)
        return
    finally:
        await rows.close()
    if pruned:
        print(f"[changes] {identity_id}: {pruned} pruned", flush=True)
