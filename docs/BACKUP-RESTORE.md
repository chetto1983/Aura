# Backup and restore

Verified on 2026-09-07. These procedures describe the current Compose deployment.
Configuration, successful archive creation, and successful restore are separate
checks; a healthy database alone proves none of the latter two.

## Automatic backups

| Data | Mechanism | Schedule and retention | Destination |
|---|---|---|---|
| Postgres | Aura's `backup_postgres` job runs network `pg_dump` | Seeded at `0 1 * * *` in `Europe/Rome`; 14-day rolling retention | Host `AURA_BACKUP_DIR`, mounted at `/backups` in Aura and Postgres |
| The team CRM's database | The same job dumps `aura_crm` as the role that owns it, when `AURA_CRM_DB_PASSWORD` is set | Same night, same retention | `AURA_BACKUP_DIR/aura_crm-YYYYMMDDTHHMMSSZ.dump` |
| Garage objects | Aura's `backup_objects` job copies each bucket through S3, with that bucket's own key | Seeded at `30 1 * * *` in `Europe/Rome`; a deleted or replaced version is kept 14 days, then deleted | Host `AURA_BACKUP_DIR/objects/<bucket>/` |
| ArcadeDB | Native automatic backup scheduler | Every 60 minutes; `maxFiles=60`, tiered hourly/daily/weekly/monthly buckets 24/7/4/6 | Logical Compose volume `aura-arcadedb-backups`, mounted at `/home/arcadedb/backups` |

The seeded Postgres task explicitly uses `Europe/Rome`; inspect the persisted task
if its schedule has been customized. An interrupted dump
is not promoted to the final filename; completed files are named
`postgres-YYYYMMDDTHHMMSSZ.dump`, and the CRM's `aura_crm-YYYYMMDDTHHMMSSZ.dump`. Each
database is dumped on its own: one failing does not stop the other, and the job then
fails. Missed jobs participate in scheduler recovery.

