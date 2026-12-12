# ArcadeDB 26.12.1: Task 2, the native image and the CPU floor

Moved here on 2026-12-11 from [the phase A file](2026-12-10-arcadedb-26-12-1-phase-a.md), which
had grown to 833 lines, with the p4 and p5 corrections of the Task 2 review folded in. Task 1's record stays there. Task 3's is in
[2026-12-11-arcadedb-26-12-1-vector-where.md](2026-12-11-arcadedb-26-12-1-vector-where.md).

## Task 2: the native image and the CPU floor (2026-12-11)

Task 2's "Measure first" of [the phase A plan](../plans/2026-12-10-arcadedb-26-12-1-phase-a.md),
on throwaway servers and on the development host's own `arcadedb` service. It is not an acceptance
run: the push, CI and the lab VM's E2E are the next steps, and the controller's.

**Verdict: compose moves to the native image of 26.12.1, and the installer refuses an amd64 CPU
below x86-64-v3, with one open concern for the controller before the VM: the heap's floor under
an hour of load.** By upstream #13737's metric it rose a fitted +153 MiB/h (+1.85/h relative,
against the issue's 0.05/h limit), while the process's resident memory stayed flat and nothing
came near the limit ("Memory: the soak"). One hour cannot tell retained memory from a collector
that collects late. The rest:
- Aura's live tiers give the JVM's results test by test, and the ingestion suite passes 273 of 273
  on both runtimes, leaving identical databases.
- A real volume moves native, JVM, native with the same types, indexes, counts and full-text
  answers, and the same vector neighbours in the same order; only a fifth-decimal distance differs
  on the JVM.
- Compose's four settings all take effect as trailing `-D` arguments, and each negative control
  fails without its setting.
- Two findings:
  - **Trivy scans nothing in the native image** (no OS, no jars), so the security scan's gate
    passes on it blind.
  - **The read-only caveat did not reproduce.** 26.12.1 native refuses every nested write tried
    through `/api/v1/query`, as the JVM does; both advisories list 26.11.1 as patched.
- Native is 24% to 59% slower than the JVM on the fused document query here (1.1 to 2.3 ms a
  query), and faster on the memory full-text statement.

### Setup

- **Host.** The development host (i7-11850H, 16 logical CPUs, WSL2), Docker driven from WSL.
- **Images.**
  - Native: `arcadedata/arcadedb:26.12.1-native@sha256:3e66b3fa4cfd5657d43bd80a0536bbf5344541a3362ae3d9beb513d3e0b035b1`,
    build `137eb41366479e84b2d7233b9114d0989ff39125`, "Substrate VM 25.0.2 (GraalVM CE 25.0.2+10.1)".
  - JVM, the fallback: `arcadedata/arcadedb:26.12.1@sha256:6d1f66511614d59c8d696963eefb6be176bc65d23986df2c66d99871c02f4892`,
    build `c55540759ba455cde88f8232567779a6142e9984`. The two images report different builds of
    26.12.1, as [the native probe](2026-12-10-arcadedb-26-12-1-native-probe.md) noted.
- **Settings.** Compose's four, as the new `command:` passes them: `rootPassword`,
  `defaultDatabases=aura_memory[]`, `restoreImportAllowLocalUrls=true` and the Bolt plugin, as
  trailing `-D` arguments to the native entrypoint, and in `JAVA_OPTS` (with
  `ARCADEDB_OPTS_MEMORY=-Xms256M -Xmx768M`) for the JVM runs. `--memory 3g`, named volumes for
  `databases/`, `config/` and `backups/`, and `docker/arcadedb/backup.json` mounted read-only.
  The root password was a throwaway one. Every container and volume carried the `adbt2-` prefix.
- **Embedder.** A throwaway EmbeddingGemma on CI's CPU image (`ghcr.io/ggml-org/llama.cpp:server-v1.1.1@sha256:274fd901…`,
  `-np 2`), the model volume mounted read-only, on `127.0.0.1:18081` and as `aura-llama-embed` on
  the throwaway network.
