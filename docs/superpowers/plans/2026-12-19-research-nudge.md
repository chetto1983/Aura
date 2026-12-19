# A note after the fourth search — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The fourth `document_search` or `web_search` result of a run carries one line telling the model it can hand the rest of the research to one worker through `swarm_spawn`.

**Architecture:**
- The agent loop counts this run's search calls, in the serial result loop of `internal/agent/llm_agent_dispatch.go`.
- When the count reaches 4, and the agent's registry has `swarm_spawn`, it appends a fixed note to that call's `run.Preview`.
- The tool-result event, the persisted turn and the next request therefore carry the same text.
- The `<delegation>` block gains one clause so the note and the rule agree.

**Tech Stack:** Go 1.27, `internal/agent`, `agenttest.FakeClient`.

**Spec:** `docs/superpowers/specs/2026-12-19-research-nudge-design.md`

## Global Constraints

- **Note text, verbatim, in English:**
  `[Aura note: this is your fourth search in this turn. If the answer still needs more searching or reading, hand the rest to ONE worker through swarm_spawn: one goal with the question, the answer format, and a source for each fact. Then answer from its report. If you are ready to answer now, ignore this note.]`
  - It is appended after the tool output, separated by `"\n\n"`.
- **Counted tools:** `document_search` and `web_search` only.
- **Threshold:** 4. Once per run.
- **Workers:** no note when `swarm_spawn` is not in the agent's registry.
- **Never gate:** no search is refused, delayed or altered other than by the appended note.
- **Files:** ≤600 LOC per file (`llm_agent.go` is at 590: the counter field and its comment must keep it ≤600). No comments unless the why is non-obvious.
- **Tests:** only the task's own, `go test -race -count=1 -run '<names>' ./internal/agent/` from WSL.
- **Commits:** by pathspec from WSL, with the lefthook recipe. No push until the operator's evaluation.
- **Paid VM run:** ask the operator first. The same three questions only: the full benchmark is ruled out.

## Review Focus

1. **A dedup or recovery round between searches.** A suppressed duplicate search (the `dedupSuppressed` result) must not count, since it never executed. Test: two identical consecutive searches, then three distinct ones, and the note lands on the fourth executed one.
2. **A resumed run.** `continue` starts a new run, so the counter starts again and the note may appear once more. Accepted by the spec ("once per run"); no test, recorded in the verification file.
3. **Parallel calls in one batch.** The note goes on the fourth in call order, never on two results. Test below.
4. **A refused or vetoed search** (BeforeTool veto, an unloaded deferred tool). It never ran and must not count. Same rule as 1, covered by counting only runs that reached `Execute`; tested with a veto hook.
5. **The persisted turn.** The stored tool turn on the VM must contain the note, or the next turn's replayed history differs from this turn's and the cache prefix breaks. This is checked in the VM E2E from `aura.conversation_turns`.

---

### Task 1: The note, live on the VM

**Files:**
- Create: `internal/agent/research_note.go`
- Create: `internal/agent/research_note_test.go` (package `agent_test`, alongside `llm_agent_hooks_test.go`)
- Modify: `internal/agent/llm_agent.go`: an `int` field `researchCalls` next to `recoveryAttempts`
- Modify: `internal/agent/llm_agent_dispatch.go`, the serial result loop: before `historyMessage` is built (around line 182), `run.Preview = a.noteResearch(calls[i].Function.Name, run)`
- Modify: `internal/agent/prompt.go:125`, the research paragraph of `<delegation>`: append `When a note says this is your fourth search, decide again.`
- Modify: `internal/agent/prompt_test.go`: `TestPrompt_LongResearchGoesToOneWorker` gains that sentence as a needle
- Create: `docs/superpowers/verification/2026-12-19-research-nudge.md`

**Interfaces:**
- Produces:
  - `const researchNote = "[Aura note: …]"` (the Global Constraints text);
  - `researchNoteAfter = 4`;
  - `func (a *LlmAgent) noteResearch(name string, run toolRun) string`.
  - It returns `run.Preview` unchanged, or with `"\n\n" + researchNote` appended.
  - It increments `a.researchCalls` only for a counted name whose run executed.
  - Use the same type the loop holds in `runsByIndex`, and whatever field marks "reached Execute"; `run.Refused` is the known veto marker.

