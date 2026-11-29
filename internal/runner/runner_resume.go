package runner

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/obs"
)

var resumeBoundary = obs.NewGlobalBoundary("github.com/chetto1983/aura/internal/runner", obs.BoundaryConfig{
	Operation: "resume", Count: obs.RunnerResumeCallsID, Duration: obs.RunnerResumeDurationID,
})

// maybeAutoTitle names the conversation from the person's message without waiting for
// the answer. Its independent bounded context also covers a failed or interrupted main
// turn.
func (r *Runner) maybeAutoTitle(turnCtx context.Context, convID, userMessage string) {
	conv, err := r.Conv.Get(turnCtx, convID)
	if err != nil || conv.TitleSet {
		return // already titled (or unreadable) — nothing to do
	}
	fallback := conversations.FallbackTitle(userMessage)
	if fallback == "" {
		return
	}
	if r.breaker != nil && r.breaker.Allow() != nil {
		r.persistAutoTitle(turnCtx, convID, fallback)
		return
	}
	key := newSessionKey(turnCtx, convID)
	if _, loaded := r.titleFlights.LoadOrStore(key, struct{}{}); loaded {
		return
	}

	runtime := r.llmSnapshot(turnCtx)
	r.wg.Go(func() {
		defer r.titleFlights.Delete(key)
		ctx := context.WithoutCancel(turnCtx) // load-bearing: turnCtx cancels on Turn return
		ctx, cancel := context.WithTimeout(ctx, r.titleTimeout)
		defer cancel()
		title, gerr := conversations.GenerateTitle(ctx, runtime.Client, runtime.Config.Model, userMessage)
		if gerr != nil || title == "" {
			// Do not attach convID or gerr: both may contain user/provider-controlled text,
			// which would let control characters forge adjacent text-handler log records.
			slog.Warn("runner: auto-title generation failed")
			title = fallback
		}
		r.persistAutoTitle(turnCtx, convID, title)
	})
}

func (r *Runner) persistAutoTitle(turnCtx context.Context, convID, title string) {
	if title == "" {
		return
	}
	// A provider timeout must not cancel the fallback's persistence.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(turnCtx), backgroundWriteTimeout)
	defer cancel()
	if err := r.Conv.SetTitleIfNull(ctx, convID, title); err != nil {
		slog.Warn("runner: auto-title persistence failed")
	}
}

// declinedContent is the RoleTool body injected when the user declines a pause
// (D-A3-01): the model sees a benign "declined" answer and adapts/continues.
const declinedContent = "user declined to answer"

// cancelledContent is the RoleTool body injected for every open ask_user call when
// the user cancels the turn (D-A3-01 / CR-01). persistPause already wrote the
// assistant ask_user tool_call turn; cancel must answer each dangling tool_call so
// the rehydrated history stays wire-valid (no assistant tool_call without a
// matching tool response). The caller then auto-resolves the paused_states rows and
// treats the cancel as a turn termination (no further Turn(nil) is driven).
const cancelledContent = "user cancelled the request"

// SubmitAnswer resolves ONE pending pause with the three-action model (D-A3-01) and
// injects the answer into the conversation history so the next Turn(convID, nil)
// drives a fresh round over a wire-valid history (SC-4). It returns the remaining
// unresolved-pending count so the caller knows when remaining==0 to continue.
//
//   - accept  → the answer is injected as RoleTool{ToolCallID:<original>, Content}.
//   - decline → a "user declined" RoleTool is injected so the model adapts.
//   - cancel  → the turn is aborted via the Stop auto-resolve path (no injection);
//     the caller should treat a cancel as a turn termination.
//
// A call the host parked (a tool_approval pause) is answered on its record in the same tx: an
// accept injects nothing, since the continuation runs the call, and a decline injects D12's text.
func (r *Runner) SubmitAnswer(ctx context.Context, token string, resp ResponseInput) (_ ResolveDirective, err error) {
	ctx, end := resumeBoundary.Start(ctx)
	defer end.PanicSafe(&err)
	pending, err := r.pause.GetByToken(ctx, token)
	if err != nil {
		return ResolveDirective{}, fmt.Errorf("submit answer: %w", err)
	}
	if err := validatePendingResumeDecision(pending, resp); err != nil {
		return ResolveDirective{}, fmt.Errorf("submit answer: %w", err)
	}
	unlock, err := r.lockParkRound(ctx, pending.ConversationID, pending)
	if err != nil {
		return ResolveDirective{}, fmt.Errorf("submit answer: %w", err)
	}
	defer unlock()
	if resp.Action == askuser.ActionCancel {
		return r.cancelConversation(ctx, pending.ConversationID)
	}

	// Claim the pause AND append its answer turn in ONE cross-store tx (D-03/LOOP-03).
	// MarkResumed's RowsAffected==0 gate returns ErrPauseNotFound for an unknown or
	// already-resumed token, so a duplicate resume claims nothing and injects nothing; an
	// AppendTurn failure after the claim rolls the whole tx back, leaving resumed_at IS
	// NULL so the user can retry. The WHERE resumed_at IS NULL conditional update IS the
	// idempotency key (D-06), so the old claimed-without-answer residual is now
	// structurally impossible — no more split MarkResumed → injectAnswer.
	claim, err := r.operatorResumeClaim(ctx, token, pending, resp)
	if err != nil {
		return ResolveDirective{}, fmt.Errorf("submit answer: %w", err)
	}
	if err := r.resumeCommitter.CommitResume(ctx, claim); err != nil {
		return ResolveDirective{}, fmt.Errorf("submit answer: %w", err)
	}
	r.recordToolApprovalGrants(ctx, claim)
	r.releaseAfterClaims(ctx, pending.ConversationID, claim)
	if err := r.applyResumeHook(ctx, pending, resp); err != nil {
		return ResolveDirective{}, fmt.Errorf("submit answer: %w", err)
	}
	remaining, err := r.remainingPending(ctx, pending.ConversationID)
	if err != nil {
		return ResolveDirective{}, err
	}
	return classifyResolve(pending, resp.Action, remaining), nil
}

