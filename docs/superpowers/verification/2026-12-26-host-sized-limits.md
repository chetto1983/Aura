# Limits sized from the host (2026-12-26)

**Plan:** `docs/superpowers/plans/2026-12-26-host-sized-limits.md`, deleted at the close; read it from git (ROADMAP, "Closed plans").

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
  Aura and the boxes do. **But no page loaded in this run**: every navigation failed on this
  network's TLS proxy (`ERR_CERT_AUTHORITY_INVALID`), so these are Chromes started on an error
  page. The Task 4 review found it; the measurement with pages that load is below.
- The turns are longer because a browser now opens a page in most of them.
- The Postgres pool, sampled every 2 s for a minute during Task 3's run: Aura's `aura_app`
  connections at 12 to 22, all idle but for one active in two samples. `AURA_DB_MAX_CONNS` is not
  built.

**Not proven:** 25 browsers at once (the host admits 13); a real model; the lab VM; a host where
the rest of the stack holds more than this one's 4.3 GB.

### Browsers rendering real pages

A measurement-only sandbox image (`FROM aura-sandbox:edge`, `ENV AGENT_BROWSER_IGNORE_HTTPS_ERRORS=1`,
never pushed) let the browsers through this network's TLS proxy, and the stand-in model opened
Wikipedia ("Italy"), BBC News, GitHub Trending, la Repubblica and the Guardian in turn. 25 people
for 180 s, each browser box's RSS plus shared memory (cgroup `total_rss + total_shmem`) every 3 s:

| | |
|---|---|
| pages loaded | 41 (64 refused past the 13th browser; 26 failed to start, below) |
| browser boxes seen | 8 at once at most |
| per box, at most | mean 452 MiB, p50 486, max 553 |
| host memory used | 4.25 GB before, 8.2 GB at most |
| turns | 106 steady, 0 failed, p50 46.7 s, p95 54.2 s |

600 MiB holds for these pages, one tab each, three minutes. Not measured: webmail, office suites,
several tabs, a long session.

**Found, and fixed in `50a3facd3`:** after the browser boxes were removed by hand (`docker rm`), 26 opens failed
with `launch egress sidecar: joining network namespace of container: No such container`, a recreate
of Aura included: the identity's egress sidecar still pointed at the removed box. Nothing in Aura
removes a box that way, but a box lost another way would leave its owner without a browser. Resolve
now replaces a sidecar that shares another box's namespace; `TestEgress_ASidecarLeftByAGoneBoxIsReplaced`
(docker_integration, live dockerd) fails without the fix. On the stack, with the stale sidecars
still there: 48 opens failed that way on `aura:hsl-t6` between 20:00 and 21:00 UTC, none on the fixed
`aura:hsl-t7`, which opened 137 pages from 21:09 on.

## Task 5: the gate

Aura built from the tree after the Task 4 review (`aura:hsl-t5`), 1 CPU and 768 MiB.

| | 1 person | 25 people, the browser failing on the proxy | 25 people, real pages |
|---|---|---|---|
| steady turns, failed | 5, 0 | 78, 0 | 106, 0 |
| turn p50 / p95 | 36.2 / 41.6 s | 74.3 / 92.8 s | 46.7 / 54.2 s |
| Aura's RSS at most | 183 MiB | 304 MiB | |
| 503, restarts, OOM | 0 | 0 | 0 |

- **No OOM, no 503, no failed turn: met.**
- **Aura's overhead under 2 s at p95: not met.** Model time is 30 s a turn (three 10 s rounds). At
  25 people the turn's p95 is 12.6 s above one person's. Per container during the real-pages run
  (`docker stats`, every 3 s, share of one core):

  | container | mean | max |
  |---|---|---|
  | aura-llama-embed | 156 % | 293 % |
  | browsers, together | 64 % | 233 % |
  | aura-arcadedb | 55 % | 143 % |
  | aura-crm-scheduler | 46 % | 62 % |
  | boxes, together | 25 % | 222 % |
  | aura | 18 % | 95 % |

  On the gate's 25-person run the tools' p50 were document_search 18.0 s, memory_recall 10.4 s,
  shell_exec 18.6 s, browser_open 0.4 s. Both searches embed their query on the CPU embedder, which
  held 1.6 of the host's 4 cores on average. The time is the host's CPU spent on embedding and
  browsers, not Aura's process, which stayed under a fifth of a core. The first 25-person run, with
  13 browsers spinning on the proxy's error page, was slower still.
- The CRM's scheduler holds half a core with nobody using the CRM.

### The gate without the embedding cost

