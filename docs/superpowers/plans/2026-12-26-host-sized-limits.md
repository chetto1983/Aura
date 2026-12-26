# Limits sized from the host — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Aura's own limits follow the machine it runs on, sized from what an active person was
measured to cost, so that 100 registered people and 25 active at once fit one host.
- Today Aura runs under 1 CPU and 768 MiB whatever the host (`compose.yaml`), was full at 8
  active people and killed at 16 (`verification/2026-12-26-concurrent-people.md`). The cap of 16
  live chat runs answered 503 under the 40-person load, and browser admission counts each browser
  at its 2 GiB cap while one was measured at 0.2–0.6 GiB.
- What idle-cost left (`verification/2026-12-26-idle-cost.md`, ROADMAP "Owed by closed plans"):
  the delegation loops still read every identity every second, one idle minute in ten reached
  23.8 % untraced, and a whole 30-minute cycle of the spread full replays was not measured.

**Architecture:** measure first, then derive each limit from the measurement.
- An active person's cost in Aura's heap and CPU, and an idle installation over a whole
  30-minute cycle, are measured before any limit moves.
- The delegation loops wake on work, as the document workers do since idle-cost.
- The installer writes Aura's CPU and memory from the host. Aura derives its live-run cap, its
  browser admission and its Postgres pool from its own memory and CPU, so a limit has one source.

**Tech Stack:** Go (`cmd/aura`, `internal/agui`, `internal/db`, `internal/sandbox/usersandbox`,
`internal/config`), bash (`scripts/install.sh`), compose.

**Spec:** `docs/superpowers/specs/2026-12-26-hundred-people-design.md`, plan 2, decision 4. Decision
5 (a browser box stops when its Chrome closes) closed with idle-cost.

## Global Constraints

- **One source per limit.** A derived value can still be set by its existing env var
  (`AURA_AGUI_RUN_MAX_LIVE`, `AURA_SANDBOX_BROWSER_MAX_ACTIVE`). A new knob is added only where
  none exists (the Postgres pool), and it goes in `.env.example` and the knob catalog.
- **Derived from Aura's own limits, not the host's.** Aura reads its cgroup's CPU and memory, which
  the installer sized; a run outside a container falls back to the host's.
- **Files stay under 600 lines.** Tests: `go test -race -count=1 -run '<names>' ./<package>/`;
  `bash scripts/install_preflight_test.sh` for the installer. A changed test is named in the commit
  body with its reason.
- **E2E of each task** on the appliance stack in this session's container (`/home/user/aura-stack`,
  41 identities), with Aura rebuilt from the task's commit and the agent driven through the
  cockpit with the stand-in model. The lab VM cannot be reached from this session: its run is owed
  and listed in the verification file.
- **Push** once, after the last task and the final review.
- **Models:** opus for Task 2 (concurrency with the listener) and its review, and for the final
  review; sonnet otherwise.
- **Commits:** one per task, by pathspec, without AI attribution.

## Review Focus

1. **A delegation job that waits a minute** because its wake was lost or landed during a sweep: the
   minute sweep must still take it, as for the document jobs.
2. **A derived limit worse than today's** on the smallest host the installer accepts (4 cores,
   14 GiB): every derived value must be at least today's default there.
3. **A limit read once and wrong after a change**: the cgroup read at boot is the only read; a
   recreate with new limits is a restart.

## Decisions taken while writing this plan

1. **The measurement is its own task.** The spec puts "first, a heap profile per active person";
   the formulas of Tasks 3-4 take its numbers, and the 30-minute cycle needs the stack idle for
   half an hour, which no other task's E2E gives.
2. **The delegation loops listen on `aura_ingestion_jobs`, sent by triggers.** Profiled at idle
   (2026-12-26, 60 s): the claim loop 0.21 CPU-s a minute, the fan-out wake 0.21, the resume
   observer 0.17; the nudge is one global query, not per identity. Their work starts at three kinds
   of write: a job created (claim), a job's status changed (a retry or unpark for the claim, a
   child's end for the fan-out wake), a worker's pause answered (`paused_states.resumed_at`, for
   the resume observer). These are written from a dozen store methods, so a trigger on each table
   sends the notification and none is missed; `CreateBatch`'s own `pg_notify` goes. Postgres sends
   identical notifications of one transaction once (NOTIFY, "Notes"), and a heartbeat, which does
   not change the status, sends none.