// SubmitAnswers resolves MANY pending pauses in ONE cross-store tx (D-04/LOOP-02): it
// claims ALL pauses (sorted-token, deadlock-free) then appends ALL answers, replacing the
// pre-34-06 inject-first bug (which appended every answer BEFORE the batch claim). Cancel
// actions short-circuit to the Stop auto-resolve path for the whole conversation. Returns
// the remaining count.
func (r *Runner) SubmitAnswers(ctx context.Context, answers map[string]ResponseInput) (remaining int, err error) {
	ctx, end := resumeBoundary.Start(ctx)
	defer end.PanicSafe(&err)
	if len(answers) == 0 {
		return 0, nil
	}
	// Resolve and validate EVERY token before any cancel side effect or transactional
	// claim. One disallowed decision therefore leaves the entire batch retryable.
	pendings, convID, err := r.loadAndValidateResumeAnswers(ctx, answers)
	if err != nil {
		return 0, fmt.Errorf("submit answers: %w", err)
	}
	unlock, err := r.lockParkRound(ctx, convID, slices.Collect(maps.Values(pendings))...)
	if err != nil {
		return 0, fmt.Errorf("submit answers: %w", err)
	}
	defer unlock()
	for token, resp := range answers {
		if resp.Action != askuser.ActionCancel {
			continue
		}
		directive, err := r.cancelConversation(ctx, pendings[token].ConversationID)
		if err != nil {
			return 0, err
		}
		return directive.Remaining, nil
	}

	// Claim-all-then-append-all in one tx: a duplicate/concurrent batch serializes on the
	// conditional update and the whole tx rolls back → exactly one answer per pause, no
	// orphan RoleTool turns; the loser gets ErrPauseNotFound (D-04/D-06).
	claims := make([]ResumeClaim, 0, len(answers))
	for token, resp := range answers {
		claim, err := r.operatorResumeClaim(ctx, token, pendings[token], resp)
		if err != nil {
			return 0, fmt.Errorf("submit answers: %w", err)
		}
		claims = append(claims, claim)
	}
	if err := r.resumeCommitter.CommitResumeBatch(ctx, claims); err != nil {
		return 0, fmt.Errorf("submit answers: %w", err)
	}
	r.recordToolApprovalGrants(ctx, claims...)
	r.releaseAfterClaims(ctx, convID, claims...)
	for token, resp := range answers {
		if err := r.applyResumeHook(ctx, pendings[token], resp); err != nil {
			return 0, fmt.Errorf("submit answers: %w", err)
		}
	}
	return r.remainingPending(ctx, convID)
}

// ValidateResumeAnswers is the AG-UI preflight used to map a policy refusal to HTTP
// 403 before SubmitAnswers. SubmitAnswers repeats the same persisted-policy check so
// another caller cannot bypass it and a pause changed between preflight and claim still
// fails closed.
func (r *Runner) ValidateResumeAnswers(ctx context.Context, answers map[string]ResponseInput) error {
	_, _, err := r.loadAndValidateResumeAnswers(ctx, answers)
	return err
}

