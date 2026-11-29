//go:build db_integration

// Integration test for the snapshot's read of the operator's rejections
// (Store.ListDeclinedToolApprovalCallsForIdentity, spec 2026-10-12, D20). Shares the
// migratedPool / newConversation helpers declared in store_test.go.
//
//	go test -tags db_integration -race ./internal/askuser -run TestDeclinedToolApprovalsAreListed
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

// Only a declined record of this conversation names a refused call, keyed by its turn's seq:
// the same call id parked in two turns is two calls. An accepted, expired, not-run or pending
// record, another conversation's decline and another identity read nothing. The read needs no
// pause row: a cleanup of the resumed pause leaves the refusal in place.
func TestDeclinedToolApprovalsAreListed(t *testing.T) {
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
	park(conv, "call-e", 6, toolapprovals.StatusExpired)
	park(conv, "call-n", 6, toolapprovals.StatusNotRun)
	park(conv, "call-p", 8, toolapprovals.StatusPending)
	park(other, "call-g", 4, toolapprovals.StatusDeclined)
	again := park(conv, "call-g", 9, toolapprovals.StatusDeclined)

	got, err := s.ListDeclinedToolApprovalCallsForIdentity(ctx, conv, localID)
	if err != nil {
		t.Fatalf("ListDeclinedToolApprovalCallsForIdentity: %v", err)
	}
	want := []DeclinedCall{
		{PauseToken: first, ToolCallID: "call-g", AssistantSeq: 4},
		{PauseToken: again, ToolCallID: "call-g", AssistantSeq: 9},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("declined calls = %+v, want %+v", got, want)
	}
	foreign, err := s.ListDeclinedToolApprovalCallsForIdentity(ctx, conv, uuid.Must(uuid.NewV7()).String())
	if err != nil || len(foreign) != 0 {
		t.Fatalf("another identity read %v (err %v), want nothing", foreign, err)
	}
}
