# Limits sized from the host (2026-12-26)

**Plan:** `docs/superpowers/plans/2026-12-26-host-sized-limits.md`.

**Stack:** the appliance stack in this session's container (`/home/user/aura-stack`), 4 cores and
15 GiB, 41 identities. Aura built from `e87f09b16` with a pprof listener added by an overlay
(`aura:hsl-t1`), under 3 CPUs and 3 GiB so nothing is refused while the cost is measured, with
`AURA_AGUI_RUN_MAX_LIVE=40` and `AURA_SANDBOX_BROWSER_MAX_ACTIVE=20`. The stand-in model answers
every completion after 10 s; a turn is three rounds (memory recall, document search, a shell
command and the browser tools; the browser opens a page; a final answer). The lab VM cannot be
reached from this session.

## Task 1: what an active person and an idle half hour cost

### An idle half hour

32 minutes from the cgroups, `ghcr.io/chetto1983/aura:edge` built from `972e8d168`, Aura started
at 18:30:40 and measured from 18:32:42, nobody active, % of one core:

| | Aura | ArcadeDB | Postgres | Total |
|---|---|---|---|---|
| average | 3.30 | 4.67 | 2.91 | 10.88 |
| median minute | | | | 10.47 |
| highest minute (18:39:42-18:40:42) | 6.07 | 11.33 | 2.97 | 20.38 |
| lowest minutes (18:58, 19:01, 19:03) | 2.0-2.1 | 1.5-1.7 | 2.6 | 6.2-6.3 |

Two minutes of 32 were above 15 %. Every minute above 12 % holds a run of the memory embedding
backfill (`memory embed backfill` logged at 18:31, 18:36, 18:41, 18:47, 18:52, 18:58, 19:03), a
cron sweep every 5 minutes plus its run time over each of the 41 ArcadeDB databases: ArcadeDB goes
from 1.5-2 % to 5-11 % in that minute. Every 10 minutes the first-party MCP grants are renewed (164
at 18:36 and 18:46), which costs Postgres nothing visible. The 23.8 % minute of the idle-cost gate
is the same sweep. No minute shows the spread full replays of the projection: the half hour holds
one whole cycle of them.

The sweep leaves no span: since idle-cost Task 3 a call with no parent span sends none, and a
cron sweep starts none (Tempo held only Docker API calls for 18:35:42-18:36:42). The cause is read
from the logs and the timing, not from a profile.

### An active person

Aura at idle: 62 MiB RSS, 24 MB of in-use heap after a GC, 120 goroutines.

| Active at once | Turns in the steady phase | Turn p50 / p95 | Aura CPU-s a turn | RSS mid-steady | In-use heap after GC | Goroutines |
|---|---|---|---|---|---|---|
| 1 | 4 in 134 s | 34.2 / 34.7 s | 1.58 (mostly background) | 109 MiB | 47 MB | 142 |
| 8 | 32 in 145 s | 35.4 / 37.5 s | 0.47 | 101 MiB | 35 MB | 300 |
| 16 | 57 in 156 s | 38.3 / 46.4 s | 0.37 | 153 MiB | 44 MB | 451 |

A live run costs about 6 MiB of RSS and 20 goroutines; 16 at once kept Aura at 0.13 cores.

**The peak is the sign-in, not the turns.** Sampled each second over a 16-person run, Aura's
anonymous memory had a median of 154 MiB and a maximum of 1,964 MiB, all of it in the first 70
seconds, while the 16 people signed in. Sixteen sign-ins alone, with no turn, took it from 140 to
1,187 MiB, each in 3.0 s. Authula verifies a password with argon2id at 64 MiB
(`core/services/argon2_password_service.go`, v1.52.0): 16 at once hold 1 GiB, and the garbage
collector lets the heap double before it runs. This is what killed Aura at 16 people under its
768 MiB limit (`2026-12-26-concurrent-people.md`).

**Not proven:** more than 16 live runs; a real model, whose answers are longer; sign-ins spread
over time, as people arrive in an office; the cost of the embedding backfill at 100 identities,
which grows with them.

## Task 2: the delegation loops wake on work

Aura built from `6aa8de4fd` (`aura:hsl-t2`, pprof overlay), migration 0198 applied by
`aura-migrate`, same caps.

