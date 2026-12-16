//go:build db_integration

package runner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// parkedForResolve runs a turn that parks calls on the real stores, with the record store wired
// on the runner as chat_boot wires it, and returns each parked call's pause token.
func parkedForResolve(t *testing.T, pool *pgxpool.Pool, calls ...llm.ToolCall) (*Runner, string, map[string]string) {
	t.Helper()
	r, _, convID := newParkIntegrationRunner(t, pool, nil, calls...)
	store := toolapprovals.NewStore(pool)
	r.toolApprovals = store
	if _, err := drain(r.Turn(ownerCtx(), convID, new("tidy up"))); err != nil {
		t.Fatalf("turn: %v", err)
	}
	records, err := store.Open(ownerCtx(), localIdentityID, convID)
	if err != nil || len(records) != len(calls) {
		t.Fatalf("open records = %+v, %v; want one per parked call", records, err)
	}
	tokens := make(map[string]string, len(records))
	for _, rec := range records {
		tokens[rec.ToolCallID] = rec.PauseToken
	}
	return r, convID, tokens
}

type recordRow struct{ status, scope, operator string }

func readRecord(t *testing.T, pool *pgxpool.Pool, token string) recordRow {
	t.Helper()
	var row recordRow
	asOwner(t, pool, localIdentityID, func(tx pgx.Tx) error {
		return tx.QueryRow(ownerCtx(), `SELECT status, coalesce(approval_scope, ''), coalesce(operator_id::text, '')
			FROM aura.tool_approvals WHERE pause_token = $1`, token).Scan(&row.status, &row.scope, &row.operator)
	})
	return row
}

func toolAnswers(t *testing.T, pool *pgxpool.Pool, convID, callID string) []string {
	t.Helper()
	var answers []string
	asOwner(t, pool, localIdentityID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ownerCtx(), `SELECT content FROM aura.conversation_turns
			WHERE conversation_id = $1 AND role = 'tool' AND tool_call_id = $2 ORDER BY seq`, convID, callID)
		if err != nil {
			return err
		}
		answers, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	return answers
}

// Two surfaces accept the same card at once. Under the thread lock the loser is told the thread
// is busy; with each holding its own lock both reach the transaction, and the record's one-shot
// decision lets one through.
func TestAcceptClaimsOnceAcrossSurfaces(t *testing.T) {
	pool := migratedRunnerPool(t)
	for name, held := range map[string]bool{"taking the thread lock": false, "under a held lock": true} {
		t.Run(name, func(t *testing.T) {
			r, convID, tokens := parkedForResolve(t, pool, agenttest.MakeToolCall("G", "skill_manage", gatedDeleteArgs))
			token := tokens["G"]
			accept := ResponseInput{Action: askuser.ActionAccept, Content: optionValue(t, r.pause, token, gateway.ScopeOnce)}
			ctx := ownerCtx()
			if held {
				ctx = WithThreadLockHeld(ctx)
			}
			var errs [2]error
			var wg sync.WaitGroup
			start := make(chan struct{})
			wg.Go(func() { <-start; _, errs[0] = r.SubmitAnswer(ctx, token, accept) })
			wg.Go(func() { <-start; _, errs[1] = r.SubmitAnswers(ctx, map[string]ResponseInput{token: accept}) })
			close(start)
			wg.Wait()

			wins := 0
			for _, err := range errs {
				switch {
				case err == nil:
					wins++
				case errors.Is(err, askuser.ErrPauseNotFound), !held && errors.Is(err, ErrThreadBusy):
				default:
					t.Fatalf("loser error = %v, want the pause already resolved or the thread busy", err)
				}
			}
			if wins != 1 {
				t.Fatalf("errors = %v, want exactly one accept", errs)
			}
			if got := readRecord(t, pool, token); got.status != "accepted" || got.operator != localIdentityID || got.scope != "once" {
				t.Fatalf("record = %+v, want accepted once by %s", got, localIdentityID)
			}
			if answers := toolAnswers(t, pool, convID, "G"); len(answers) != 0 {
				t.Fatalf("tool turns for G = %q, want none until the call runs", answers)
			}
		})
	}
}

