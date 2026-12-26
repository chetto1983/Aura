# How many people one installation serves (2026-12-26)

**Question:** how many people can use one Aura installation at the same time, and what limits
it first.

**Stack.** The appliance stack of `docs/superpowers/verification/2026-12-25-default-stack-ram.md`:
- the same 4-core, 16 GB host;
- the Aura image built at `3fdc652b6`;
- `compose.yaml` with `compose.cpu.yaml`.

The cloud configuration of that file's second run:
- **Speech** (STT and TTS) is routed to cloud models, so Aura stops `aura-stt` and `aura-tts`.
- **Embeddings** go to an off-stack OpenAI-compatible stand-in.
- **`aura-llama-embed`** was stopped by hand for the second series. In the first series it ran,
  at about 0.4 GiB.

## Method

**People:**
- 16 identities, `persona01` to `persona16`, each provisioned through the cockpit's own
  onboarding saga (`POST /api/onboarding/start`, then `/provision`). Each got its ArcadeDB
  database, bucket, box and Telegram link.
- Each person then changed the first password (`POST /api/me/password`), as the gate requires.
- Provisioning took 1.4 to 2.4 s per person.

**Telegram:** onboarding refuses to provision without a bot whose `getMe` answers (finding 6
below). `api.telegram.org` was therefore answered by a stand-in container on `aura_default`,
with its own CA added to Aura's trust through `SSL_CERT_FILE`, in a test-only compose override.

**Model:** a stand-in OpenAI endpoint that answers by itself and sleeps 3 s per completion,
standing in for a fast cloud model. Every turn runs the same three rounds:
1. `memory_recall`, `document_search`, a `shell_exec` in the person's box (a SHA-256 of 40 MB),
   and `tool_search` for the browser;
2. `browser__agent_browser_open`, whose navigation fails on this network's TLS proxy after
   Chromium has started;
3. a final answer.

**Load:**
- Each person signs in through Authula's cookie flow, opens a conversation and runs one warm-up
  turn. Then all people run turns back to back over `POST /agent/run` for 120–150 s.
- A turn is timed from the request to `RUN_FINISHED`.
- `docker stats`, `free -m` and the load average were sampled every 5 s.

Every person is active all the time, so this is the worst case for concurrency. With the model's
12 s per steady turn, the rest of the turn time is Aura.

## Results

### Shipped limits: Aura at 1 CPU and 768 MiB, browser admission derived

| Active people | Steady turns | Failed | p50 | p95 | Aura CPU, peak | Aura memory, peak | Host used, peak |
|---|---|---|---|---|---|---|---|
| 1 | 10 | 0 | 12.8 s | 12.9 s | 21% | 255 MiB | 5.3 GB |
| 4 | 43 | 0 | 12.7 s | 12.9 s | 52% | 460 MiB | 6.0 GB |
| 8 | 116 | 0 | 9.7 s | 12.9 s | 99% | 578 MiB | 6.3 GB |
| 16 | 0 | all | n/a | n/a | n/a | killed | n/a |

- **8 people.** Aura's CPU sat at its 1-CPU cap. The browser was refused beyond the third open
  browser ("the 3 browsers this host admits are open for other members"). Those turns ended
  sooner, hence the lower p50.
- **16 people.** The kernel's memory cgroup killed `aura serve` during the warm-up (dmesg:
  `anon-rss:783296kB`, the 768 MiB `mem_limit`). Every person's connection closed at once, and
  the container restarted.

### Raised limits: Aura at 3 CPUs and 3 GiB, 20 browsers

The raised limits were `AURA_CPUS=3`, a `mem_limit` of 3 GiB and
`AURA_SANDBOX_BROWSER_MAX_ACTIVE=20`, set in the test override.

| Active people | Steady turns | Failed | p50 | p95 | Aura CPU, peak | Aura memory, peak | Host used, peak | Load (1 min), peak |
|---|---|---|---|---|---|---|---|---|
| 8 | 96 | 0 | 12.9 s | 13.3 s | 71% | 786 MiB | 7.6 GB | 3.7 |
| 16 | 192 | 0 | 13.1 s | 14.0 s | 269% | 1,488 MiB | 10.7 GB | 10.3 |