- **The code.** `master` from `1546e8ff5` to `d509d432a` (peers' commits, none in a package tested
  here), plus Task 2's uncommitted changes. The ingestion image `aura-ingest:adbt2` was built from
  that tree.
- **Load.** A peer session's pre-push `deadcode` and race tests ran on the same host. WSL stalled
  from about 16:15Z to 16:28Z with its disk nearly full and a load near 100. Wall times below are
  not a runtime comparison.

### CPU floor

- **The requirement.** ArcadeDB's `docs/native-image.md` at 26.12.1, "CPU requirements": the amd64
  binary is built with `-march=x86-64-v3` (AVX, AVX2, BMI1, BMI2, FMA, F16C, LZCNT, MOVBE) and exits
  at start on less; arm64 is built for `armv8-a` and runs on every 64-bit ARM core. There is no
  `-native-compat` Docker image.
- **The flag names.** The kernel prints LZCNT as `abm` (`arch/x86/include/asm/cpufeatures.h` at
  `cf27412f19c9`: `X86_FEATURE_ABM ( 6*32+ 5)`, CPUID 0x80000001 ECX bit 5); `avx2`, `bmi1`, `bmi2`,
  `fma`, `movbe` and `f16c` are printed as such.
- **The hosts.**

  | Host | Flags | Source |
  |---|---|---|
  | Development host | all seven, on every logical CPU | measured 2026-12-11 (`/proc/cpuinfo` in WSL) |
  | Lab VM | avx2, bmi1, bmi2, fma, movbe, f16c, abm | measured 2026-12-10 (the plan) |
  | Mini-PC 192.168.1.225 | not read | **stated, not measured**: the operator, 2026-12-11, "il mini PC è del 2026 nessun problema" |

- **The installer.** `preflight_hw` now refuses an amd64 host unless every logical CPU prints all
  seven flags, and names the missing ones. arm64 and other architectures skip the check; an
  unreadable `/proc/cpuinfo` warns and skips; `AURA_INSTALL_SKIP_HW=1` skips it with the rest. The
  updater has no CPU check: a host below v3 that takes the pin sees ArcadeDB exit at boot.
- **The wizard** (`packages/create-aura`) mirrors the core, memory and disk floors, not the CPU
  flags.

### Dependabot

`docker/lib/dependabot/docker/tag.rb` at `2e9740c20` (2026-11-12, the last commit touching it), run
in `ruby:3.4-alpine`:
- `26.12.1-native` parses as version `26.12.1` with suffix `-native`, format `normal`, not a
  prerelease.
- It is comparable with `26.12.2-native` and `27.1.1-native`, and not with `27.1.1` (the JVM tag),
  `26.12.1-native-amd64` or `26.13.1-SNAPSHOT-native`. `latest-native` is not comparable.
- So a release moves the pin along `-native` tags and never swaps it for the JVM image.
  `TestComposePinsDependabotCanMove` now requires the `-native` shape: against HEAD's JVM pin it
  fails ("which Dependabot cannot move"), against the new pin it passes.

### Every setting took effect

On `adbt2-set`, a fresh native server with the four settings:

| Setting | Check | Result | Control without it (`adbt2-neg`, rootPassword and defaultDatabases only) |
|---|---|---|---|
| `rootPassword` | root logs in; a wrong password | 200; 401 | — |
| `defaultDatabases=aura_memory[]` | databases; root's entry in `config/server-users.jsonl` | `["aura_memory"]`; `"databases":{"*":["admin"]}`; root runs DDL on `aura_memory` | — |
| Bolt plugin | a write through the neo4j driver, as CocoIndex connects | written, count 1; the log names the Bolt listener once | connection refused; the listener 0 times |
| `restoreImportAllowLocalUrls` | `trigger backup aura_memory`, then `restore database adbt2_restored file:///…` | `ok`; the restored database holds both probe types | refused: `RestoreImportUrlNotAllowedException`, "Enable 'arcadedb.server.restoreImportAllowLocalUrls'" |
| `backup.json` | the AutoBackup plugin's schedules in the log | 2 (one per database) | 0 with no `backup.json` mounted |