Embeddings are to run on a GPU (operator, 2026-12-26), so the gate ran again with a stand-in model
that skips the two calls that embed (document_search and memory_recall). Each turn is still
three 10 s rounds: shell_exec and tool_search, browser_open on a real page, the answer. Aura built
from `50a3facd3` (`aura:hsl-t7`), 1 CPU and 768 MiB, the measurement-only sandbox image that
ignores the proxy's certificate.

| | 1 person | 25 people, run a | 25 people, run b |
|---|---|---|---|
| steady turns, failed | 6, 0 | 100, 17 | 126, 0 |
| turn p50 / p95 | 32.5 / 45.4 s | | 38.5 / 45.1 s |
| Aura's RSS at most | 186 MiB | 284 MiB | 349 MiB |
| 503, restarts, OOM | 0 | 0 | 0 |
| host memory used at most | | 13.5 GB, then no sample | 10.9 GB |

- **Run b meets the gate.** The 25-person turn p95 is 0.3 s under one person's, and no turn failed.
  The p50 is 6 s higher. The tools account for some of it: at 25, shell_exec p50/p95 were 0.9/1.7 s
  (0.4/0.6 s alone) and browser_open 1.5/13.6 s (0.4/3.1 s alone), with 13 Chromes sharing 4 cores.
  The rest is not attributed. The single-person baseline is 6 turns, so its p95 is its slowest turn.
- **Run a froze the host.** Host memory went from 10 to 13.5 GB of 16 in about 10 s, the
  sampler stopped, and for 4.5 minutes no request reached the stand-in model. 17 turns ran out
  their 300 s stream deadline. Aura was not killed, and no container was OOM-killed. The 13 browsers
  held about 5 GB throughout, so they did not cause the jump. Run b sampled every container's
  memory every 2 s and peaked at 10.9 GB: browsers 6.25 GB, ArcadeDB 1.0 GB, everything else
  under 0.45 GB each. It did not reproduce the jump.
- **Run a's freeze was not the stack's.** The session's final review was compiling and running
  `go test -race` and golangci-lint on the same machine. Go's build cache got 180, 132 and 202
  files written in the minutes 21:14, 21:15 and 21:16, and golangci-lint's cache 229 at 21:16.
  Neither got a file until 21:21, when the host came back. The containers' memory did not add up
  to the jump: the 2.7 GB the host gained between 21:16:24 and 21:16:36 was outside the browsers.
- Aura's CPU was 0.25 cores on average in run a (`docker stats`), against 1.0 for the browsers
  together and 0.9 for the embedder still serving turn recall.

**Reproduced from a cold stack, 22:15 to 22:27 UTC.** dockerd and every container restarted,
133 stopped boxes, browsers and sidecars left from earlier runs, `aura:hsl-t8`, the same stand-in
model and load. Every 2 s, written and synced before the next, `/proc/meminfo`, every container's
memory by kind, and the top host processes by RSS:

| | 25 people, cold stack |
|---|---|
| steady turns, failed | 118, 0 |
| turn p50 / p95 | 43.6 / 55.1 s |
| Aura's RSS at most | 265 MiB |
| host memory available at least | 5.1 GB of 16 |
| 13 browsers, at most | 6.4 GB |
| 26 shell boxes together, at most | 63 MiB |

At the lowest point the host's anonymous memory was 9.1 GB, about what the containers held
together: nothing outside them. An admission that counted shell boxes would count 63 MiB.

Not proven: run a's cause, beyond timing. The sampler stopped with the freeze, so the Go
processes' memory was never read. Also not proven: a real model, whose shell commands may hold more
than a hash of 40 MB; cgroup v2; the lab VM.

### Idle, a whole 30-minute cycle

`aura:hsl-t8` (built from `16baac4de`), the normal sandbox image, no load and no browser open,
measured from two minutes after the deploy, 21:38 to 22:08 UTC, per minute from each container's
cgroup CPU counter.

| | Aura | ArcadeDB | Postgres | together |
|---|---|---|---|---|
| mean over 30 minutes, share of one core | 2.3 % | 5.3 % | 1.6 % | 9.1 % |
| highest minute | 5.4 % | 14.5 % | 2.0 % | 21.7 % |

- **Idle under 0.15 cores over a whole cycle: met**, at 0.09. The cycle includes the spread full
  replays idle-cost did not measure.
- Three minutes in thirty passed 15 % (15.3, 20.2 and 21.7 %). ArcadeDB led each, at more than
  twice Aura's share. No minute was traced; which reads they
  were is not known.

## Close

The gate is met on run b, the cold-stack run and the idle cycle. Run a froze when the session's
own Go build and lint ran on the stack's machine.

Owed: the E2E of Tasks 2 to 4 on the lab VM, which this session could not reach; a cgroup v2
host;
the CRM's scheduler, half a core with nobody using the CRM; ArcadeDB's idle minutes.

