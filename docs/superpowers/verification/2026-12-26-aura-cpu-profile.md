# Aura's CPU per turn, profiled (2026-12-26)

The concurrent-people run (`2026-12-26-concurrent-people.md`) read Aura's CPU from `docker stats`
peaks and found 1.1 CPU-s per turn at 8 people and 2.2 at 16. The hundred-people spec took that as
growth faster than linear. This run profiles the process instead. **The growth is not in the turn.**
The peaks were logins, and the cost that does grow is a background replay of every stored turn,
every minute.

## Tree and stack

- Aura `3fdc652b6` (the image on the stack), built again with `go build -overlay` adding one file
  that serves `net/http/pprof` on the container's loopback. The file stayed in the scratchpad and
  is not in the tree.
- The single-host stack in a cloud container with 4 cores and 16 GB. Aura was capped at 3 CPUs
  and 3 GiB, with 20 browsers, as in the second run of the concurrent-people file. ArcadeDB was
  real, and so was the embedder: EmbeddingGemma 300M Q8_0 on llama.cpp's CPU build.
- The stand-in model was the same as in the concurrent-people run: 3 s per completion, three rounds
  per turn, and `document_search`, memory recall, a shell command, `tool_search` and the browser on
  every turn.
- 16 persona identities plus the operator, with 7,931 stored turns and 118 conversations.

## Method

- **The load.** For N = 1, 4, 8 and 16 people, each person runs one warm-up turn, then turns back
  to back for 90 s in the same thread.
- **The CPU.** Aura's CPU is the delta of its cgroup's `cpuacct.usage` over the steady phase. A
  60 s CPU profile was taken during that phase.
- **The two suspects.** 16 logins at once were measured the same way, and so was the idle process,
  with a 120 s profile.

## Results

| People | Steady turns | p50 | p95 | Aura CPU | CPU-s per turn | Aura cores busy |
|---|---|---|---|---|---|---|
| 1 | 7 | 13.0 s | 13.1 s | 8.5 s | 1.21 | 0.09 |
| 4 | 28 | 13.1 s | 14.4 s | 12.1 s | 0.43 | 0.13 |
| 8 | 56 | 13.6 s | 15.7 s | 17.3 s | 0.31 | 0.18 |
| 16 | 96 | 17.0 s | 19.3 s | 25.6 s | 0.27 | 0.24 |

- **The cost fits a line.** Fitted on the four rows: about **0.08 cores of background plus 0.18
  CPU-s per turn**. The fit is within 0.6 CPU-s at every row. The cost per turn falls with N
  because the background is shared out over more turns.
- **The rise in p50 at 16 is not Aura's.** Aura used 0.24 of its 3 CPUs. The host's 4 cores were
  shared with 16 boxes, each running the shell command (a SHA-256 of 40 MB), plus their browsers.

### Where the CPU goes

From the 60 s profile at each N. Each figure is cumulative, in CPU-s over 60 s.

| Function | 1 | 4 | 8 | 16 | Scales with |
|---|---|---|---|---|---|
| `conversations.ValidateFinalRequestBudget` (tiktoken over the whole request) | 0.30 | 1.14 | 2.51 | 3.54 | turns: about 0.067 CPU-s per turn at every N |
| `runner.(*DeleteReconciler).reconcile` | 0.80 | 0.74 | 0.75 | 0.74 | neither: it is fixed |
| `runtime.gcBgMarkWorker` | 0.48 | 0.82 | 1.54 | 1.86 | allocations |

- **The largest cost per turn is token counting.** `ValidateFinalRequestBudget` counts the tokens
  of every model request in full with tiktoken-go, whose regular expressions run on `regexp2`, a
  backtracking engine. At 16 people this is 30% of Aura's CPU. It grows with the length of the
  request, so a long thread costs more on every round.

### The burst: logins

- **16 people signing in at once** cost 6.88 CPU-s in 2.75 s: 2.5 cores, about 0.43 CPU-s per
  sign-in. Password hashing is meant to be expensive.
- **This was the 269% peak** of the concurrent-people run. Its warm-up signed 16 people in at
  once, and the `docker stats` peak caught that.

### The growth: the projection replay, every minute

- **Idle**, with nobody active, Aura used 0.069 cores and ArcadeDB 0.120 cores.
- **The 120 s idle profile** spent 1.73 of its 6.70 CPU-s in `DeleteReconciler.reconcile`, almost
  all of it in `ConversationProjector.replay` and `ApplyConversationProjection`.
- **The code does this:**
  - `NewDeleteReconciler(run, time.Minute)` (`cmd/aura/chat_boot.go:556`) runs
    `ReconcileConversationProjection` every minute;
  - for every identity, that calls `ConversationProjector.Reconcile`, which "replays PostgreSQL
    from the beginning" (`internal/runner/runner_memory_projection.go:343`);
  - each pass reads every stored turn and writes it to ArcadeDB again.
- **The cost per minute is therefore proportional to all the turns ever stored**, for every
  identity, whether anyone is active or not. Here that was 7,931 turns, for about 0.87 Aura CPU-s
  a minute plus most of ArcadeDB's idle CPU.

## Reading

- **The answer.** Aura's CPU per turn does not grow with the number of people at once.
- **What grows with time and with people** is the projection replay: O(stored turns) every
  minute.
  - It was not measured past 7,931 turns.
  - If its cost stays linear, as the code suggests, 100 people with 2,000 turns each (200,000
    turns) would cost Aura about 22 CPU-s a minute, and ArcadeDB more.
  - A pass that takes longer than a minute would then run without pause.
- **What to change, in order:**
  1. **The replay** becomes incremental from a stored cursor. The full replay runs on a long timer,
     or only after a failure.
  2. **The budget count** is estimated, or cached per message, rather than recounted in full on
     every round. tiktoken stays for the requests near the limit.
  3. **Sign-ins in a burst** stay as they are: a hash costs what it costs, and sessions last.

## What this does not prove

- **Not a real model.** The stand-in returns at once after its 3 s sleep, and its requests are
  short.
- **Request length.** With a real model, the requests and the token count are longer.
- **The replay's growth past 7,931 turns.** The linear figure is read in the code, not measured. A
  run with 100,000 or more stored turns is owed.
- **Not the lab VM.** The VM is not reachable from this session.
- **Not memory.** The heap was not profiled.