- **The healthcheck,** compose's `wget` line, run inside: healthy. On a closed port: unhealthy.
- **The scheduled archive.** On the soak's server (below), where no backup was triggered by hand,
  the AutoBackup plugin wrote `aura_memory`'s archive 60 minutes after the start (17:35:33Z), and
  the soak database's at 17:36:07Z, under the driver's writes: 34.9 MB written as 18.0 MB in under
  a second, retention "kept 1". `restore database soak_restored file:///home/arcadedb/backups/soak/…`
  answered `ok`: 5,020 rows (the 5,000 of the window plus one 20-row batch inserted before its
  matching delete, so a consistent cut), 6 valid indexes, and `vector.neighbors` answering 10.
- **On the dev host's service,** recreated on native at 16:43:40Z, the plugin wrote `aura_memory`'s
  scheduled archive at 17:43:41Z, and its tiered retention deleted two older archives, as it does
  on the JVM. The copy taken before the swap sits in `backups/pre-t2-native/`, outside its reach.
- **`SEVERE` lines:** 0.
- **The password's place.** It is in `.Config.Cmd` (and the process's command line), where
  `JAVA_OPTS` put it in `.Config.Env`: the same exposure to whoever can inspect the container.
- **An unknown `-D` is accepted silently**, so a typo is a setting not applied; the table above is
  how each was checked.

### Compose, both ways, on the development host

The dev host's own `arcadedb` service (its `aura_memory` holds no types), after a `trigger backup`
copied to `backups/pre-t2-native/`, recreated with `docker compose up -d --no-deps arcadedb`:

| Step | Image | Healthy after | `SEVERE` | Settings as compose resolved them |
|---|---|---|---|---|
| this task's `compose.yaml` | native | 11.7 s | 0 | `.Config.Cmd` = the four `-D` |
| HEAD's `compose.yaml` (Task 1) | JVM | 15.5 s | 0 | `JAVA_OPTS`, `ARCADEDB_OPTS_MEMORY=-Xms256M -Xmx768M`, `ARCADEDB_OPTS_GC=-XX:+UseZGC` |
| this task's `compose.yaml` | native | 16.3 s | 0 | the four `-D` |

- Each recreate reattached the same named volumes and the same three anonymous ones (`config/`,
  `log/`, `replication/`), as the updater's `up -d` does.
- The native logs `MAXRAM=2.40GB` under compose's 3 GB; the JVM `MAXRAM=768.00MB`.
- Files under `databases/` not owned by 1000 on the native service afterwards: 0 (10 owned, the
  control).
- This proves the mechanics only. The data across the swap is "A real volume, both ways".
- The dev host is left on native.

### Live tiers

`go test -tags arcadedb_integration -p 1 -count=1 -json ./internal/arcadedb/... ./internal/docfields/... ./cmd/arcadedb-mcp/...`,
one fresh server at a time, Task 1's environment (no `AURA_DB_URL`).

| | native 26.12.1 | JVM 26.12.1 |
|---|---|---|
| Tests and subtests | 1782 passed, 1 failed | 1780 passed, 2 failed, 1 skipped |
| `SEVERE` lines | 0 | 0 |
| `WARNING` lines | 3 | 5 |
| Wall time (contended) | 678 s | 1185 s |

