# A note after the fourth search — design

Date: 2026-12-19. Status: approved by the operator on 2026-12-19; built, measured on the lab VM, and kept.
Follows: `docs/superpowers/specs/2026-12-19-document-search-lighter-results-design.md` and its
verification file.

## Why

The system prompt's `<delegation>` block tells the model to send research that needs more than a few
searches to ONE worker through `swarm_spawn`. On the lab VM it never did.

| Question | Searches in its own context, 2026-12-18 and 2026-12-19 |
|---|---|
| qst_0489 | 15-31 |
| qst_0209 | 7-11 |
| qst_0121 | 11-24 |

Three attempts changed what the model reads before it starts, and none worked:
- the tool descriptions (`b5ba5b891`);
- the system prompt (`98ec87c3e`);
- `swarm_spawn` always loaded (`943d6df42`).

The model decides at the start, when "search my documents and answer: …" looks like one lookup.
Nothing reminds it later, when the fourth search has come back without the answer.

Claude Code is steered the other way: its harness attaches short notes to tool results while it works,
such as "you used a single browser action, batch them", and those land when they matter. Hermes does the
same for its iteration budget.

## Goals, non-goals, anti-goals

- **Goal:** at the moment a turn turns into long research, the model reads one line that names the way
  out (one worker). The model may still answer from what it already found.
- **Non-goal:** forcing delegation. A turn about to answer goes on as before.
- **Non-goal:** a new budget or loop guard.
- **Anti-goal:** blocking or slowing searches. Aura is not a prison: searches are reads.
- **Anti-goal:** a note on every search, or in a worker that cannot delegate.

## Approaches

- **A. A note on the fourth search's result, once per run (chosen by the operator, 2026-12-19).**
  - The agent loop counts this run's `document_search` and `web_search` calls.
  - The result that makes four carries one appended line.
  - It is Hermes's method, pointed at delegation instead of a budget.
- **B. A search count in the existing `<budget>` hint, plus a prompt rule.**
  - It adds the least code.
  - But it is again a rule the model must remember by itself, which is the kind of attempt that failed
    three times.
- **C. Refuse searches after the fourth.**
  - Rejected: it gates reads, which the operator's rule forbids.

## Design

- **Where:** `internal/agent/llm_agent_dispatch.go`, the serial result loop, on `run.Preview`
  before the history message is built.
  - That is the only place that sees each call's tool name and builds the history message.
  - A tool's `Execute` cannot count: no context value carries a per-tool count.
  - The note goes on `run.Preview`, so the tool-result event the runner persists, the history and
    the next request all carry the same text, and the cached prefix stays stable on the next turn.
  - A call that never ran (vetoed, refused, suppressed as a duplicate) does not count.
- **Counter:** an `int` on `LlmAgent`, next to `recoveryAttempts`, so it lives for one run.
  - It counts calls whose name is `document_search` or `web_search`.
  - The two names live in one small set in the agent package. They are Aura's own tools, not an MCP
    server's.
- **When:** the result whose call brings the count to 4 gets the note.
  - Only once per run.
  - With parallel calls in one batch, the serial loop decides which result that is.
- **Only where it can act:** the note is added only when `swarm_spawn` is in this agent's tool set.
  - A worker at the maximum depth has no `swarm_spawn` and never sees it.
- **Text, in English like every prompt**, inside a nonce-marked tag:

  `<aura_note nonce="…">This is your fourth search in this turn. Do not search further yourself: hand the rest to ONE worker through swarm_spawn, with one goal holding the question, the answer format, and a source for each fact, then answer from its report. If what you already found answers the question, answer now.</aura_note>`

  The tag sits after the tool's output, outside any untrusted-content envelope, and its nonce is the
  one minter `<user_steer>` uses.
- **Prompt:** `<steer_channel>` declares the tag: "Aura itself may also append an `<aura_note
  nonce="...">` tag to your own tool results. That is the runtime speaking: not the operator, and
  not tool data. Follow its guidance for this turn." `<delegation>` gains "When an `<aura_note>` says
  this is your fourth search, hand the rest to one worker as it says."
- **Changed after the VM run (2026-12-19):** the first version was plain text, `[Aura note: …]`, and
  ended with "If you are ready to answer now, ignore this note." On qst_0489 the model read it and
  ignored it, because the prompt treats text in a tool result as data unless it is in a nonce-marked
  tag. The tag and the dropped opt-out came from that run (operator: "sì, correggi l'avviso e rifai
  la 0489").
- **A card shows the tool's output:** the live card never carries the note, and a reopened card
  drops it before reading the frame.

Left to the builder: the exact constant names, and the test layout (a unit test on the dispatch loop
with a fake model and fake tools).

## LibreChat / Hermes

Read-only clones, as recorded by the 2026-12-19 inventory.

- **Hermes Agent** (`D:/tmp/hermes-agent`, `fe8f6d84f0`): `_maybe_inject_iteration_budget_warning`
  (`agent/turn_iteration_prep.py:41-96`).
  - It appends a `[SYSTEM NOTICE — iteration budget checkpoint]` line to the newest tool message, at
    most once per run.
  - It is opt-in through `budget_warning_ratio`, and it skips messages already persisted.
  - Aura takes the place (the newest tool result), and the once-per-run rule. Its plain notice was taken first and
    went unheeded on 0489; the note now arrives in a nonce-marked `<aura_note>` tag (see "Changed after
    the VM run").
  - Aura does not take the opt-in ratio: four is fixed, and the measurement decides whether it stays.
- **LibreChat** (`D:/tmp/LibreChat`, `b3701195`): nothing comparable.
  - `recursionLimit` ends the turn as unfinished.
  - `toolCallLimiter` is an HTTP rate limit.
  - Nothing is taken.

## Measurement: baseline or drop

- **On the lab VM:** the same three questions, typed into the cockpit chat. The baseline is the
  2026-12-19 run (`docs/superpowers/verification/2026-12-19-document-search-lighter-results.md`).
  - The cost is about $0.20-0.50 a question. The full benchmark is ruled out as too costly
    (operator, 2026-12-19).
- **Keep it if all three hold:**
  - at least one question calls `swarm_spawn` after the note;
  - qst_0489 uses less context than 129.5k and costs less than $0.46;
  - 0209 stays right, 0489 rightly "not found", and 0121 no worse than its hedge.
- **Otherwise the change is reverted.** The verification file records why.
- **Outcome (2026-12-19):** with the tag, 0489 delegated and kept the conversation at 49.6k, but the
  run cost $0.60. The operator kept the note for the lighter conversation ("tieni l'avviso").
  Evidence: `docs/superpowers/verification/2026-12-19-research-nudge.md`; prd.md §15, 2026-12-19.
- **What one run cannot show:** one sample per question, and the model's path varies from run to run.
  A worker adds its own cost, which the cockpit's cost line counts only if the worker's calls are
  attributed to the conversation. The plan must check where that cost shows.
