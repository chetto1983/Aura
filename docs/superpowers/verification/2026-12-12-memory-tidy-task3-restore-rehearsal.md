# Memory tidy, Task 3 Step 1 rehearsed: a memory backup restored under another identity, 2026-12-12

**Question:** can a disposable Aura read and write a copy of another identity's memory,
restored from its ArcadeDB backup? This is the first measurement of the acceptance
(spec `2026-12-12-memory-tidy-design.md`, Acceptance 2). The plan says to stop if the derived
credential does not reach the restored database.

The case to measure is a restore under a different name. A disposable Aura bootstraps its own
operator, whose UUID differs from the operator's real one. Both the database name
(`mem_<uuid>`) and the tenant credential (user `u_<uuid>`, password HMAC over the database
name) follow from that UUID, so the archive must be restored under a name it was not taken
from.

## Tree and stack

- **Code.** Branch `claude/hopeful-rubin-pkr3zi` at `728bbe4`.
- **Where it ran.** A cloud container, not the lab VM. ArcadeDB 26.12.1-native, with the
  compose `backup.json` (hourly, the same on every database).
- **Source.** The operator memory of the Task 2 run: Postgres `aura_e2e`, identity `9c9ec59e…`,
  database `mem_9c9ec59e_…`, 13 entities and 9 live facts after the tidy.
- **Target.** A second disposable Aura on Postgres `aura_e2e2`, with the same ArcadeDB server,
  embedder and `AURA_ARCADEDB_TENANT_SECRET`.

## Procedure, as run

All server commands go to `POST :2480/api/v1/server` as the ArcadeDB admin user, which is the
path `scripts/restore_drill.sh` uses.

1. `trigger backup mem_9c9ec59e_…` gives
   `backups/mem_9c9ec59e_…/mem_9c9ec59e_…-backup-20261212-092547168.zip` (142,583 bytes).
   On the VM this step is skipped: the latest hourly archive is used.
2. Stop the first daemon and memory sidecar. Create and migrate `aura_e2e2`, and start both
   processes on it.
3. `POST /api/auth/bootstrap/operator` gives identity `abbff29c…`. Provisioning has already
   created `mem_abbff29c_…` and its user: `GET /api/v1/exists/mem_abbff29c_…` is `true`, and
   `aura memory entities` reads `total: 0`.
4. `drop database mem_abbff29c_…`, then
   `restore database mem_abbff29c_… file:///home/arcadedb/backups/mem_9c9ec59e_…/<archive>`.
   Both answered `ok`; the restore took 55 ms.

## Measured

| Check | Result |
|---|---|
| `aura memory entities`, as the new operator | 13 entities, the same as the source |
| Full export (`memory_tidy_baseline.py export`) against the Task 2 after-export | `covered: true`; entities equal; the 9 live facts equal, keys included |
| History: `aura memory facts "Marco Rossi" --as-of 2026-12-12T09:17:00Z` | the pre-tidy facts (`lavora_presso`, `ha_moglie`, "Ieri …") are readable |
| Write: `aura memory remember "Luca Marchetti" lives_in Bologna "[aura-misura] …"` | written, `refused: false` |
| Merge: `aura memory merge "Luca Marchetta" "Luca Marchetti"` | `moved: 1` |
| Errors in the sidecar log | none |

**The tenant user survives a drop and a restore of its database.** Its grant is keyed by
database name, and the derived password depends only on that name. So the order that works is:
bootstrap the operator, drop the database provisioning made, then restore the archive under
that name. No code change is needed.

The `[aura-misura]` writes were made on the copy, in `aura_e2e2`, which is disposable.

## What this does not prove

- **Not the lab VM, and not the operator's memory.** The archive was 142 KB of seed. A real
  archive is larger, and its restore time on the VM is unmeasured.
- **The same server and the same tenant secret.** If the VM's disposable Aura used another
  `AURA_ARCADEDB_TENANT_SECRET` it would not matter, since provisioning creates the user under
  the new secret. That case was not run.
- **The same embedder.** The copy keeps the source's vectors. The disposable Aura must use the
  production embedding model. Corrected the same day on the VM: that model is the
  `AURA_EMBED_MODEL` row in `aura.settings`, and the environment's `AURA_EMBED_*` still name the
  local one. Under another embedder, recall skips the vectors until the backfill rewrites them.
  This was not run.
- **Nothing about the tidy.** This step only shows that the copy is usable.
