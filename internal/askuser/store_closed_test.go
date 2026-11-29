//go:build db_integration

// Integration test for the snapshot's read of the parked calls that never completed
// (Store.ListClosedToolApprovalCallsForIdentity, spec 2026-10-12, D20). Shares the
// migratedPool / newConversation helpers declared in store_test.go.
//
//	go test -tags db_integration -race ./internal/askuser -run TestClosedToolApprovalsAreListed
package askuser

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/google/uuid"
)

// Every record of this conversation that ended without completing is listed with its state, keyed
// by its turn's seq: the same call id parked in two turns is two calls. An accepted or pending
// record, another conversation's decline and another identity read nothing. The read needs no
// pause row: a cleanup of the resumed pause leaves the state in place.
func TestClosedToolApprovalsAreListed(t *testing.T) {
	pool := migratedPool(t)
	s := New(pool)
	records := toolapprovals.NewStore(pool)
	ctx := ownerCtx()
	conv := newConversation(t, pool)
	other := newConversation(t, pool)
	args := json.RawMessage(`{"action":"delete","name":"obsolete-skill"}`)
	index := 0
	park := func(convID, callID string, seq int, to toolapprovals.Status) string {
		t.Helper()
		token := uuid.Must(uuid.NewV7()).String()
		index++
		if err := db.WithIdentityTx(ctx, pool, localID, func(q *sqlc.Queries) error {
			if err := records.InsertTx(ctx, q, toolapprovals.Input{
				IdentityID: localID, ConversationID: convID, PauseToken: token, ToolCallID: callID,
				AssistantSeq: seq, CallIndex: index, ToolName: "skill_manage", Source: toolapprovals.SourceGateway,
				ExecuteArgs: args, Fingerprint: strings.Repeat("a", 64),
			}); err != nil {
				return err
			}
			if to == toolapprovals.StatusPending {
				return nil
			}
			_, err := records.DecideTx(ctx, q, toolapprovals.Decision{PauseToken: token, To: to})
			return err
		}); err != nil {
			t.Fatalf("park %s at seq %d as %s: %v", callID, seq, to, err)
		}
		return token
	}
	first := park(conv, "call-g", 4, toolapprovals.StatusDeclined)
	park(conv, "call-a", 4, toolapprovals.StatusAccepted)
	expired := park(conv, "call-e", 6, toolapprovals.StatusExpired)
	notRun := park(conv, "call-n", 6, toolapprovals.StatusNotRun)
	cancelled := park(conv, "call-c", 7, toolapprovals.StatusCancelled)
	unknown := park(conv, "call-u", 7, toolapprovals.StatusAccepted)
	for _, move := range [][2]toolapprovals.Status{{toolapprovals.StatusAccepted, toolapprovals.StatusRunning}, {toolapprovals.StatusRunning, toolapprovals.StatusUnknown}} {
		open, err := records.Open(ctx, localID, conv)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(open, func(r toolapprovals.Record) bool { return r.PauseToken == unknown })
		if err := records.Transition(ctx, localID, open[i].ID, move[0], move[1]); err != nil {
			t.Fatal(err)
		}
	}
	park(conv, "call-p", 8, toolapprovals.StatusPending)
	park(other, "call-g", 4, toolapprovals.StatusDeclined)
	again := park(conv, "call-g", 9, toolapprovals.StatusDeclined)

	got, err := s.ListClosedToolApprovalCallsForIdentity(ctx, conv, localID)
	if err != nil {
		t.Fatalf("ListClosedToolApprovalCallsForIdentity: %v", err)
	}
	want := []ClosedCall{
		{PauseToken: first, ToolCallID: "call-g", AssistantSeq: 4, Status: string(toolapprovals.StatusDeclined)},
		{PauseToken: expired, ToolCallID: "call-e", AssistantSeq: 6, Status: string(toolapprovals.StatusExpired)},
		{PauseToken: notRun, ToolCallID: "call-n", AssistantSeq: 6, Status: string(toolapprovals.StatusNotRun)},
		{PauseToken: cancelled, ToolCallID: "call-c", AssistantSeq: 7, Status: string(toolapprovals.StatusCancelled)},
		{PauseToken: unknown, ToolCallID: "call-u", AssistantSeq: 7, Status: string(toolapprovals.StatusUnknown)},
		{PauseToken: again, ToolCallID: "call-g", AssistantSeq: 9, Status: string(toolapprovals.StatusDeclined)},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("closed calls = %+v, want %+v", got, want)
	}
	foreign, err := s.ListClosedToolApprovalCallsForIdentity(ctx, conv, uuid.Must(uuid.NewV7()).String())
	if err != nil || len(foreign) != 0 {
		t.Fatalf("another identity read %v (err %v), want nothing", foreign, err)
	}
}
