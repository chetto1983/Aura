//go:build db_integration

package runner

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm/openai_compat"
)

// Every reason the runner can write passes the real column CHECK (migration 0164). A code the Go
// side names and the migration does not would fail the append, and the round would lose the one
// turn that records why it failed; the unit tests write to a fake store and cannot see that.
func TestEveryInterruptedReasonPassesTheColumnCheck(t *testing.T) {
	pool := migratedRunnerPool(t)
	r, convStore, _ := newIntegrationRunner(t, pool, agenttest.NewFakeClient())
	causes := map[conversations.InterruptedReason]error{
		conversations.InterruptedStopped:     context.Canceled,
		conversations.InterruptedTimeout:     context.DeadlineExceeded,
		conversations.InterruptedUnavailable: errors.New(`{"type":"service_unavailable_error","message":"Our servers are currently overloaded."}`),
		conversations.InterruptedPermission:  errors.New("401 unauthorized"),
		conversations.InterruptedCredit:      &openai_compat.HTTPError{StatusCode: 402, Body: `{"error":{"message":"Insufficient credits"}}`},
		conversations.InterruptedInvalid:     errors.New("invalid request body"),
		conversations.InterruptedInternal:    errors.New("boom"),
	}
	for reason := range interruptionPhrases {
		t.Run(string(reason), func(t *testing.T) {
			cause, ok := causes[reason]
			if !ok {
				t.Fatalf("no cause in this test drives %q: add one, so the code reaches the CHECK", reason)
			}
			convID := newIntegrationConversation(t, pool, convStore)
			if err := r.recordInterruptedRound(ownerCtx(), &turnTracker{convID: convID}, cause); err != nil {
				t.Fatalf("recordInterruptedRound: %v", err)
			}
			got, err := convStore.ListInterruptedTurns(ownerCtx(), convID, conversations.SeqSpan{})
			if err != nil {
				t.Fatalf("ListInterruptedTurns: %v", err)
			}
			if want := []conversations.InterruptedTurn{{Seq: 1, Reason: reason}}; !reflect.DeepEqual(got, want) {
				t.Fatalf("interrupted turns = %+v, want %+v", got, want)
			}
		})
	}
}