- [ ] **Step 1: Write the failing tests** in `research_note_test.go`.
  - **Helpers:**
    - a `namedTool{name string}` (non-deferred, echoes its args);
    - a registry with `text_response`, `document_search`, `web_search`, `swarm_spawn` and `echo`;
    - a helper `notedIDs(req llm.Request) []string` that returns the `ToolCallID` of every `RoleTool` message containing `researchNote`.
  - **The tests read the last request,** `fc.Requests[len(fc.Requests)-1]`. Each search uses distinct args, so dedup does not trip, except in the dedup test.
  - **The tests:**
    - `TestResearchNoteOnTheFourthSearch`: four rounds of one `document_search` each (c1..c4), then `text_response`. `notedIDs == ["c4"]`.
    - `TestResearchNoteCountsWebSearch`: c1, c2 `document_search`; c3, c4 `web_search`. `notedIDs == ["c4"]`.
    - `TestResearchNoteOncePerRun`: six searches. `notedIDs == ["c4"]`.
    - `TestResearchNoteNeedsSwarmSpawn`: the same as the first, with a registry without `swarm_spawn`. `notedIDs` is empty.
    - `TestResearchNoteParallelBatch`: one round with five `document_search` calls c1..c5. `notedIDs == ["c4"]`.
    - `TestResearchNoteIgnoresOtherTools`: three searches and three `echo` calls interleaved. `notedIDs` is empty.
    - `TestResearchNoteSkipsVetoedSearch`: a `BeforeTool` hook vetoes c2 (pattern: `TestLlmAgentHooks_BeforeToolVetoSkipsExecution`). The searches are c1..c5. `notedIDs == ["c5"]`.
    - `TestResearchNoteSkipsSuppressedDuplicate`: c1 and c2 are identical `document_search` calls, so c2 is suppressed by dedup; then c3, c4, c5 are distinct. `notedIDs == ["c5"]`. If dedup only trips on a third identical call, adjust the fixture to the measured rule, and record that in the ledger.
  - Also add the needle to `TestPrompt_LongResearchGoesToOneWorker`.

- [ ] **Step 2: Run them and watch them fail.**
  Run: `go test -race -count=1 -run 'TestResearchNote|TestPrompt_LongResearchGoesToOneWorker' ./internal/agent/`
  Expected: a compile failure on `researchNote`. With a stub that returns `run.Preview`, the tests that expect `["c4"]`/`["c5"]` fail and the empty ones pass. The prompt test fails on the missing needle.

- [ ] **Step 3: Implement** `research_note.go`, the field, the one dispatch line and the prompt clause.
  - **The note goes on `run.Preview`,** not only on the history message. Then `toolResultEvent` (which the runner persists) and the next request carry the same text.
  - **Check the registry** with `a.registry.Get("swarm_spawn")`.

- [ ] **Step 4: Run the tests and watch them pass.** The same command as Step 2, then the package's prompt and dispatch neighbours:
  `go test -race -count=1 -run 'TestResearchNote|TestPrompt|TestLlmAgentHooks|TestLlmAgent' ./internal/agent/`
  Expected: ok.

- [ ] **Step 5: Commit**, from WSL by pathspec: `Note the fourth search of a run`. The body says why: three attempts at the start of the turn failed, and this note arrives when the research has turned long.

- [ ] **Step 6: VM E2E.**
  1. Coordinate the VM with the peers (ListAgents, ask first), then deploy: `bash scripts/lab_vm_deploy.sh aura`, after `systemctl stop aura.service` if the VM is still in the edge restart loop. Confirm `aura health=healthy image=aura:lab-<sha>`.
  2. Ask the operator for the paid run, about $1.50 for the three questions.
  3. Type qst_0209, qst_0489 and qst_0121 (text in `D:/tmp/vmq/erb3_q.json`) into the cockpit, a new chat each.
  4. **For each question, read from the VM's `aura.conversation_turns`:**
     - the tool calls by name;
     - whether the fourth search's stored turn contains `[Aura note:` (Review Focus 5);
     - whether `swarm_spawn` was called after it.
  5. **Read the context and the cost** from the cockpit footer. If a worker ran, find where its cost shows:
     - the footer;
     - or the `anthropic request … cost_usd` lines in `docker logs aura` between the turn's start and end.
     Add the worker's cost if the footer leaves it out.
  6. **Pass, per the spec:**
     - at least one question calls `swarm_spawn` after the note;
     - qst_0489 uses less context than 129.5k and costs less than $0.46, the worker included;
     - 0209 is right, 0489 rightly "not found", and 0121 no worse than its hedge.
     Otherwise revert the code commit (by `git revert`) and record why.

- [ ] **Step 7: Verification file** `docs/superpowers/verification/2026-12-19-research-nudge.md`. It gives:
  - the build and method;
  - the table per question against `2026-12-19-document-search-lighter-results.md`;
  - the keep-or-revert verdict;
  - what one sample per question does not prove;
  - the resumed-run note (Review Focus 2).

  Commit it, then stop and evaluate with the operator.