- **16 people.** Every turn completed, with the browser on every turn, at 71.8 turns a minute.
  Aura added 1.1 s at p50 and 2.0 s at p95 over the model's 12 s.
- **The host was the limit.** The load average reached 10.3 on 4 cores and the host used 10.7 of
  its 16 GB. A twenty-fourth person was not tried.

### What each person costs

| Cost | Measured |
|---|---|
| Aura process, per active person | about 80 MiB (255 MiB with one, 1,488 MiB with sixteen) |
| Agent browser, while open | 200–330 MiB on average, 600 MiB at most |
| Box, idle | 4 MiB |
| `aura-ingest`, per **registered** person, active or not | one Python process of about 150 MiB RSS; 17 processes held the container at 2.0 GiB |

## Reading

- **With the shipped limits, about 8 people at once.** At that point Aura's own CPU cap is full.
  At 16 the process runs out of its 768 MiB, and the crash ends every person's turn.
- **With raised limits, 16 people at once** on a 4-core, 16 GB machine. CPU is the next limit.
- **In ordinary use not everyone is active at the same moment.** Before the active count,
  though, the number of registered people sets a floor: `aura-ingest` costs about 150 MiB per
  registered person even when idle. 50 people would need about 7.5 GiB for ingestion alone.

## What to change

The first group is for one installation with more people. The second is for a shared SaaS with
several replicas. Each point says how it is known.

### One installation, more people

1. **Aura's CPU cap** (`AURA_CPUS`, default 1.0) is full at about 8 active people. Measured.
   - Change: derive it from the host's cores at install, or raise the default.
2. **Aura's memory cap** (`AURA_MEM_LIMIT`, default 768m) kills the process at 16 active
   people. Measured. Aura holds about 80 MiB per active person, and one kill ends every person's
   turn.
   - Change: size it from the expected people and the host.
3. **Browser admission is too conservative.**
   - The limit is half the host's memory over the browser memory cap
     (`internal/sandbox/usersandbox/browser_admission.go`). Here that gives 3 browsers, while a
     browser used 0.2–0.6 GiB. Measured.
   - `AURA_SANDBOX_BROWSER_MAX_ACTIVE` is not forwarded by `compose.yaml`, so an operator can
     only set it with an override. Read in the code.
4. **`aura-ingest` keeps one Python pipeline per registered identity**, about 150 MiB each, from
   the moment the identity exists. Measured. Cost grows with registered people, not active ones.
   - Change: serve several identities from one process, or start a pipeline on demand and stop it
     when idle.
5. **`aura-llama-embed` keeps running when embeddings move to the cloud.**
   - `internal/localsidecars` manages only STT and TTS
     (`docs/superpowers/verification/2026-12-25-default-stack-ram.md`).