- **The `WARNING` lines were counted, not read.** Neither the run's report nor the evidence it kept
  names them. Task 1 counted 5 on both its servers and did not name them either. Two native 26.12.1
  servers of 2026-12-11 show which warnings native writes, though neither is Task 2's own log:
  - a throwaway server of Task 3 (same digest), 18:57Z to 19:03Z, logs `[JvmGcMetrics]` "GC
    notifications will not be available because no GarbageCollectorMXBean of the JVM provides
    any", `[HotspotVMOptions]` "Lucene cannot optimize algorithms or calculate object sizes for
    JVMs that are not based on Hotspot", and, on the first vector-index use, `[RamUsageEstimator]`
    "JVector cannot correctly calculate object sizes on 64bit JVMs that are not based on Hotspot"
    (its fourth, a malformed request of Task 3's own, is not one of them);
  - the lab VM's boot log, 2026-12-11 18:58Z, carries the first two (reported by the coordinator).

  These three are likely Task 2's native 3, which is not proved: nothing ties them to its counts.
  The log's level is spelled `WARNI`, so a count of `WARNING` depends on how it was matched.

- **The common failure** is `TestMemoryCrossDenyThroughTheMCPBoundary`: `AURA_DB_URL is not set`.
- **The JVM's extra failure and skip** are `TestAgentMemoryMCPLive_BatchAtomicity` and
  `TestAgentMemoryMCPLiveGraphDiagnosticsAndPath`, both "EmbeddingGemma is unreachable … context
  deadline exceeded": the library ingest below had the embedder saturated. Rerun on fresh servers
  with the embedder free, both pass on both runtimes, 0 `SEVERE`.
- So the (package, test, result) lists are the same once the embedder is reachable. The count is
  1782, not Task 1's 1762, because the tree has grown since.
- **`scripts/mcp_live_integration.sh`**, which runs the ArcadeDB compose pins with the new trailing
  arguments: the three tests pass (memory, calendar and WhatsApp isolation across subjects, and
  the CRM's two), on `arcadedata/arcadedb:26.12.1-native@sha256:3e66b3fa…`, in 301 s.

### Ingest suite

Task 1's method: `make ingest-test`'s `docker run` line with `aura-ingest:adbt2`, pointed at each
throwaway server, with a scratch copy of `services/ingest` whose `tests/disposable.py` saves each
database's types, indexes (bucket suffix masked) and per-type counts before dropping it.

| | native 26.12.1 | JVM 26.12.1 |
|---|---|---|
| Result | 273 passed, 3 warnings, 102 s | 273 passed, 3 warnings, 113 s |
| Databases snapshotted before their drop | 11 | 11 |
| Types, properties, indexes and counts (20,260 records in all) | identical, file by file | — |
| `SEVERE` lines | 0 | 0 |
| Start to `/api/v1/ready` | 0.6 s | 2.7 s |

The 3 pytest warnings are the same count as Task 1's on both of its servers; their text was not
read either. The "native again" phase of the real-volume table below has "—" for `WARNING`
because that phase's lines were not counted.

The same 273, 11 and 20,260 as Task 1's JVM runs.

### Memory: the soak

`adbt2-soak`, native, `--memory 3g`, compose's four settings and `backup.json`. A scratch driver
kept a corpus of 5,000 rows with 768-d unit vectors at a steady size for 62 minutes (#13737's
follow-up: a growing corpus measures data, not retention). Each loop: 20 inserts and 20 deletes of
the oldest, 10 embedding updates, 10 `vector.neighbors` (5 with `where`), 5 full-text and 2 phrase
searches. A sampler every 15 s read `docker stats`, the cgroup's `memory.current`, `memory.stat`
and `memory.events`, the process's VmRSS and `/api/v1/server`'s `ramHeapUsed`; the vector index's
statistics were read once a minute from minute 31.

- **Load.** 4,855 loops, 0 errors. Per-minute medians: ANN 18 ms (10 to 33), full-text 13.4 ms (3.8
  to 55), the 20-row write batch 231 ms (135 to 415).
- **Peaks.** `docker stats` 826 MiB, heap 709 MiB of a 2,458 MiB maximum, VmRSS 945 MiB, the
  cgroup's anonymous memory 781 MiB; 0 `oom`, 0 `oom_kill`.
- **The delta buffer** stayed between 149 and 625 entries while the graph rebuilt (103 to 286
  rebuilds), and drained to 0 once the driver stopped: not the unbounded buffer #13737 suspects.
- **#13737's metric**: the minimum of used heap in each 5-minute window after a 15-minute warm-up,
  and their least-squares slope per hour, relative to the first window. Over the 9 windows under
  load (16:51:31Z to 17:36:31Z) the minima were 82.5, 122.4, 154.5, 141.1, 104.9, 143.0, 207.6,
  271.5 and 134.9 MiB: **+153 MiB/h, +1.85/h relative**, against the issue's 0.05/h limit and
  the 0.326/h it reported for native. The minima are a sawtooth, not a steady rise: the lowest of
  the first four windows is 82.5 MiB, of the last five 104.9 MiB.
- **The same metric on the process**: VmRSS minima −2.0 MiB/h (flat, 267 to 412 MiB); the
  cgroup's anonymous memory +103.5 MiB/h (+0.43/h).
- The two scheduled backups (17:35:33Z and 17:36:07Z) fall in the ninth window, inside the fit.
  A tenth window (17:36:31Z to 17:41:31Z) holds the driver's last minute or two, then the restore
  and drop of `soak_restored`; it is out of the fit (with it: +128 MiB/h, +1.55/h).
- **Idle afterwards** (from 17:39:16Z, no driver, `soak_restored` already dropped): used heap rose
  6 to 10 MiB a minute from the samplers' own requests, until one collection took it from 333 to
  232 MiB. So the sampled "used heap" carries garbage not yet collected (the serial collector has
  2.4 GiB of room), and the floor after the load, with only the soak's database and
  `aura_memory` open, is 232 MiB, above the early windows' 82 to 150 MiB.

**An open concern, not a pass.** The fitted slope is far above #13737's limit, while the process's
resident memory did not grow. One hour cannot tell retained memory from a collector that runs
late. There was no JVM control under the same driver, it is a single run, and nothing came near
the 2.4 GiB heap maximum, so whether the heap is reclaimed there or the container is killed is
unmeasured. The run that would tell them apart: the same driver on native under a tight
`--memory` (1 GB, say) for some hours, watching `oom_kill` and the floor after each collection.

### Memory under a real ingest

A sampler every 15 s on the library server (`adbt2-lib`, native, `--memory 3g`) while CocoIndex
ingested 34 documents (the two retrieval-eval corpora: 561 passages, every one embedded) over Bolt
in 1,226 s: `docker stats` peaked at 204 MiB, the heap at 174 MiB, the cgroup's anonymous memory at
188 MiB, with 0 OOM events. The ingest was slow because the CPU embedder was shared, not because
of ArcadeDB.

### Restart under write load

A fresh native server (`adbt2-rst`, `--memory 3g`) under the soak's driver for 4 minutes,
`docker restart -t 10` 65 s in:
- ready again 4.0 s after the restart began, with a graceful stop;
- the driver lost 3 calls ("connection refused", "connection reset"), took its key window from the
  data and went on: 274 loops, 0 errors in the other minutes, ANN and full-text medians unchanged
  after the restart (16-18 ms and 5-6 ms);
- afterwards the window was whole: 5,000 rows, keys 7,200 to 12,199, under the unique index on `k`;
- the 6 indexes (unique, full-text, vector, and their bucket sub-indexes) valid, 0 `SEVERE`.

### A real volume, both ways

One volume (`adbt2-lib`'s) holding:
- `aura_memory`, restored from a 26.11.1 archive (Task 1's way back) and moved from the v1 to the
  fixed-width v2 dictionary;
- two memory tenants provisioned and written through `internal/arcadedb` by a scratch test (not
  committed): `mem_…aaaa`, partial (27 facts, 139 records), and `mem_…aaab` (150 facts, 60 turns,
  180 entities, 690 records);
- the library `mem_…bbbb`: the 34 documents above, ingested by CocoIndex over Bolt;
- `facets_trial`, 489 documents. By the phase's snapshot (`lib-1-native.json`) it holds one type,
  `IndexedDocument`, with 489 vertices and 12 indexes: no `Passage`, so no vector index and no
  vector probe (`vector` is empty). The brief called it "the 479-document project library of the
  FACETS trial". Nothing kept from the run explains 479 against 489, and the file does not name
  where the database came from, so the evidence does not settle which is the library's size. What
  it does show is that this database covers the document-fields side of the move (types, indexes,
  counts), and that the library's vector indexes were covered by `mem_…bbbb` alone.

Four phases on the same volume: native; native restarted (the control); the JVM; native again.
In each: a snapshot of every database (types, properties, indexes and their validity, per-type
counts, full-text answers, and the `top10` of `vector.neighbors` from a fixed probe on each vector
index), the latency runs below, `SEVERE` and file ownership.

| Phase | Snapshot against the first native | `SEVERE` / `WARNING` | Files under `databases/` not owned by 1000 |
|---|---|---|---|
| native | — | 0 / 3 | 0 (355 owned) |
| native, restarted | the same, every database | 0 / 3 | 0 (360 owned) |
| JVM | the same, but for a vector distance (below) | 0 / 5 | 0 (360 owned) |
| native again | the same, every database | 0 / — | 0 (360 owned) |

- **The JVM's difference**: in each `mem_*` database, one distance in the fifth decimal (0.26028
  against 0.26027, 0.12679 against 0.1268, 0.01498 against 0.01497, 0.02061 against 0.02062), with
  the same RIDs in the same order in every `top10`. Rounding between the two builds, not a change
  in what is found. Native after the JVM gives the first native's numbers back exactly.
- `aura_memory` and `facets_trial` are the same in every phase.

### Latency

`TestFusedQueryVariants` on the library database, once in each phase, with the host's load average
at 3.5 to 6.6 from a peer session's work:

| Median of the shipped query | native | JVM | native, after the JVM |
|---|---|---|---|
| qrels (20 questions) | 6.5 ms | 4.5 ms | 5.6 ms |
| complex_qrels (34 questions) | 6.2 ms | 3.9 ms | 5.7 ms |

- Recall is the same on every runtime and in every variant: qrels r@1 0.650, r@3 0.850, r@10
  1.000, MRR 0.768; complex_qrels 0.853, 1.000, 1.000, 0.926. The variants' "identical" counts are
  equal too.
- So native is 24% to 59% slower on the fused query here: 1.1 to 2.3 ms a query.
- The exact-term path (`ExactTermDocuments` on 16 questions): document median 4.4 ms native,
  3.4 ms JVM, 3.1 ms native again. The memory full-text statement: 0.6 to 1.1 ms native, 2.0 to
  2.9 ms JVM, with the same rows (25, 25, 21, 25).
- One run a phase on a loaded host: an indication, not a benchmark.

### The read-only door

GHSA-84m7-76gh-rm42 and its addendum GHSA-ww64-52x2-w3x2 reported that native 26.10.2 ran writes
nested in a SELECT through `POST /api/v1/query`; both list 26.11.1 as patched. On fresh 26.12.1
servers, each with one row in `T`:

| Sent to the read-only door | native | JVM |
|---|---|---|
| `INSERT INTO T SET a = 2` | 400 | 400 |
| `SELECT (INSERT INTO T SET a = 3) AS r FROM T LIMIT 1` | 400 | 400 |
| `SELECT FROM T LET $y = (INSERT INTO T SET a = 4)` | 400 | 400 |
| `SELECT FROM (INSERT INTO T SET a = 5)` | 400 | 400 |
| `SELECT FROM T WHERE a IN (SELECT a FROM (INSERT INTO T SET a = 6))` | 400 | 400 |
| `PROFILE INSERT INTO T SET a = 7`, `PROFILE CREATE VERTEX T SET a = 8` | 400 | 400 |
| sqlscript `LET $x = (INSERT INTO T SET a = 9); RETURN $x` | 400 | 400 |
| openCypher `CREATE (n:T {a: 10}) RETURN n`, and a `MATCH … CREATE` | 400 | 400 |
| the GET form, `GET /api/v1/query/<db>/sql/<the LET insert>` | 400 | 400 |
| Rows of `T` afterwards | `[1]` | `[1]` |

Every POST answer is `QueryNotIdempotentException`. These are 11 shapes (10 POST, 1 GET), not the
addendum's 210, and only as root.

### Trivy

`aquasec/trivy` 0.76.2, `image --scanners vuln --severity HIGH,CRITICAL --ignore-unfixed`, as
`security-scan.yml` runs it:
- **Native: nothing scanned.** "Supported files for scanner(s) not found", no OS detected, 0
  results. The image is BusyBox plus one static 1 GB binary (`/home/arcadedb/bin/arcadedb`), with
  no `/etc/os-release` and no `lib/` of jars, so the gate's `--exit-code 1` passes without having
  looked at anything.
- **JVM, the same release:** Alpine 3.24.4 and its jars, 0 fixable HIGH or CRITICAL.
- So once the pin is native, CI's image scan no longer sees ArcadeDB's dependencies. The JVM image
  of the same release scans clean, but it is a different build (above).

### The drill's in-container commands

The native image links no `find`, `sort`, `stat` or `rm`, which `scripts/restore_drill.sh` ran in
the ArcadeDB container. It now calls them as `busybox <applet>` through one helper, `arcade_sh`.
- On `adbt2-set` (native) and on the JVM image: the archive listing, `stat -c "%s %Y"` and
  `rm -rf` all answer; plain `find` and `sort` on native are "not found".
- `arcade_sh` and `arcade_latest_archive` themselves, loaded from the script and run against the
  dev host's native service through `docker compose exec`: the latest archive, the existence check
  true and false, `stat`, and a probe directory made and removed. A missing applet under
  `sh -eu` exits 127.
- The whole drill (Postgres, Garage, sidecars) was not run: it is CI's DR job.

### The lab VM's restore point (2026-12-11, before the push)

Taken at 18:38Z on the JVM 26.12.1 the VM then ran (`6d1f6651…`, healthy), by `trigger backup` on
each database, copied to `backups/pre-native/` in the volume `aura_aura-arcadedb-backups`:

| Archive | Bytes | SHA-256 |
|---|---|---|
| `mem_448ddbe1_…-backup-20261211-183803923.zip` | 6,560,558 | `68a98b95…` |
| `mem_00000000_…0039-backup-20261211-183807280.zip` | 63,501 | `7d9b29aa…` |
| `aura_memory-backup-20261211-183809894.zip` | 957 | `7e02daff…` |

Proved by restoring the first into a throwaway JVM 26.12.1 on the VM
(`restoreImportAllowLocalUrls=true`): FACT 43, Entity 37, Conversation 127, ConversationTurn 711,
IndexedDocument 1, the live database's counts. The mini-PC was unreachable: it has no restore
point and applies `:edge` at 03:00.

### E2E on the lab VM (2026-12-11, 26.12.1 native)

**Apply.** The operator applied `a7ee58b2e` from the cockpit ("Aura image update completed; the
appliance is healthy"). `aura-arcadedb` runs `arcadedata/arcadedb:26.12.1-native@sha256:3e66b3fa…`,
started 18:58:44Z, healthy, 0 restarts, no OOM, under compose's 3 GiB limit, 86 MiB idle. Its log:
0 `SEVERE`, and two boot `WARNING`s, `[JvmGcMetrics]` (no GC notifications) and
`[HotspotVMOptions]` (Lucene not on Hotspot). The updater removed the JVM image as superseded: the
way back starts by pulling it again.

**Memory under a real ingest** (spec acceptance 7). 46 files were uploaded at 19:25:40Z in 1.8 s
into `aura-misura-fase-a/`: the complex corpus (11), the retrieval-eval corpus (23) and 12 Aura
source files (`file_type=code`, which the default document list hides). All were indexed by
19:28:29Z. `docker stats` every 2-4 s:

| Window | ArcadeDB min / median / max | Max CPU | aura-ingest max |
|---|---|---|---|
| Before (4 samples) | 105 / 106 / 106 MiB | 1 % | 296 MiB |
| Ingest, 19:25:40-19:28:40 (45) | 83 / 114 / **150 MiB** | 89 % | 523 MiB |
| After, to 19:36:38 (120) | 104 / 116 / 125 MiB | 87 % | 483 MiB |

No OOM, no restart. One ingest attempt failed, on `magazzino_ricambi_2026.xlsx`, with "Connection
reset by peer"; the retry indexed it.

**The real agent** (the VM's model, through `/agent/run` with the operator's account; test document
`aura-misura-fase-a-task2.md`, a compressor sentence with the code `LIBECCIO-2612`):

| Scenario | What the agent did | Result |
|---|---|---|
| Document search with citations | `document_search` | "linea cinque, reparto stampaggio", the file and its sentence |
| Exact code in documents | `document_search` `"\"LIBECCIO-2612\""` | the one file and the sentence |
| Memory write | `memory_batch` upsert | 1 fact applied |
| Recall from a new conversation | `memory_recall` (query, then entity) | "Ottavio Brambilla" |
| Exact name in memory | `memory_recall` entity and `"\"Ottavio Brambilla\""` | the one fact, its time, flagged as a test fact |
| Period recall of the day, 19:38:53Z | `memory_recall` mode `period`, limit 50 | **5 conversations, 9 turns** (see below) |
| The same, 19:40:38Z | the same call, limit 100 | all 9 conversations |
| ArcadeDB restart, 19:44:10Z | `docker restart aura-arcadedb` | healthy after 8.1 s including the stop, 0 `SEVERE`, 84 MiB |
| After the restart | recall, exact code, period | correct; the period found the 13 projected conversations |
| Forget | `memory_forget` behind its card, approved once | 1 fact, 2 entities; a reread finds nothing |

**Why the period recall came back short, here and in Task 1.** The 19:38:53Z call returned 9 turns
and no next cursor, so it looked complete. The same statement run by hand at 19:39:47Z returned all
17, and every turn's `occurred_at` predates the call. The turns reach ArcadeDB through Aura's
asynchronous projection (`ConversationProjector` in `internal/runner`, offered when a turn is
persisted), and that lags the reply. Measured twice, from the end of a one-word reply to its turns
appearing in ArcadeDB: **46 s and 49 s** (19:43:07.5Z → 19:43:56.8Z). The short call came 26-60 s
after the conversations it missed. The lag is Aura's, not the engine's, and it explains Task 1's
first period recall on the JVM too. After the restart, the period found every conversation older
than the lag, and missed only the two of the previous 12 s.

**Cleanup.** The memory card approved: `memory__memory_forget`, once
(`gateway_scope:once:memory__memory_forget`). The 14 test conversations were deleted, and the test
document trashed and purged. A minute later ArcadeDB held 0 live turns after 19:37Z, no
`Ottavio Brambilla` or `LIBECCIO-2612` entity, no open `LIBECCIO` fact, and no test document;
0 `SEVERE` in 30 minutes. The 46 ingested files stay in the library for Task 3's E2E.

### What Task 2 does not show

- **The projection lag as a product defect.** Measured, not fixed: a recall right after a
  conversation misses it for about 50 s. It belongs to the projection, not to ArcadeDB. Fixed
  afterwards, outside phase A: `2026-12-11-conversation-projection-lag.md`.
- **Memory under the VM's real load over time.** Ten minutes of samples around one 46-file ingest.
- **Whether the heap's floor levels off.** One hour, one run, no JVM control, nothing near the heap
  maximum (the soak above).
- **The mini-PC's CPU.** Stated by the operator, not measured. The updater has no CPU guard, so a
  host below v3 would find out at boot.
- **The mini-PC's likely path.** Judging by the push times (inferred, not read on the host), it
  goes from a 26.11.1 JVM volume to 26.12.1 native in one step at its next 03:00 apply, with no
  restore point. That step was measured in place only by the 2026-12-10 native probe, on a
  memory-only volume. The hourly archives (24 kept) and the JVM digest kept in compose contain it.
- **arm64.** Not run: the image is multi-arch and `preflight_cpu` skips arm64, but no arm64 host
  booted it. It is proved later on the customer's DGX Spark.
- **Security scanning of the native image.** Trivy sees nothing in it (above).
- **The read-only door beyond the 11 shapes** above, or as a tenant user.
- **Latency on a quiet host,** or on more than one run a phase.
- **The project's own library.** The 34 eval documents stood in for it: ingesting the 523
  documents on the shared CPU embedder was too slow, and that run was stopped.
- **The whole restore drill.** Only its in-container commands.
- **The two ingest E2E scripts end to end.** `ingest_reconcile_e2e.sh` and `ingest_media_e2e.sh`
  were syntax-checked, and their new password source, `ingest_container_env ARCADEDB_PASSWORD`,
  was run against the dev stack: it returns the password the native server's `.Config.Cmd`
  carries. The scripts themselves were not run.
