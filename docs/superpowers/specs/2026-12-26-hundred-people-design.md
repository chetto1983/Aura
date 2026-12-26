# One installation for 100 people (design, 2026-12-26)

**Goal (operator, 2026-12-26):** at least 100 people on one Aura installation.

**Out of scope:** a shared SaaS with several replicas. Its points are listed at the end so that
nothing here closes them off, but no plan starts on them.

**Evidence:**
- `docs/superpowers/verification/2026-12-26-concurrent-people.md`: 16 people active at once;
- `docs/superpowers/verification/2026-12-26-ingestion-pool-and-queues.md`: a one-shot ingestion
  pool, Postgres against Valkey, and the fixed costs per person.

## What limits it today

| Limit | Grows with | Measured | At 100 people |
|---|---|---|---|
| Ingestion: one resident Python process per identity | registered people | about 150 MiB each, idle too | about 15 GiB, extrapolated |
| Aura's own cap, 1 CPU and 768 MiB | active people | full at 8 active; the process is killed at 16 | n/a |
| Aura's memory | active people | about 80 MiB per active person | about 2.3 GiB at 25 active, extrapolated |
| Browser boxes left running after Chrome closes | people who used the browser in the last 30 min | 72 MiB, plus two shims and an egress proxy, each | about 10 GiB if all 100 used it within 30 minutes, extrapolated |
| `containerd-shim` | running containers | 12.2 MiB each | about 2.4 GiB for 200 containers, extrapolated |
| Browser admission | host memory | 3 on 16 GB; each browser used 0.2–0.6 GiB | too few |
| Postgres pool | n/a | 10 connections, no env knob | n/a |
| Adding a person | n/a | needs a live Telegram bot | blocks onboarding without Telegram |

## The ecosystem: how industrial projects do it

These projects were read on 2026-12-26 from shallow clones, without running their code:
- Dify `6c17473e`, RAGFlow `229eb4d` (plus v0.25.0 `a33d073`), Onyx `b384c53`;
- Open WebUI `8f8ff29`, n8n `869534c3`;
- River `33eb4bc`, asynq `b40eda4`, Hatchet `b97bde3`, pgmq `85461cc`;
- antirez/macchinazero `a0c02ee`.

**No project keeps a resident ingestion process per user.** They share a pool fed by a queue:
- **Dify:** Celery with 4 workers by default.
- **RAGFlow:** an ingestor with K workers, K = 1 by default, on NATS JetStream; it left Redis
  streams after v0.25.0.
- **Onyx:** fixed Celery pools, with a fresh child process for each fetch attempt
  (`backend/onyx/background/indexing/job_client.py:255-265`). Its `SIZING.md` puts about 200
  users on one node with 8 vCPU and 32 GiB.

**The queue's brand matters less than how it recovers.** What works everywhere is the same set:
- job state in the main database;
- ack after the job completes;
- a lease with a heartbeat, a cap on deliveries, and a reconciler.

Each project's version:
- RAGFlow v0.25.0 on Redis streams re-read only its own consumer's pending entries, so a lost
  consumer's jobs stayed stuck (`rag/utils/redis_conn.py:446`).
- Onyx is moving its coordination out of Redis fences into Postgres
  (`tasks/docprocessing/utils.py:37`).
- n8n's newest scheduler claims rows with `FOR UPDATE SKIP LOCKED` and a fencing epoch, on every
  main process, with no leader (`cli/src/scheduling/durable-scheduler.ts`).
- Open WebUI claims due automations the same way (`models/automations.py:518-583`).

**Fairness between people has to be built.** Dify's cloud edition parks a tenant's batches while
one of them runs (`core/rag/pipeline/queue.py:25`). Onyx and RAGFlow OSS have none.

**Redis is where several replicas need pub/sub:**
- **LibreChat:** resumable streams with sequence numbers and replay, leader lease, per-user run
  slots.
- **Open WebUI:** socket.io across replicas.
- **n8n:** multi-main leader.

On one host the same projects run without it, or have an in-memory fallback.

**Macchina Zero** keeps no state in its workers. Every change is one atomic script in the one
store, and its caches are checked against a revision. Its chat is polled and resumes from a
stored position.

### LibreChat / Hermes

- **LibreChat** (`9470709`):
  - Uploads are embedded by a separate shared `rag_api` service, called synchronously
    (`packages/api/src/files/rag/upload.ts:113-175`).
  - Schedules are claimed per row in the database with a 5-minute lease
    (`packages/data-schemas/src/methods/schedule.ts:1608-1630`).
  - The leader lease in Redis (`packages/api/src/cluster/LeaderElection.ts`) gates only sweeps.
  - Taken: one shared service for many users; row claims for schedules.
  - Left: its Redis stream manager (`GenerationJobManager.ts`, 11.6k lines), which a single
    process does not need.
- **Hermes** (`2deea738`):
  - It is single-owner. A turn is a thread, without a cap by default.
  - The Telegram poller is locked per token.
  - Cron fires are claimed with a 300 s TTL.
  - Taken: the per-token lock, which Aura already has in effect with one process. Nothing for
    ingestion.

## Decisions