func (r *Runner) loadAndValidateResumeAnswers(ctx context.Context, answers map[string]ResponseInput) (map[string]askuser.Pending, string, error) {
	pendings := make(map[string]askuser.Pending, len(answers))
	var convID string
	for token, resp := range answers {
		pending, err := r.pause.GetByToken(ctx, token)
		if err != nil {
			return nil, "", err
		}
		if err := validatePendingResumeDecision(pending, resp); err != nil {
			return nil, "", err
		}
		pendings[token] = pending
		convID = pending.ConversationID
	}
	return pendings, convID, nil
}

func (r *Runner) applyResumeHook(ctx context.Context, pending askuser.Pending, resp ResponseInput) error {
	if r.resumeHook == nil || len(pending.ResumeContext) == 0 || isParkRoundPause(pending) {
		return nil
	}
	return r.resumeHook(ctx, pending, resp)
}

// answerTurn builds the RoleTool answer turn keyed by the pause's original tool_call_id
// (SC-4 wire-correctness): decline injects the "user declined" marker; accept/cancel
// inject the supplied content. Scheduled approvals provide their already-applied outcome.
// Interactive answers require visible closure; cancel and worker-owned answers do not
// restart the parent. Seq is left 0 — the committer reserves it under the
// conversation row-lock inside its tx (the split fallback lets AppendTurn allocate it).
func (r *Runner) answerTurn(pending askuser.Pending, resp ResponseInput) conversations.AppendTurnParams {
	content := resp.Content
	if resp.Action == askuser.ActionDecline {
		content = declinedContent
	}
	if sc := scheduledApprovalAnswer(pending, resp); sc != "" {
		content = sc
	}
	return conversations.AppendTurnParams{
		ConversationID: pending.ConversationID,
		Role:           llm.RoleTool,
		ToolCallID:     pending.ToolCallID,
		Content:        withVisibleReply(pending, resp, content),
	}
}

// withVisibleReply appends the visible-reply instruction to an interactive accept or decline.
// Empty accepts must stay invalid rather than become valid through this instruction.
func withVisibleReply(pending askuser.Pending, resp ResponseInput, content string) string {
	if (resp.Action == askuser.ActionAccept || resp.Action == askuser.ActionDecline) &&
		pending.OwningWorkerID == "" && strings.TrimSpace(content) != "" {
		content += "\n\nAlways respond to the user with a visible assistant message explaining the outcome or next step. " +
			"Do not end silently after tool calls. Do not claim success unless the requested action actually succeeded."
	}
	return content
}

// scheduledApprovalAnswer returns the RoleTool content that tells a resumed model the
// outcome of an on-channel scheduled-task approval, or "" when pending is not one (the
// caller keeps the ordinary answer and visible-response instruction).
//
// Without it, accepting a model-relayed scheduled_task_approval pause injects only the raw
// button value ("yes"): the operator-origin activation happens in the resume transaction as a
// SILENT side-effect, so the resumed model — never told the task is now active — re-runs
// task schedule and relays a fresh approval, looping on every accept (fix-plan 1.7 E2E
// BUG-1B). The explicit answer gives the model closure: accept → active + do-not-reschedule;
// decline → cancelled + do-not-reschedule. The id is whole and the answer carries no payload:
// measured twice on 2026-11-28, the model copied the eight-character id it used to carry into
// task run_now, which refused it as an invalid UUID.
func scheduledApprovalAnswer(pending askuser.Pending, resp ResponseInput) string {
	rc := scheduledApprovalContext(pending)
	if rc == nil || rc.TaskID == "" {
		return ""
	}
	switch resp.Action {
	case askuser.ActionAccept:
		answer := fmt.Sprintf("Operator APPROVED scheduled task %s. It is now ACTIVE. "+
			"Scheduling is already complete. Confirm the approval to the operator and do "+
			"NOT call task schedule again for it.", rc.TaskID)
		if rc.Delivers != "" {
			// Measured 2026-11-12: without it the model confirmed a third party's address that
			// the operator's own route never reaches.
			answer += " Its result: " + rc.Delivers + " Tell the operator exactly this: nobody else receives it."
		}
		return answer
	case askuser.ActionDecline:
		return fmt.Sprintf("Operator REJECTED scheduled task %s. It has been cancelled and will not fire. "+
			"Acknowledge the rejection to the operator and do NOT re-schedule it.", rc.TaskID)
	default:
		return ""
	}
}

