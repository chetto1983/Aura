package agent

import (
	"slices"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/canonicaljson"
	"github.com/chetto1983/aura/internal/llm"
)

// dispatch runs the assistant's tool calls for one turn (D-14, P1 parallel).
// Runnable non-terminal calls execute concurrently; shared state changes stay
// serial and in original call order so the wire contract and cache stability hold.
func (a *LlmAgent) dispatch(ic InvocationContext, spanID [8]byte, requestID string,
	calls []llm.ToolCall, acc *turnUsage, yield func(*Event, error) bool,
) (done bool, infraErr error) {
	return a.dispatchCalls(ic, spanID, requestID, calls, acc, yield, false)
}

// dispatchCalls is dispatch. In a park round (llm_agent_park.go) nothing may answer ahead of
// the round's pauses: a dedup trip answers its calls through the stream and ends the batch
// without recovery or finalize, and done means only that the consumer stopped. The park
// round never hands it the terminal, so the terminal exits cannot fire there.
func (a *LlmAgent) dispatchCalls(ic InvocationContext, spanID [8]byte, requestID string,
	calls []llm.ToolCall, acc *turnUsage, yield func(*Event, error) bool, parkRound bool,
) (done bool, infraErr error) {
	// Partition: the FIRST text_response is the terminal; the rest are runnable.
	// terminalCount also tallies any EXTRA text_response calls so a double-terminal
	// step can be rejected below (a 2nd text_response was silently dropped before).
	terminalIdx := -1
	terminalCount := 0
	runnable := make([]int, 0, len(calls))
	for i := range calls {
		if calls[i].Function.Name == terminalTool {
			terminalCount++
			if terminalIdx < 0 {
				terminalIdx = i
			}
			continue
		}
		runnable = append(runnable, i)
	}

	// LOOP-01/F-003 (D-01): a terminal text_response is a FINAL answer, and native
	// tool-use semantics say any tool call present in the step means the turn is NOT
	// final. So a text_response alongside ANY runnable sibling OR a second
	// text_response is the untrusted shape F-003 exploited — reject the whole step
	// before any sibling hook/dedup/Execute runs and force a replan-or-finalize,
	// reusing the dedup-trip control flow. This is deliberately classification-
	// INDEPENDENT: the Mutating flag is untrustworthy while skill/task/swarm_spawn
	// stay unflagged (a Phase-35 classification-hardening gap), so "allow read-only
	// siblings" is unsafe — the whole mixed step is rejected (not option B).
	// appendSyntheticToolResults appends a RoleTool for every call id (the terminal
	// included) so the wire stays valid before the retry/finalize, which also closes
	// the latent double-terminal drop (D-01b).
	//
	// A stopped run has no replan to ask for: the person ended the turn. The terminal is
	// answered as not run and never runs, and the other calls alone go on to the batch below,
	// which answers each of them once, as on any stopped run (FW2-A m4).
	mixed := terminalIdx >= 0 && (len(runnable) > 0 || terminalCount > 1)
	if mixed && ic.Ctx.Err() != nil {
		terminals := slices.DeleteFunc(slices.Clone(calls), func(c llm.ToolCall) bool { return c.Function.Name != terminalTool })
		calls = slices.DeleteFunc(slices.Clone(calls), func(c llm.ToolCall) bool { return c.Function.Name == terminalTool })
		a.appendSyntheticToolResults(terminals, tools.ErrRunStopped.Error())
		runnable, terminalIdx = runnable[:0], -1
		for i := range calls {
			runnable = append(runnable, i)
		}
	} else if mixed {
		a.appendSyntheticToolResults(calls, "rejected: a terminal text_response cannot be combined with other tool calls or a second text_response; replan with a single final answer")
		if a.maybeRecover(terminalTool) {
			return false, nil
		}
		a.finalize(ic, spanID, requestID, "terminal_exclusivity", acc, yield)
		return true, nil
	}

	// Hook rewrites and dedup gate (D-14), serial and in order so the ring observes
	// the same fingerprint sequence as the old sequential loop. Rewrites happen
	// before dedup/audit/execution so every downstream contract sees one call shape.
	// A trip forces recovery-or-finalization like the budget trip; nothing in this
	// batch has executed yet, so every call gets a synthetic result, keeping the
	// wire valid before the retry/finalize.
	canon := make([][]byte, len(calls))
	vetoResults := make(map[int]tools.ToolResult)
	for _, i := range runnable {
		call := calls[i]
		if refusal, ok := a.unparkable[call.ID]; ok {
			vetoResults[i] = refusal
		} else if res, err := a.hooks.BeforeTool(ic.Ctx, call); err != nil {
			return false, err
		} else if approved, ok := a.approvedRun[call.ID]; ok && res != nil {
			vetoResults[i] = approvedHookRefusal(approved)
		} else if res != nil {
			if res.Call != nil {
				call = *res.Call
				calls[i] = call
			}
			if res.Result != nil {
				vetoResults[i] = *res.Result
			}
		}
		c := canonicaljson.CanonicalArgs(call.Function.Arguments)
		canon[i] = c
		if dedup, reason := ic.Budget.BeforeToolCall(call.Function.Name, c); dedup {
			a.appendSyntheticToolResults(calls, dedupSuppressed)
			if parkRound {
				return !a.yieldSyntheticResults(ic, spanID, calls, dedupSuppressed, false, yield), nil
			}
			if a.maybeRecover(call.Function.Name) {
				return false, nil
			}
			a.finalize(ic, spanID, requestID, reason, acc, yield)
			return true, nil
		}
	}

	// Execute the runnable calls (concurrently when >1) then process their results
	// serially in original call order: start events first, run, then per-call history
	// append + AfterToolResult + result event.
	if len(runnable) > 0 {
		startedAt := time.Now().UTC()
		for batchIndex, i := range runnable {
			if !yield(a.toolStartEvent(ic, spanID, calls[i], startedAt, batchIndex, len(runnable)), nil) {
				return true, nil
			}
		}
		runsByIndex := make(map[int]toolRunResult, len(runnable))
		batch := make([]llm.ToolCall, 0, len(runnable))
		execIndices := make([]int, 0, len(runnable))
		for _, i := range runnable {
			if res, ok := vetoResults[i]; ok {
				run := hookToolRunResult(calls[i], startedAt, res)
				_, approved := a.approvedRun[calls[i].ID]
				_, unparkable := a.unparkable[calls[i].ID]
				// A vetoed approval call never ran: it ends as an error, so the ledger and the
				// cockpit read a refusal, while the model reads the refusal text unchanged.
				if approved || unparkable {
					run.Refused, run.Err = true, res.Preview
				}
				runsByIndex[i] = run
				continue
			}
			execIndices = append(execIndices, i)
			batch = append(batch, calls[i])
		}
		runs := a.executeBatch(ic.Ctx, ic.Budget, batch, startedAt)
		for k, i := range execIndices {
			runsByIndex[i] = runs[k]
		}
		for _, i := range runnable {
			run := runsByIndex[i]
			if res, err := a.hooks.AfterTool(ic.Ctx, calls[i], run.Result); err != nil {
				return false, err
			} else if res != nil && res.Result != nil {
				run.Result = *res.Result
				run.Preview = renderToolResultForPrompt(calls[i].Function.Name, run.Result)
				if run.Result.Bytes == 0 {
					run.Result.Bytes = len(run.Result.Preview)
				}
				run.EndedAt = time.Now().UTC()
			}
			if run.Mutating {
				// The verify-on-stop gate needs to know WHAT was edited, not just that
				// something was. It rides the SAME condition deliberately: a call vetoed
				// by a BeforeTool policy hook, refused as an unloaded deferred tool, or
				// dispatched to an unknown name never reaches Execute and never sets
				// Mutating, so it must not leave an edited path behind — the gate would
				// then spend up to two model rounds demanding proof of a write that
				// policy blocked. A write that RAN and failed still counts: runTool sets
				// Mutating before execTool, and a failed write did touch the workspace.
				a.recordEditedPath(calls[i])
			}
			// The delivery gate (#192) pairs those edits with what send_file actually sent.
			a.recordDeliveredPath(calls[i], run.Result)
			// Full-promotion parity: if this run was a tool_search hit, promote the tools
			// it loaded (MetaActivatedTools) into a.activated so the NEXT turn's buildRequest
			// makes them callable WITH their schema. Race-free: this is the serial result
			// loop (executeBatch already joined); the concurrent batch only reads a.activated.
			a.promoteFromMeta(run.Result.Meta)
			run.Preview = a.withOperatorNote(run)
			run.Preview = a.noteResearch(calls[i].Function.Name, run.Executed && !run.Refused, run.Preview)
			historyMessage := llm.Message{Role: llm.RoleTool, ToolCallID: calls[i].ID, Content: run.Preview}
			if err := a.hooks.AfterToolHistory(ic.Ctx, calls[i], historyMessage); err != nil {
				return false, err
			}
			a.history = append(a.history, historyMessage)
			a.recordLoaded(calls[i].Function.Name, historyMessage.Content)
			// Dedup hashes the RAW result preview, not run.Preview: the prompt-facing
			// rendering wraps untrusted output in a per-call random nonce envelope
			// (AG-052), which would make every identical result look different and
			// defeat the progress veto. The underlying tool output is the stable signal.
			ic.Budget.AfterToolResult(calls[i].Function.Name, canon[i], []byte(run.Result.Preview))
			if !yield(a.toolResultEvent(ic, spanID, run), nil) {
				return true, nil
			}
		}
	}

	// Terminal: text_response ends the turn after the batch has run (D-13).
	if terminalIdx >= 0 && terminalIdx < len(calls) {
		terminalCall := calls[terminalIdx]
		return a.runTerminal(ic, spanID, requestID, terminalCall, acc, yield), nil
	}
	return false, nil
}