1. **Postgres remains the only queue and lock store. Redis is not added.**
   - Measured on this host, `SKIP LOCKED` claim-and-complete reached 5,899 jobs a second with 8
     clients, durable.
   - The estimated need at 100 people is under one job a second.
   - A job enqueued in the same transaction as the write that causes it needs no outbox.
     Recovery has to be written whatever the broker.
   - ArcadeDB's Redis protocol has no expiry, scripts or transactions, so it cannot hold a lease.
   - Redis comes back for discussion only with a second replica that needs pub/sub. Postgres
     `LISTEN/NOTIFY` with a stored event log (n8n's durable event log) is the first candidate
     even then.
2. **Ingestion becomes a pool of one-shot runs.**
   - The supervisor no longer keeps a live child per identity. It runs the existing catch-up
     mode (`AURA_INGEST_LIVE=false`), K at a time, for the identities that have work.
   - Measured: 17 identities, 4 at a time, in 6.0 s and 567 MiB.
   - Each run stays a child process with the identity's own credentials, as today
     (`ProcessSpec`). Isolation between people does not change, and a bad document still takes
     down only its own run.
3. **The queue for ingestion is `aura.object_changes`, which already exists.**
   - Aura appends a row and sends `NOTIFY aura_object_changes` in the same transaction as each
     Put, Copy and Delete (`internal/objectstore/changes_pg.go`, migration 0174).
   - An identity has work when it has rows past the position its last successful run covered, or
     when its full pass is due.
   - The supervisor reads the highest `seq` before it launches. When a run exits 0, that position
     is recorded as covered.
   - One run per identity at a time (Dify's rule), so a burst of uploads becomes one run, not
     many.
   - No new job table, unless the plan finds that the position needs one. That is a question for
     the plan, answered by reading `changes_pg.go` and migration 0174.
4. **Aura's limits follow the host.**
   - `AURA_CPUS` and `AURA_MEM_LIMIT` are written by the installer from the host's cores and
     memory, not left at 1 CPU and 768 MiB.
   - `compose.yaml` forwards `AURA_SANDBOX_BROWSER_MAX_ACTIVE`.
   - Browser admission counts the memory a browser was measured to use, not its 2 GiB cap.
   - Postgres's pool gets a knob and a default sized for the number of scheduled runs.
5. **A browser box stops when its Chrome closes**, instead of waiting for the box's 30-minute idle
   TTL.
6. **Adding a person does not need Telegram.** Onboarding accepts another recovery path. The
   operator chooses which (question 2).

## Plans, in order

Each plan has at most six tasks, each task is checked on the lab VM, and each plan is pushed
before the next starts.

1. **ingest-pool** (decisions 2 and 3): the supervisor's pool, the covered position, the full pass
   on a timer, and K from the host.
   - Live gate: an upload indexed within 10 s at p95 while 4 runs are busy.
   - Memory gate: ingestion stays under 1 GiB with 100 identities.
   - The audit still finds nothing missing.
2. **host-sized-limits** (decisions 4 and 5).
   - Split on 2026-12-26 after an idle measurement (`verification/2026-12-26-idle-cost.md`): the
     plan idle-cost first removes the idle work and takes decision 5, then this one sizes the
     limits on what is left.
   - Aura's CPU per turn, profiled on 2026-12-26 (`verification/2026-12-26-aura-cpu-profile.md`):
     it does not grow with the people at once (0.08 cores of background plus 0.18 CPU-s a turn).
     The earlier 1.1 and 2.2 CPU-s were `docker stats` peaks of 16 sign-ins at once. What grows
     is the projection replay of every stored turn every minute: it becomes incremental, and the
     request budget stops recounting every token with tiktoken on every round.
   - First, a heap profile per active person.
   - Then the installer's sizing, the forwarded knobs, the browser box stop and the pool size.
3. **onboarding-recovery** (decision 6), plus Aura's trust of the host's CA bundle for the calls
   it makes out.
4. **load-100**, the acceptance:
   - 100 identities provisioned; 25 active at once, with a stand-in model at 10 s a round;
   - uploads during the run; a host of 8 cores and 32 GB, the lab VM if it is that size;
   - measured there: ArcadeDB with 200 databases, Postgres connections, the shims.
   - **Gates:** no OOM, Aura's overhead under 2 s at p95, host memory under 75%, ingestion latency
     inside plan 1's gate.

## Not for one host: the SaaS points, read, not built

All of them stay on Postgres (decision 1):
- a tenant layer above identities;
- per-identity serializations, such as the document trash, as transaction-level advisory locks;
- the search cache checked against a revision;
- turns in progress as a stored event log with sequence numbers, which LibreChat's and n8n's
  replay protocol confirms;
- a TTL lease row for the Telegram poller (River's `river_leader`);
- the scheduler's claim re-checking `next_run_at`;
- boxes on a pool of nodes;
- ArcadeDB databases spread by identity;
- quotas per company.

## Questions for the operator

1. The host size for 100 people. Measured fixed costs and the extrapolation point to 8 cores and
   32 GB. Onyx sizes about 200 users there. Is that the target machine, or must it fit 16 GB?
2. The recovery path without Telegram: an operator reset, printed backup codes, or mail?
3. How much delay before a new upload can be searched? Today's live process indexes at once.
   Plan 1 gates at 10 s at p95.