// injectAnswer appends the RoleTool answer turn directly (NOT through the committer). It
// serves only the cancel path (cancelPauses): each ask_user tool_call the cancel resolved
// is answered so the rehydrated history stays wire-valid.
func (r *Runner) injectAnswer(ctx context.Context, pending askuser.Pending, resp ResponseInput) error {
	if err := r.Conv.AppendTurn(ctx, r.answerTurn(pending, resp)); err != nil {
		return fmt.Errorf("inject resume answer: %w", err)
	}
	return nil
}

// cancelConversation aborts the whole turn (D-A3-01) through cancelPauses: the parked
// turn's records close with their own answers, every other pause is auto-resolved, and each
// ask_user tool_call it resolved gets a terminating RoleTool answer (CR-01 — persistPause
// already wrote the assistant ask_user call(s), so each must be answered to keep the
// rehydrated history wire-valid). The caller treats a cancel as a turn termination — it does
// NOT drive a fresh Turn(convID, nil) afterward. Returns the remaining count (0 after
// auto-resolve).
func (r *Runner) cancelConversation(ctx context.Context, conversationID string) (ResolveDirective, error) {
	if err := r.cancelPauses(ctx, conversationID); err != nil {
		return ResolveDirective{}, fmt.Errorf("submit answer (cancel): %w", err)
	}
	remaining, err := r.remainingPending(ctx, conversationID)
	if err != nil {
		return ResolveDirective{}, err
	}
	return ResolveDirective{Outcome: OutcomeTerminated, Remaining: remaining}, nil
}

// cancelPauses ends every open pause of the conversation, in this order: the parked turn's
// records (D4.6), the list of the other pending pauses, their bulk resolve, then their answers.
// The answers come last so a resolve that migration 0160's trigger refuses, because a park
// round committed a record after the close, appends nothing and the cancel can be retried.
// An append that fails after the resolve leaves a resolved pause without its answer, which
// the history loader answers with its crash stand-in.
func (r *Runner) cancelPauses(ctx context.Context, conversationID string) error {
	if err := r.cancelParkedTurn(ctx, identityctx.IdentityID(ctx), conversationID); err != nil {
		return err
	}
	pendings, err := r.pause.ListPending(ctx, conversationID)
	if err != nil {
		return err
	}
	if err := r.pause.AutoResolveForConversation(ctx, conversationID); err != nil {
		return err
	}
	// The parked turn's close released nothing while a draft still waited.
	if slices.ContainsFunc(pendings, isDraftReview) {
		r.releaseIfClosed(ctx, conversationID)
	}
	for _, p := range pendings {
		if p.OwningWorkerID != "" {
			continue
		}
		if err := r.injectAnswer(ctx, p, ResponseInput{Action: askuser.ActionCancel, Content: cancelledContent}); err != nil {
			return err
		}
	}
	return nil
}

// PendingFor returns the still-unresolved pauses for a conversation in FIFO order
// (priority DESC, created_at ASC) — the REPL reads it to render each prompt inline.
func (r *Runner) PendingFor(ctx context.Context, conversationID string) ([]askuser.Pending, error) {
	pending, err := r.pause.ListPending(ctx, conversationID)
	if err != nil {
		return nil, fmt.Errorf("pending for %s: %w", conversationID, err)
	}
	return pending, nil
}

// remainingPending returns the count of still-unresolved pendings for a conversation.
func (r *Runner) remainingPending(ctx context.Context, conversationID string) (int, error) {
	pending, err := r.pause.ListPending(ctx, conversationID)
	if err != nil {
		return 0, fmt.Errorf("remaining pending: %w", err)
	}
	return len(pending), nil
}

// toResumeAnswer maps the caller-facing ResponseInput onto the Store's AM-02
// {action, content} payload.
func toResumeAnswer(resp ResponseInput) askuser.ResumeAnswer {
	content := resp.Content
	if resp.Action == askuser.ActionDecline {
		content = declinedContent
	}
	return askuser.ResumeAnswer{Action: resp.Action, Content: content}
}

// resumeClaim is the claim every resolve path commits: an operator's, a batch's and the
// expiry sweep's. A pause of a retired challenge type resolves expired with the legacy text
// whatever the answer (D15).
func (r *Runner) resumeClaim(token string, pending askuser.Pending, resp ResponseInput) ResumeClaim {
	if retiredChallengeType(pending) {
		resp = ResponseInput{Action: askuser.ActionExpired, Content: legacyText}
	}
	turn := r.answerTurn(pending, resp)
	answer := toResumeAnswer(resp)
	answer.Content = turn.Content
	return ResumeClaim{Token: token, Answer: answer, Turn: turn,
		ExpectActionID: pending.PendingActionID, OwningWorkerID: pending.OwningWorkerID,
		toolApproval: toolApprovalDecisionFor(pending, resp), draftReview: isDraftReview(pending)}
}