6. **A person can only be added with a working Telegram bot.**
   - Onboarding refuses ("Telegram link is required for recovery", then "provisioning backend
     not configured") unless `getMe` answers live (`internal/agui/onboarding_provision.go`).
     Measured.
   - Without Telegram, or behind a TLS-inspecting proxy, nobody beyond the operator can be added.
   - Change: make another recovery path count, such as an operator reset or backup codes.
7. **Aura does not trust the host's CA.** The Telegram call fails behind a TLS-inspecting proxy,
   the same class as the speech model download fixed on 2026-12-25. Measured.
   - Change: the installer could hand the host's CA bundle to the services that call out.

### Shared SaaS, several replicas

Read in the code and the PRD; none of it was run with two processes.

8. **A tenant layer above identities.** There is no organizations table. One installation is one
   company, its CRM included (Relaticle, one team workspace).
9. **In-process serializations move into Postgres.**
   - Trash, restore and purge of documents are serialized per identity inside the process
     (prd.md §11: "not for replicas").
   - Use a transaction-level advisory lock (`pg_advisory_xact_lock`) or one atomic statement in
     the store that already holds the state.
   - ArcadeDB's Redis protocol cannot do this. Its source at `main`, read 2026-12-26
     (`redisw/.../RedisNetworkExecutor.java`):
     - serves AUTH, HELLO, PING, SELECT, GET, SET, GETDEL, EXISTS, INCR/INCRBY/INCRBYFLOAT,
       DECR/DECRBY and the H* hash commands;
     - rejects `SET … EX/PX` ("ArcadeDB transient keys have no expiry");
     - has no EXPIRE, EVAL or MULTI;
     - keeps transient keys in one server's memory.
   - A lock taken there would outlive a crashed holder and would not reach another replica. The
     2026-12-05 probe of 26.11.1 found the same.
10. **The in-process search cache** is per process (prd.md §11). Read in the PRD.
    - Change: either a per-replica cache whose freshness is checked against a revision in the
      database, or no cache.
11. **Turns in progress live in the process.** Streaming, pauses and answered cards sit in the
    AG-UI server's memory (`internal/agui/server.go`, `sync.Map`). Read in the code.
    - Change: either sticky routing by conversation, or run events stored with a sequence number
      so any replica can resume a stream.
12. **Telegram long polling admits one consumer per token.** Read in the code.
    - Change: one replica holds the poller under a session-level advisory lock, or Telegram moves
      to a webhook.
13. **Other singletons need one owner:** the local-sidecar loop, the ingest supervisor and the
    retention sweep. Read in the code.
    - The scheduler already claims with `FOR UPDATE SKIP LOCKED`
      (`internal/db/queries/scheduler_tasks.sql`), not yet tried with two processes.
14. **Boxes and browsers are containers on the local Docker daemon.** Another replica cannot
    reach them. Read in the code.
    - Change: a container pool per node, with each identity pinned to a node, keeping the box
      invariants (no host bind, no docker socket).
15. **ArcadeDB databases are already one per identity.** That is a natural shard key: identities
    can be spread over several ArcadeDB servers if `TenantClients` maps identity to server.
    Read in the code.
16. **Quotas, admission and billing per tenant:** request admission, rate limits and credit per
    company, not only per identity.

## Macchina Zero, read for the SaaS points

`antirez/macchinazero` at `a0c02ee` (2026-12-24), read 2026-12-26:
- **One Go binary, Redis as its only database.** Several worker processes share one Redis
  primary (GUIDE.md, "Traffic limits and diagnostics").
- **Every state change is one Lua script** (74 scripts, 4,269 lines). Each validates and writes
  atomically, so workers hold no state that needs a lock.
- **Each worker caches public pages for 5 s.** It checks a site revision and the page's own
  revision in the same Redis round trip as the network block check.
- **The chat is polled, not streamed.** A request every 2 s resumes after the last event id of a
  Redis stream, so any worker can answer it.
- **Telegram runs one polling process per token**, as in Aura.
- **Admission:** 96 simultaneous requests per process, with short queues.
- **Sharding:** story-ID ranges can be pinned to further standalone Redis instances. Redis
  Cluster is not used, because the multi-key scripts are not cluster-safe.

What carries over to Aura: points 9 to 12 follow the same rule. Each change is one atomic
operation in the store that holds the state, workers keep only caches checked against a
revision, and a stream is resumed from a stored position. Postgres already offers that to Aura
(transactions, advisory locks, `LISTEN/NOTIFY`). Redis would be a second store to keep
consistent, and ArcadeDB's Redis protocol lacks the scripts and expiry it would need.

## What this does not prove

- **No real model.** A stand-in slept 3 s per round. A real model's latency, rate limits and
  context sizes are not measured, and neither are its long answers.
- **The browser loaded no page.** Navigation failed on this network's proxy certificate, so
  browser memory is Chromium started, not rendering a heavy page.
- **One host, worst case only.** Every person was active without pause, on one 4-core host
  inside a cloud container, not the lab VM or a mini PC. 24 or more people were not tried.
- **Telegram, Gofer and the CRM were idle.** Telegram was a stand-in. No mail account was synced
  and the CRM was not used.
- **The SaaS points are from reading.** Points 8 to 16 come from code and documentation. No
  second Aura process was run.