// Review Focus 1: a tool_approval context no park wrote has no record, so no answer resolves it
// and the expiry sweep leaves it alone instead of stopping on it.
func TestForgedContextAcceptRunsNothing(t *testing.T) {
	pool := migratedRunnerPool(t)
	r, _, convID := newParkIntegrationRunner(t, pool, nil)
	card := approvaltext.Presentation{Key: approvaltext.GatewayKey, Params: map[string]string{
		"tool": "skill_manage", "risk": "destructive", "args": "action: delete\nname: obsolete-skill",
	}}
	forged, err := approvaltext.ToolApprovalContext("skill_manage", card)
	if err != nil {
		t.Fatal(err)
	}
	if forged, err = ResumeContextWithDecisionPolicy(forged, allResumeDecisions()); err != nil {
		t.Fatal(err)
	}
	token := newConvID(t)
	if err := r.pause.Insert(ownerCtx(), askuser.InsertParams{
		Token: token, ConversationID: convID, Kind: "approval", Question: "Approve skill_manage?",
		ToolCallID: "F", ResumeContext: forged,
		Options: json.RawMessage(`[{"label":"Approve once","value":"gateway_scope:once:skill_manage"}]`),
	}); err != nil {
		t.Fatalf("insert forged pause: %v", err)
	}

	for _, resp := range []ResponseInput{{Action: askuser.ActionAccept, Content: "gateway_scope:once:skill_manage"}, {Action: askuser.ActionDecline}} {
		if _, err := r.SubmitAnswer(ownerCtx(), token, resp); !errors.Is(err, ErrResumeDecisionNotAllowed) {
			t.Fatalf("SubmitAnswer(%s) = %v, want ErrResumeDecisionNotAllowed", resp.Action, err)
		}
		if _, err := r.SubmitAnswers(ownerCtx(), map[string]ResponseInput{token: resp}); !errors.Is(err, ErrResumeDecisionNotAllowed) {
			t.Fatalf("SubmitAnswers(%s) = %v, want ErrResumeDecisionNotAllowed", resp.Action, err)
		}
	}
	if expired, err := r.ExpirePendingApprovals(ownerCtx(), time.Now().Add(time.Minute), 100); err != nil || expired != 0 {
		t.Fatalf("ExpirePendingApprovals = %d, %v; want the forged pause skipped", expired, err)
	}
	if resumedAt(t, pool, token) != nil || countPersistedToolTurns(t, pool, convID) != 0 {
		t.Fatal("a forged tool_approval context was resolved or answered")
	}
}

// Review Focus 2: an accepted card and a cancelled one of the same parked turn both end
// cancelled, and each call reads exactly one tool result.
func TestAcceptACancelBSettlesBoth(t *testing.T) {
	pool := migratedRunnerPool(t)
	r, convID, tokens := parkedForResolve(t, pool,
		agenttest.MakeToolCall("A", "skill_manage", gatedDeleteArgs),
		agenttest.MakeToolCall("B", "skill_manage", `{"action":"delete","name":"other-skill"}`),
	)
	if _, err := r.SubmitAnswer(ownerCtx(), tokens["A"], ResponseInput{Action: askuser.ActionAccept, Content: optionValue(t, r.pause, tokens["A"], gateway.ScopeOnce)}); err != nil {
		t.Fatalf("accept A: %v", err)
	}
	directive, err := r.SubmitAnswer(ownerCtx(), tokens["B"], ResponseInput{Action: askuser.ActionCancel})
	if err != nil || directive.Outcome != OutcomeTerminated {
		t.Fatalf("cancel B = %+v, %v; want the turn terminated", directive, err)
	}
	for call, name := range map[string]string{"A": "obsolete-skill", "B": "other-skill"} {
		if got := readRecord(t, pool, tokens[call]); got.status != "cancelled" {
			t.Fatalf("record %s = %+v, want cancelled", call, got)
		}
		cancelled := "The request was cancelled before skill_manage (args: action: delete; name: " + name + ") ran; it was not run."
		if answers := toolAnswers(t, pool, convID, call); len(answers) != 1 || answers[0] != cancelled {
			t.Fatalf("tool turns for %s = %q, want exactly the cancelled text", call, answers)
		}
	}
	if n := countRows(t, pool, `SELECT count(*) FROM aura.paused_states WHERE conversation_id=$1 AND resumed_at IS NULL`, convID); n != 0 {
		t.Fatalf("unresolved pauses = %d, want none", n)
	}
}

// D13: the session grant is recorded in the resolve, so the call it covers no longer needs the
// operator by the time the continuation runs it.
func TestSessionScopeRecordsAGrantBeforeExecution(t *testing.T) {
	pool := migratedRunnerPool(t)
	r, convID, tokens := parkedForResolve(t, pool, agenttest.MakeToolCall("G", "skill_manage", gatedDeleteArgs))
	review := func() gateway.Review {
		t.Helper()
		got, err := r.gateway.Review(gateway.WithResponder(ownerCtx()), parkFixtureSpec("skill_manage", true),
			json.RawMessage(gatedDeleteArgs), gateway.ReservationKey{ConversationID: convID, ToolCallID: "G-next"}, nil)
		if err != nil {
			t.Fatalf("review: %v", err)
		}
		return got
	}
	if !review().Needed {
		t.Fatal("the gated call needed nobody before the accept: the test proves nothing")
	}
	if _, err := r.SubmitAnswer(ownerCtx(), tokens["G"], ResponseInput{Action: askuser.ActionAccept, Content: optionValue(t, r.pause, tokens["G"], gateway.ScopeSession)}); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if got := readRecord(t, pool, tokens["G"]); got.status != "accepted" || got.scope != "session" {
		t.Fatalf("record = %+v, want accepted for the session", got)
	}
	if review().Needed {
		t.Fatal("after a session accept the same subject still needs the operator")
	}
}