Files uploaded into the CRM (the agent's uploads and attachments) are written to Garage's
`aura-crm` bucket, so `backup_objects` copies them with the other buckets (see Objects).

ArcadeDB reads [backup.json](../docker/arcadedb/backup.json) at startup. Its defaults
apply to every database, including identity databases created later. Native
retention selects archives by time bucket. This is independent of Aura's scheduler
and `AURA_BACKUP_DIR`. Archives have this layout inside the ArcadeDB container:

```text
backups/<database>/<database>-backup-<timestamp>.zip
```

The backup directory must remain relative to the ArcadeDB server root. The
Compose mount provides persistence separately from the live database volume.
See the [native scheduler documentation](https://docs.arcadedb.com/arcadedb/how-to/operations/auto-backup).

### Objects

Garage has no snapshot of its own. Its [backup guidance](https://garagehq.deuxfleurs.fr/documentation/connect/backup/)
is to copy the objects out through S3, and `backup_objects` does that.

It covers the shared bucket, which also holds the shares, the team CRM's bucket (`aura-crm`,
when `AURA_CRM_OBJECTSTORE_ACCESS_KEY` is set), and every identity's own bucket. It reads each
bucket with that bucket's own key, and it never creates a bucket. Each bucket's
backup has this layout:

```text
objects/<bucket>/manifest.json
objects/<bucket>/blobs/<sha256[:2]>/<sha256>
```

Each version of a file is one blob, named by its content and never rewritten. The manifest maps
each key to its versions. It records, for each version:
- the sha256, the size, the MIME type and the user metadata, which carries the file name;
- when a run first saw it;
- when a run found it deleted or replaced.

A run downloads only what changed since the last one. A version deleted or replaced more than 14
days ago leaves the manifest, and its blob is deleted in the same run, so the directory holds the
live files plus 14 days of changes. Because blobs never change, restic or rsync can carry the
directory off-host as it is.

A bucket whose listing fails keeps its manifest untouched, and a file that fails to download
keeps its previous version. The run then records a failure that names both.

## Check the running deployment

```bash
docker compose ps arcadedb aura postgres
docker compose exec -T arcadedb cat config/backup.json
docker compose exec -T arcadedb find backups -maxdepth 2 -type f -name '*.zip'
docker compose logs --since 2h arcadedb
docker compose exec -T aura aura task list
docker compose exec -T aura sh -c 'ls -la /backups/objects/*/manifest.json'
```

Inspect backup timestamps, errors and storage use. Cadence applies while services
are running; it is not a guarantee of a one-hour recovery point through downtime
or repeated backup failures. The latest successful archive determines recoverability.

The configuration file is mounted read-only. Change the host file and restart
the ArcadeDB service to apply deployment-managed changes; do not assume a Studio
edit can persist through that mount.

## Run the four-plane restore drill

From a configured checkout on Linux or WSL, with Docker, Go, Python 3 and curl:

```bash
set -a
. ./.env
set +a
# Host-side object access must use the published port, not the Compose hostname.
export AURA_OBJECTSTORE_ENDPOINT=http://127.0.0.1:3900
bash scripts/restore_drill.sh
```

The script needs Postgres and ArcadeDB credentials plus the configured Garage
bucket, region, access key and secret. Container-only hostnames in environment
values must be replaced with endpoints reachable from the test host. The default
report is `artifacts/production-readiness/dr-report.json`; `AURA_DR_REPORT` selects
another destination.

The drill creates uniquely-named resources and removes them after testing:

1. Dump Postgres and restore into a disposable database, verifying a sentinel.
2. Archive the conversation `runs` directory and restore into a disposable volume.
3. Export, delete and restore two owned Garage fixture objects under a unique prefix.
4. Create a tenant-shaped ArcadeDB database, trigger its native backup, drop that
   test database, restore it from the ZIP, and verify the sentinel checksum.

It does not drop a real identity database or overwrite an operator's document.
It adds temporary fixture data to the relevant stores and cleans up that data.
The ArcadeDB leg proves scheduler discovery and native restore for a newly-created
database; the Garage leg proves fixture recovery rather than a fleet-wide backup.

## Manual Postgres restore

Take a fresh backup before restoring over a live database, then restore the chosen
dump into the running Postgres service:

```bash
docker compose exec -T -e PGPASSWORD="$POSTGRES_PASSWORD" postgres \
  pg_restore -U "${POSTGRES_USER:-aura}" -d "${POSTGRES_DB:-aura}" \
  --clean --if-exists --no-owner --no-acl /backups/postgres-YYYYMMDDTHHMMSSZ.dump
```

## Restore the team CRM

`aura db migrate`, which runs at every `docker compose up`, creates the CRM's role and
database when they are missing. Aura starts a stopped container of a module that is on, so
turn the module off first, and not the containers by hand:

1. In Settings, Modules, turn the CRM off. Wait until this prints nothing:
   `docker compose ps -q aura-crm`.
2. Restore the chosen dump as its own role:

```bash
docker compose exec -T -e PGPASSWORD="$AURA_CRM_DB_PASSWORD" postgres \
  pg_restore -h 127.0.0.1 -U aura_crm -d aura_crm \
  --clean --if-exists --no-owner --no-acl /backups/aura_crm-YYYYMMDDTHHMMSSZ.dump
```

3. Only for a dump from before the CRM in Go (the night of the change, or earlier): it holds 66
   tables the CRM no longer uses. Drop the CRM's own list of what it has already done, so that its
   next start brings the database to the new shape:

```bash
docker compose exec -T -e PGPASSWORD="$AURA_CRM_DB_PASSWORD" postgres \
  psql -h 127.0.0.1 -U aura_crm -d aura_crm -c 'DROP TABLE IF EXISTS aura_crm_migrations'
```

   That start drops those tables for good, and the only copy of them is the dump you restored: keep it.
   It asks for `AURA_CRM_COPIED=1` in `.env`. An installation that went through the change has it. On
   another, add it and run `docker compose up --no-start aura-crm`; without it the CRM does not start,
   and the next update of Aura copies the database and adds it.
4. Turn the CRM on again.

Step 3 was measured on 2026-12-30, on Postgres 18.7 with synthetic records: without it the restored CRM
starts with all its records and the 66 tables stay; with it they go, and the records are all there.

The rest was measured on 2026-12-05 in a cloud container, on Postgres 18.7 and the CRM Aura had then, Relaticle 3.14.1:
- the nightly job dumped five records written through MCP;
- both containers were then removed, and the dump was restored into a new Postgres,
  where `aura db migrate` had made the role and database, in 1.7 s;
- Relaticle on the restored database read every record, the deal's stage and the same
  person.

## Restore objects

```bash
# What the latest backup held:
docker compose exec -T aura aura objectstore restore
# What was there at a moment in the last 14 days:
docker compose exec -T aura aura objectstore restore --as-of 2026-10-13T23:00:00+02:00
# One bucket:
docker compose exec -T aura aura objectstore restore --bucket aura-<identity-id>
docker compose exec -T aura aura objectstore restore --bucket aura-crm
```

The restore puts back every version that was live at `--as-of` and whose key the bucket no
longer holds:
- It never overwrites a key, so it cannot roll back a file that was changed. The older blob stays
  on disk for 14 days, and the manifest says which key it belonged to.
- It checks each blob's sha256 before writing it.
- It writes back the MIME type and the file name.
- An identity's bucket or key that Garage lost is put back first, from the credential row in
  Postgres. The shared bucket and the CRM's are put back by `garage-bootstrap`, from `.env`, at
  every `docker compose up`: without them the restore fails and names the bucket. On a new
  Garage volume that is enough. A Garage that still runs remembers a key it deleted and refuses
  to import its ID again (`KeyAlreadyExists`): there, generate a new CRM key pair in `.env`
  (`GK` and 24 hex characters, and a 64-hex secret), run `docker compose up -d`, which re-runs
  the bootstrap and recreates Aura and the CRM with the new key, then restore.

The output gives the counts restored, already present and failed, and the command exits non-zero
on any failure.

After a host loss:
1. Restore Postgres first, because the credential rows name the buckets and keys.
2. Start the stack.
3. Restore the objects **as of a moment before the loss.** The first nightly run after a wipe
   finds every bucket empty and records every file as deleted. The files stay restorable for 14
   days from that run.

## Restore an existing memory archive for inspection

Use ArcadeDB's root-only server API to restore into a **new database name**. The
target must not exist. The Compose deployment explicitly enables local archive
URLs for this administrative operation. Example request body:

```json
{
  "command": "restore database aura_restore_check file:///home/arcadedb/backups/<database>/<archive>.zip"
}
```

Submit it to `POST http://127.0.0.1:2480/api/v1/server` using root authentication.
Verify the restored schema, record counts, historical facts and required queries
before planning a production cutover. Keep the source archive. Restoring under a
test name does not rebind an Aura identity or change its credential mapping.
See [native restore](https://docs.arcadedb.com/arcadedb/how-to/operations/restore).

## Recovery scope

The two database backups and the object backup are not a complete appliance backup. Preserve
separately:

- Garage's configuration. Buckets and keys are rebuilt from Postgres, and the objects from
  `AURA_BACKUP_DIR/objects`.
- Persistent workspace files and required Aura runtime files beyond `runs`.
- Deployment `.env`, Compose overrides and service configuration, using protected
  storage. Existing encrypted records and derived credentials need their original keys.
- Required integration state and credentials, and the images or immutable image
  references needed to recreate the deployment.

Copy recovery material off-host. A separate Docker volume on the same disk does
not protect against loss of that disk, and neither does `AURA_BACKUP_DIR` on the
appliance's own disk. The four stores are not captured as one globally consistent
snapshot, and the drill does not claim that they are. The objects are copied half an
hour after the Postgres dump, so a file uploaded in between is in one and not the other.

Archives retain the state captured at their creation. An older restore can therefore
contain records deleted later; validate the intended recovery point and subsequent
erasure requirements before using it as live state.

## Measured result

[Validation evidence](launch-validation-2026-09-07.json) records:

- Four-plane drill: **4/4 passed**, including checksum and cleanup checks.
- An existing scheduled operator-memory archive: ZIP CRC valid; restored into a
  disposable database with **93 entities, 75 facts, 40 mentions, and one closed
  historical fact**. The live database and source archive were unchanged.

The fixture drill's summed restore operations took 3,570 ms and its largest
fixture-to-backup interval was one second. These measurements describe the small
test workload. They are not production RPO/RTO commitments, a full host-loss drill,
or proof of every tenant's complete semantic behavior after recovery.