// Stop terminates the conversation lifecycle (D-A1-06 / Req#11): it closes the parked turn
// and auto-resolves every orphan pending (cancelPauses; zero unresolved rows after), drains
// every accepted memory capture through the current watermark, and joins the auto-title and
// teacher WaitGroup with bounded waits so a hung worker cannot wedge shutdown (goleak-clean,
// D-A5-01).
func (r *Runner) Stop(ctx context.Context, convID string) error {
	resolveErr := r.cancelPauses(ctx, convID)
	r.evictSessionToolState(convID)
	var captureErr error
	if r.memoryCaptures != nil {
		captureErr = r.flushMemoryCaptures(ctx, r.memoryCaptures.AcceptedSequence())
	}
	if !r.waitWorkers(r.stopTimeout) {
		// The drain timed out — surface it, but the auto-resolve already ran.
		if resolveErr != nil && captureErr != nil {
			return fmt.Errorf("stop %s: auto-resolve: %v; memory capture drain: %v; background workers did not drain in %s",
				convID, resolveErr, captureErr, r.stopTimeout)
		}
		if resolveErr != nil {
			return fmt.Errorf("stop %s: auto-resolve: %w (and background workers did not drain in %s)", convID, resolveErr, r.stopTimeout)
		}
		if captureErr != nil {
			return fmt.Errorf("stop %s: memory capture drain: %w (and background workers did not drain in %s)",
				convID, captureErr, r.stopTimeout)
		}
		return fmt.Errorf("stop %s: background workers did not drain within %s", convID, r.stopTimeout)
	}
	if resolveErr != nil && captureErr != nil {
		return fmt.Errorf("stop %s: auto-resolve: %v; memory capture drain: %v", convID, resolveErr, captureErr)
	}
	if resolveErr != nil {
		return fmt.Errorf("stop %s: auto-resolve: %w", convID, resolveErr)
	}
	if captureErr != nil {
		return fmt.Errorf("stop %s: memory capture drain: %w", convID, captureErr)
	}
	return nil
}

// evictSessionToolState reclaims the conversation's per-session tool state so a
// long-running `serve` daemon does not leak it as conversations come and go (audit
// R-41 / AP-16). It ranges the tool registry and calls Evict(convID) on every tool
// implementing tools.SessionEvictor (todo_write's list, shell_exec's tracked cwd,
// plugin_pack's approvals), THEN evicts the gateway's session grants — which live
// OUTSIDE the tool registry, so the registry-ranging loop cannot reach them (Phase-35
// R-41). sessionID == conversationID per D-26. Each
// Evict is idempotent, self-locked, and nil-safe, so this is safe on a conversation
// with no tracked state.
func (r *Runner) evictSessionToolState(convID string) {
	if r.registry != nil {
		for _, t := range r.registry.All() {
			if ev, ok := t.(tools.SessionEvictor); ok {
				ev.Evict(convID)
			}
		}
	}
	r.gateway.EvictSession(convID) // nil-Gateway-safe; the ledger is outside the registry
}

// waitWorkers blocks until the worker WaitGroup drains or the timeout elapses,
// returning true on a clean drain. The wg-drain waiter is (re)armed under stopMu: while a
// worker is still running, stopDone stays non-nil so repeated Stop reuses the SAME
// waiter — a hung worker leaves exactly ONE blocked waiter regardless of how many times
// Stop is called (D-14/LOOP-11/F-045: the old per-call `go wg.Wait()` leaked one waiter
// per Stop). On a clean drain the waiter resets stopDone to nil, so a Stop that runs AFTER
// a worker was spawned post-drain re-arms a fresh waiter and actually joins it
// (WR-02: the pre-fix one-shot sync.Once closed stopDone permanently, so every later Stop
// read the already-closed channel and returned "drained" while a new worker was in flight).
//
// Scope fence: conversations/sweeper.go's Stop has the analogous per-call-waiter pattern,
// but it is called once at daemon shutdown and F-045 names runner_resume.go only — leave
// it for a Phase-35 pass, do NOT touch sweeper.go here.
func (r *Runner) waitWorkers(timeout time.Duration) bool {
	r.stopMu.Lock()
	if r.stopDone == nil {
		done := make(chan struct{})
		r.stopDone = done
		go func() {
			r.wg.Wait()
			r.stopMu.Lock()
			r.stopDone = nil
			r.stopMu.Unlock()
			close(done)
		}()
	}
	done := r.stopDone
	r.stopMu.Unlock()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}