// A committer without the record store refuses an expiry's claim, so the sweep fails instead of
// answering a parked call; and the D1 trigger refuses a resume that skips the record.
func TestExpirySweepWithoutTheStoreFailsLoudly(t *testing.T) {
	pool := migratedRunnerPool(t)
	r, convStore, convID := newParkIntegrationRunner(t, pool, nil, agenttest.MakeToolCall("G", "skill_manage", gatedDeleteArgs))
	if _, err := drain(r.Turn(ownerCtx(), convID, new("tidy up"))); err != nil {
		t.Fatalf("turn: %v", err)
	}
	pauseStore := askuser.New(pool)
	r.resumeCommitter = NewPoolResumeCommitter(pool, convStore, pauseStore)
	var token string
	asOwner(t, pool, localIdentityID, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT pause_token::text FROM aura.tool_approvals WHERE conversation_id=$1`, convID).Scan(&token)
	})

	if _, err := r.ExpirePendingApprovals(ownerCtx(), time.Now().Add(time.Minute), 100); !errors.Is(err, errToolApprovalsNotWired) {
		t.Fatalf("ExpirePendingApprovals = %v, want errToolApprovalsNotWired", err)
	}
	err := pauseStore.MarkResumed(ownerCtx(), token, askuser.ResumeAnswer{Action: askuser.ActionExpired, Content: "expired"})
	if err == nil || !strings.Contains(err.Error(), "still has a pending record") {
		t.Fatalf("hand-made MarkResumed = %v, want the trigger's refusal", err)
	}
	if resumedAt(t, pool, token) != nil || readRecord(t, pool, token).status != "pending" || countPersistedToolTurns(t, pool, convID) != 0 {
		t.Fatal("the parked call was resolved or answered without its record")
	}
}

// P11: a delete closes the parked turn before its bulk resolve, which the D1 trigger would
// otherwise refuse, leaving a warning behind.
func TestConversationDeleteWithAParkedCallLeavesNoWarning(t *testing.T) {
	pool := migratedRunnerPool(t)
	r, convID, _ := parkedForResolve(t, pool, agenttest.MakeToolCall("G", "skill_manage", gatedDeleteArgs))
	logs := captureLogs(t)
	affected, err := r.DeleteConversationLifecycle(ownerCtx(), localIdentityID, convID)
	if err != nil || affected != 1 {
		t.Fatalf("DeleteConversationLifecycle = %d, %v; want 1, nil", affected, err)
	}
	if strings.Contains(logs.String(), "delete lifecycle") {
		t.Fatalf("the delete logged a warning:\n%s", logs.String())
	}
}

// A decline and an expiry each decide the record and answer the original call in the resume
// transaction: the decline names its operator and keeps the visible-reply suffix, the expiry
// names nobody and carries none.
func TestDeclineAndExpiryAnswerTheParkedCallOnTheRealStores(t *testing.T) {
	pool := migratedRunnerPool(t)
	const what = "skill_manage " + gatedBrief
	r, convID, tokens := parkedForResolve(t, pool,
		agenttest.MakeToolCall("D", "skill_manage", gatedDeleteArgs),
		agenttest.MakeToolCall("E", "skill_manage", `{"action":"delete","name":"other-skill"}`),
	)
	if _, err := r.SubmitAnswer(ownerCtx(), tokens["D"], ResponseInput{Action: askuser.ActionDecline, Content: "wait"}); err != nil {
		t.Fatalf("decline D: %v", err)
	}
	if expired, err := r.ExpirePendingApprovals(ownerCtx(), time.Now().Add(time.Minute), 100); err != nil || expired != 1 {
		t.Fatalf("ExpirePendingApprovals = %d, %v; want E expired", expired, err)
	}

	if got := readRecord(t, pool, tokens["D"]); got.status != "declined" || got.operator != localIdentityID || got.scope != "" {
		t.Fatalf("record D = %+v, want declined by %s with no scope", got, localIdentityID)
	}
	declined := "The operator declined " + what + ". Do not retry this call unless the operator asks again.\nThe operator said: wait"
	if answers := toolAnswers(t, pool, convID, "D"); len(answers) != 1 || !strings.HasPrefix(answers[0], declined+"\n\nAlways respond") {
		t.Fatalf("tool turns for D = %q, want the decline text and the suffix", answers)
	}
	if got := readRecord(t, pool, tokens["E"]); got.status != "expired" || got.operator != "" {
		t.Fatalf("record E = %+v, want expired by nobody", got)
	}
	expiredText := "The approval for skill_manage (args: action: delete; name: other-skill) expired before the operator decided; it was not run. Do not retry it unless the operator asks."
	if answers := toolAnswers(t, pool, convID, "E"); len(answers) != 1 || answers[0] != expiredText {
		t.Fatalf("tool turns for E = %q, want exactly the expired text", answers)
	}
}

// M7: a retried resolve of an answered card, through the real committer. Its record is no longer
// pending, so DecideTx answers ErrUnavailable and the claim that follows reports the pause
// already resolved, not a decision refused.
func TestARetriedResolveOfAnAnsweredCardIsNotFound(t *testing.T) {
	pool := migratedRunnerPool(t)
	r, convID, tokens := parkedForResolve(t, pool, agenttest.MakeToolCall("G", "skill_manage", gatedDeleteArgs))
	pending, err := r.pause.GetByToken(ownerCtx(), tokens["G"])
	if err != nil {
		t.Fatal(err)
	}
	claim, err := r.operatorResumeClaim(ownerCtx(), tokens["G"], pending, ResponseInput{Action: askuser.ActionDecline})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.resumeCommitter.CommitResume(ownerCtx(), claim); err != nil {
		t.Fatalf("first resolve: %v", err)
	}
	err = r.resumeCommitter.CommitResume(ownerCtx(), claim)
	if !errors.Is(err, askuser.ErrPauseNotFound) || errors.Is(err, ErrResumeDecisionNotAllowed) {
		t.Fatalf("second resolve = %v, want ErrPauseNotFound", err)
	}
	if answers := toolAnswers(t, pool, convID, "G"); len(answers) != 1 {
		t.Fatalf("tool turns for G = %q, want the first resolve's answer only", answers)
	}
}

// parkingOpen is the runner's record store with a park round landing right after its first
// Open: a cancel then reads the records before a record that its bulk resolve meets exists.
type parkingOpen struct {
	ToolApprovalStore
	park func()
}

func (s *parkingOpen) Open(ctx context.Context, ownerID, conversationID string) ([]toolapprovals.Record, error) {
	records, err := s.ToolApprovalStore.Open(ctx, ownerID, conversationID)
	if park := s.park; park != nil {
		s.park = nil
		park()
	}
	return records, err
}

// I2: a park round commits G's pause and record between the cancel's close and its bulk resolve.
// The trigger refuses the resolve, so the cancel appends nothing and fails; retried, it closes G
// with exactly one answer.
func TestCancelRacingAParkRoundAnswersTheParkedCallOnce(t *testing.T) {
	pool := migratedRunnerPool(t)
	r, _, convID := newParkIntegrationRunner(t, pool, nil)
	store := &parkingOpen{ToolApprovalStore: toolapprovals.NewStore(pool)}
	r.toolApprovals = store
	question := newConvID(t)
	if err := r.pause.Insert(ownerCtx(), askuser.InsertParams{
		Token: question, ConversationID: convID, Kind: "approval", Question: "Go ahead?", ToolCallID: "Q",
		ResumeContext: json.RawMessage(`{"allowed_decisions":["accept","decline","cancel"]}`),
	}); err != nil {
		t.Fatal(err)
	}
	store.park = func() {
		if err := r.persistEvent(ownerCtx(), &turnTracker{convID: convID}, parkedRoundEvent(tools.CallFingerprint(json.RawMessage(gatedDeleteArgs)))); err != nil {
			t.Errorf("park round: %v", err)
		}
	}

	if _, err := r.SubmitAnswer(ownerCtx(), question, ResponseInput{Action: askuser.ActionCancel}); err == nil {
		t.Fatal("the cancel's bulk resolve passed over a pending record")
	}
	if n := countPersistedToolTurns(t, pool, convID); n != 0 {
		t.Fatalf("tool turns after the refused cancel = %d, want none", n)
	}
	if _, err := r.SubmitAnswer(ownerCtx(), question, ResponseInput{Action: askuser.ActionCancel}); err != nil {
		t.Fatalf("retried cancel: %v", err)
	}
	if answers := toolAnswers(t, pool, convID, "G"); len(answers) != 1 || !strings.HasPrefix(answers[0], "The request was cancelled before skill_manage") {
		t.Fatalf("tool turns for G = %q, want exactly the cancelled text", answers)
	}
	if answers := toolAnswers(t, pool, convID, "Q"); len(answers) != 1 {
		t.Fatalf("tool turns for Q = %q, want one cancelled answer", answers)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM aura.tool_approvals WHERE conversation_id=$1 AND status='cancelled'`, convID); n != 1 {
		t.Fatalf("cancelled records = %d, want G's", n)
	}
}