3. **The live-run cap is derived from memory** (Aura's limit over the measured cost of a live run),
   not from CPU: a live run waits on the model most of the time.

4. **The installer's sizing waits for the measurement** (Task 1): a live run costs about 6 MiB, so
   once the sign-in burst is bounded, 25 people may fit today's 768 MiB and 1 CPU. The installer
   changes only if the 25-person run of Task 3 does not fit.

## File structure

- `cmd/aura/serve_delegation.go`, `cmd/aura/asset_processing_worker.go` (the wake listener takes
  several heats per channel), `cmd/aura/identity_heat.go`: Task 2.
- `compose.yaml`, `.env.example`, `internal/config/config_agui_run.go`, new packages
  `internal/hostlimits` (the cgroup read; its own package rather than `internal/config/host_limits.go`,
  since only serve reads it) and `internal/passwordqueue`, `cmd/aura/serve_host_limits.go`,
  `cmd/aura/serve_webui.go`: Task 3. The installer stays as it is (Decision 4).
- `internal/sandbox/usersandbox/browser_admission.go`: Task 4. `internal/db/db.go` stays: the
  pool was measured idle under 25 people.

## Task 1: what an active person and an idle half hour cost

- [x] Heap and CPU profile of Aura with 1, 8 and 16 people active at once (stand-in model, one
      cockpit turn each, 10 s a round), under raised caps so nothing is refused: in-use heap and
      RSS per live run, CPU-s per turn.
- [x] 30 minutes idle on the stack, per minute from the cgroups: Aura, ArcadeDB, Postgres. Each
      minute above 15 % is traced: Aura's spans in Tempo and ArcadeDB's query log for that minute.
- [x] Verification file `verification/2026-12-26-host-sized-limits.md`, section Task 1; prd.md §17
      records the cost of a live run and what the measurement does not prove.

## Task 2: the delegation loops wake on work

- [x] A migration: triggers on `ingestion_jobs` (insert, status change) and `paused_states` (a
      worker pause answered) notify `aura_ingestion_jobs` with the identity; `CreateBatch` stops
      notifying itself.
- [x] One listener for the process takes several heats per channel; the claim loop, the fan-out
      wake and the resume observer get one each. The nudge stays as it is.
- [x] Tests: a job created wakes the claim loop at once; a lost wake is taken by the minute sweep;
      an idle pass reads no identity.
- [x] E2E: a turn that delegates a background worker (stand-in model, `swarm_spawn`), claimed
      within 2 s; the delegation loops' CPU-s at idle before and after.

## Task 3: Aura's memory under a sign-in burst

- [x] At most K password hashes at once (the operator, 2026-12-26: argon2 stays as it is): a queue
      in front of Authula's POST routes and around Aura's own argon2id, K from Aura's CPU and
      memory.
- [x] Aura reads its cgroup's memory limit at boot and sets the Go runtime's soft limit to 90 % of
      it, unless `GOMEMLIMIT` is set.
- [x] The live-run cap is derived from the memory when `AURA_AGUI_RUN_MAX_LIVE` is unset, never
      below today's 16; `compose.yaml` forwards `AURA_SANDBOX_BROWSER_MAX_ACTIVE`.
- [x] E2E: 16 sign-ins at once under today's 768 MiB, Aura's peak; 25 people active at once,
      none refused with 503, no OOM.
- [x] The installer writes `AURA_CPUS` and `AURA_MEM_LIMIT` from the host only if the 25-person run
      does not fit today's 1 CPU and 768 MiB (Decision 4): it fits, so the installer is unchanged.

## Task 4: browser admission and the Postgres pool

- [x] Browser admission counts the memory a browser was measured to use, not its 2 GiB cap.
- [x] ~~`AURA_DB_MAX_CONNS`, and a default derived from the live-run cap and the scheduled runs.~~
      Not built: under 25 active people Aura's connections sat at 12-22, at most one active at a
      time (`pg_stat_activity`, every 2 s for a minute), so the pool of 10 waits for nothing.
- [x] E2E: browsers opened up to the derived limit; the pool under the 25 active people of Task 3.

## Task 5: the gate and the close

- [ ] Gate on the stack: 25 active people with the derived limits, no OOM, no 503, Aura's overhead
      under 2 s at p95; idle under 0.15 cores over a whole 30-minute cycle.
- [ ] Final whole-branch review (opus); the minors swept.
- [ ] The verification file closed, the ROADMAP updated, the plan deleted, the push, CI green.

### Ledger

- **Task 2 review (opus): approved, no Critical or Important.** Fixed after it: a complete fan-out
  whose parent is busy (its thread, a review, the live-run cap) counts as work, so its identity
  stays warm until the parent takes it, and the guessed 10 s window goes; the 15 s retry backoff
  has one source (`swarm.DelegationRetryBackoff`); a test ties the migration's channel to
  `documents.IngestionJobsChannel`. Accepted: an expired lease, after a restart, is taken up to a
  minute later (prd.md §15); a failed pass waits for the minute sweep, as idle-cost decided; the
  single shared listener has no unit test, and the Task 2 E2E (a claim in 1.4 s) is what fails
  without it.
- **Task 3 review (opus): approved, no Critical or Important.** Fixed after it: the queue now sits
  at the HTTP edge of every route that hashes (Authula's POSTs, bootstrap, the four reset routes,
  the onboarding provision, the password change), so a request that gives up leaves the queue and
  Aura's own calls to Authula's password service are covered; argon2id in `recovery_hash.go` is
  back as it was. The dead `memory` field, the wrong doc comment and the second copy of 16
  (`agui.DefaultRunMaxLive`) are gone; `applyHostLimits` reads an `fs.FS` and has its own test;
  `internal/passwordqueue` checks for leaked goroutines. Accepted: sign-out and the TOTP routes
  wait in the queue too, up to about 1.6 s during a burst of 16; a cgroup v2 limit outside the
  container's own namespace (a systemd unit, `cgroupns: host`) is not read and the defaults stay;
  an unreadable `memory.max` counts as no limit.
- **Task 4 review (opus): two Important, fixed.**
  - A POST whose body never arrives held the only password slot, and every sign-in waited behind
    it. The queue now reads the body first (1 MiB, 10 s) and only then takes a slot.
  - The 600 MiB browser peak had been measured on Chromes that loaded no page (the network's TLS
    proxy). It was measured again with real pages: 553 MiB at most, 452 on average. The figure
    stands, with its limits written down.
  - The minors, fixed:
    - a test ties the seven Aura routes that hash to the queue;
    - the boot log shows the queue's real size and the live-run cap the registry applies;
    - the OpenRouter mint, which the provision route waits on while it holds a slot, has a 30 s
      timeout;
    - the `.env.example` text names the browser memory limit.
  - Accepted: the provision, reset-start and password-change routes hold their slot for their
    whole handler, Telegram send and database writes included, bounded by those calls.