| | Before (`e87f09b16`) | After (`6aa8de4fd`) |
|---|---|---|
| Aura, 60 s CPU profile at idle | 2.32 CPU-s | 0.73 CPU-s |
| the claim loop | 0.26 | 0.01 |
| the fan-out wake | 0.21 | 0 (not sampled) |
| the resume observer | 0.21 | 0 (not sampled) |
| the per-identity passes, all loops | 0.81 | 0.05 |

A cockpit turn of persona21, "DELEGA hsl21", with the stand-in model at 0.5 s a completion:
- the job written at 19:38:40.285; the worker's first completion answered at about 19:38:42.2,
  so it was claimed and asked the model about 1.4 s after it was written, its setup included;
- the job `succeeded` at 19:38:42.363 and the report was in the conversation at 19:38:42.357;
- the parent's continuation, "Sotto-compito fatto.", at 19:38:44.367, about 2 s after the report.

**Not proven:** a worker's pause answered from the cockpit (the resume observer's wake is covered
by the trigger's `db_integration` test only), a fan-out of several workers, the lab VM.

## Task 3: Aura's memory under a sign-in burst

Aura built from the Task 3 tree (`aura:hsl-t3`, pprof overlay) under today's appliance caps,
1 CPU and 768 MiB, no override: `AURA_AGUI_RUN_MAX_LIVE` and `GOMEMLIMIT` unset. At boot:
`limits sized from memory memory_bytes=805306368 container_limit=true
go_memory_limit_bytes=724775731 password_slots=1 max_live_runs=32`.

| | Before (3 CPUs, 3 GiB, Task 1) | After (1 CPU, 768 MiB) |
|---|---|---|
| 16 sign-ins at once, Aura's RSS at most | 1,187 MiB, 3.0 s each | 249 MiB, p50 1.18 s, max 1.58 s |
| 25 people active, 180 s, Aura's RSS at most | not tried (killed at 16 under 768 MiB) | 302 MiB, p95 229, p50 124 |
| 25 people: turns, failed, 503 | | 147 steady and 25 warm-up, 0 failed, 0 refused |
| 25 people: turn p50 / p95 | | 33.7 s / 42.2 s (three 10 s rounds) |
| 25 people: Aura's CPU over the run | | 0.17 of a core |
| restarts, OOM | | 0, false |

- One hash at a time made each sign-in faster: 16 hashes in parallel on 1 CPU contended for it.
- The browser was refused past the third open one ("the 3 browsers this host admits"), 191 times
  in the run: those turns did less work, so 25 people with a browser each is Task 4's run.
- A first 25-person run, started within a minute of the 16 sign-ins, met Authula's rate limit
  (30 credential attempts a minute from one address, `AURA_AUTHULA_RATE_LIMIT_MAX`): 11 sign-ins
  got 429. An office behind one address that signs 30 people in within a minute meets it too.
- Decision 4: 25 people fit today's 1 CPU and 768 MiB, so the installer keeps writing no
  `AURA_CPUS` or `AURA_MEM_LIMIT`.

**Not proven:** a real model, whose turns are longer and whose replies are larger; 25 browsers;
the lab VM; a host with cgroup v2 (this one is v1; v2 is covered by unit tests only).

## Task 4: browser admission and the Postgres pool

Aura built from the Task 4 tree (`aura:hsl-t4`), same 1 CPU and 768 MiB. Browser admission at
boot: `max_active=13` on this 15.7 GiB host (half of it over 600 MiB), where it was 3 (over the
2 GiB cap).

| 25 people active, 180 s, each turn opening the browser | Task 3 (3 browsers) | Task 4 (13 browsers) |
|---|---|---|
| steady turns, failed | 147, 0 | 113, 0 |
| turn p50 / p95 | 33.7 s / 42.2 s | 43.7 s / 55.8 s |
| browser refused | 191 | 68 |
| Aura's RSS at most / p50 | 302 / 124 MiB | 308 / 123 MiB |
| host memory used (`free`), at most | | 9.1 GB, from 4.3 GB before the run |
| restarts, OOM | 0 | 0 |

- 13 browsers open at once added about 4.8 GB to the host, about 370 MiB each with what they made
  Aura and the boxes do: inside the 600 MiB admission counts.
- The turns are longer because a browser now opens a page in most of them.
- The Postgres pool, sampled every 2 s for a minute during Task 3's run: Aura's `aura_app`
  connections at 12 to 22, all idle but for one active in two samples. `AURA_DB_MAX_CONNS` is not
  built.

**Not proven:** 25 browsers at once (the host admits 13); a real model; the lab VM; a host where
the rest of the stack holds more than this one's 4.3 GB.
