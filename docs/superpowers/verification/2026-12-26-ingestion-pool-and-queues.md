# Ingestion as a pool, queues, and fixed costs per person (2026-12-26)

**Question:** what replaces one resident ingestion process per registered person, what a queue
costs on Postgres against Redis, and which costs per person the load run of
`2026-12-26-concurrent-people.md` did not show.

**Stack.** The same as that file: a 4-core, 16 GB host, Aura at `3fdc652b6`, cloud
configuration, embeddings on an off-stack stand-in, and 17 identities.

## 1. Ingestion: a one-shot run against a resident process

Today `internal/ingestsupervisor` keeps one `python -m ingest.app` per identity, with
`AURA_INGEST_LIVE=true`. The same program has a catch-up mode, `AURA_INGEST_LIVE=false`
(`services/ingest/app.py`, `_catch_up`). That mode runs one reconcile pass over the bucket,
audits bucket against index, and exits with 0 only if nothing is missing.

**Method.** The catch-up mode ran inside the `aura-ingest` container:
- with each identity's own environment, read from its live process;
- on a copy of that identity's CocoIndex state (`coco.db`);
- writing to the identity's real ArcadeDB database, through the same idempotent upserts the live
  process makes.

RSS was sampled every 0.2–0.25 s.

| Run | Wall time | Peak RSS | Result |
|---|---|---|---|
| Resident live process, idle | always on | about 150 MiB each; 17 held the container at 2.0–2.3 GiB | n/a |
| One identity (9 objects), state up to date, 4 runs | 0.88–0.99 s | 138 MB | exit 0, audit 9 of 9 |
| Python and CocoIndex imports alone | 0.20 s | n/a | n/a |
| The same identity from an empty state: 9 documents extracted and embedded again | 6.9 s | 282 MB | exit 0, audit 9 of 9 |
| All 17 identities, 4 at a time | 6.0 s in all; 1.3 s on average per run, at most 2.4 s | 567 MiB in all | 17 of 17 exit 0 |
| All 17 identities at once | 5.1 s in all; 4.7 s on average per run | 2,174 MiB in all | 17 of 17 exit 0 |

**Reading.**
- With 4 runs at a time, the memory is that of 4 processes, whatever the number of people.
- A pass over 100 people at the measured 1.3 s per run would take about 33 s. Today's full pass
  is every 30 minutes (`AURA_INGEST_FULL_PASS_SEC=1800`). That figure is extrapolated, not
  measured at 100.

## 2. Queue: Postgres against Valkey on this host

**Postgres** (`aura-postgres`, the stack's own image, a disposable `aura_qbench` database, since
dropped):
- A 200,000-row job table with a partial index on queued rows.
- Each transaction claims with `FOR UPDATE SKIP LOCKED`, sets the lease and the attempt, then
  marks the job done.
- Measured with `pgbench -T 10` while the stack ran. Durable, with fsync on.

| Clients | Claimed and completed per second | Average latency |
|---|---|---|
| 1 | 1,806 | 0.55 ms |
| 8 | 5,899 | 1.36 ms |
| 32 | 6,486 | 4.93 ms |
| Enqueue, 8 clients | 26,538 | 0.30 ms |

**Valkey 8** (`valkey/valkey:8-alpine`, no network, default settings, so no AOF):

| `valkey-benchmark -c 8 -n 200000` | Per second |
|---|---|
| LPUSH | 163,399 |
| RPOP | 149,031 |
| A Lua claim (RPOP plus ZADD of the lease) | 161,160 |

**Load at 100 people, estimated (not measured):**
- uploads, scheduled runs and their retries come to well under one job a second;
- Postgres covers that about a thousand times over, Valkey about a hundred thousand times.
- Valkey's figures come without persistence. With `appendonly yes` it would be slower and still
  far above the need. That was not measured.

## 3. Fixed costs that `docker stats` does not show

| Cost | Measured |
|---|---|
| `containerd-shim` per running container | 12.2 MiB; 86 shims held 1,050 MiB |
| Containers per person | a box and its egress proxy; while the browser is used, a browser box and its egress proxy. 35 egress proxies ran for 18 boxes and 17 browser boxes |
| Browser boxes after use | 17 were still running 18 minutes after the load ended, at 72 MiB each (1,225 MiB). Chrome closes after 180 s idle (`browserIdleClose`, `internal/sandbox/usersandbox/browser_admission.go`), but its box keeps running |
| ArcadeDB | 480–634 MiB with 17 identities, under a 3 GiB limit. Each identity has two databases, memory and documents. 200 databases were not measured |
| Aura CPU per turn, from peak samples | about 1.1 CPU-seconds at 8 people and about 2.2 at 16. No profile was taken. **Corrected the same day** by `2026-12-26-aura-cpu-profile.md`: the peaks were 16 sign-ins at once, and the cost per turn is flat |
| Postgres pool | `defaultMaxConns = 10` (`internal/db/db.go`); no env knob sets it |

## What this does not prove

- **Small corpora.** The largest identity had 9 objects. A full pass lists the bucket and reads
  every object's head, so its cost grows with the object count. 1,000 documents per person were
  not measured.
- **A real embedder or model.** The stand-in answers at once. A real embedder adds its own
  latency to a run from an empty state.
- **Only one-shot runs.** The catch-up runs were launched by hand, not by the supervisor. How
  long a new upload waits to be indexed under a pool was not measured.
- **Queue figures are synthetic.** They come from this host, with a synthetic job and nothing
  else contending, so they show orders of magnitude, not Aura's own queue. Valkey ran without
  persistence.
- **No 100-person run.** Every figure at 100 is extrapolated from 17 identities.
