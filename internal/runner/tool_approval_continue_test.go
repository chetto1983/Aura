package runner

import (
	"errors"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// What an answered pause leaves for the host to continue, and what is no longer its to continue.
func TestContinuationDueOnlyWhileTheAnswerWaits(t *testing.T) {
	declined := conversations.AppendTurnParams{Role: llm.RoleTool, ToolCallID: "G", Content: "declined"}
	reply := conversations.AppendTurnParams{Role: llm.RoleAssistant, Content: "Done."}
	message := conversations.AppendTurnParams{Role: llm.RoleUser, Content: "never mind"}
	cases := map[string]struct {
		status  toolapprovals.Status
		ago     time.Duration
		after   []conversations.AppendTurnParams
		pending *askuser.InsertParams
		want    bool
	}{
		"an accepted call":                {status: toolapprovals.StatusAccepted, want: true},
		"an accepted call, a record":      {status: toolapprovals.StatusAccepted, after: []conversations.AppendTurnParams{reply}, want: true},
		"a card still to decide":          {status: toolapprovals.StatusPending},
		"an accepted call already ran":    {status: toolapprovals.StatusDone, after: []conversations.AppendTurnParams{declined, reply}},
		"only declines":                   {status: toolapprovals.StatusDeclined, after: []conversations.AppendTurnParams{declined}, want: true},
		"only declines, answered":         {status: toolapprovals.StatusDeclined, after: []conversations.AppendTurnParams{declined, reply}},
		"only declines, a message":        {status: toolapprovals.StatusDeclined, after: []conversations.AppendTurnParams{declined, message}},
		"only declines, a question open":  {status: toolapprovals.StatusDeclined, after: []conversations.AppendTurnParams{declined}, pending: &askuser.InsertParams{Token: "q", ToolCallID: "Q"}},
		"a message closed the accept":     {status: toolapprovals.StatusNotRun, after: []conversations.AppendTurnParams{declined, message, reply}},
		"a message moved past the accept": {status: toolapprovals.StatusAccepted, after: []conversations.AppendTurnParams{message}},
		// It closes as not run, and the model has that to say.
		"an accept past its window": {status: toolapprovals.StatusAccepted, ago: time.Hour, want: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h, _ := newClosingHarness(t)
			h.record("rec-1", "G", tc.status, time.Now().Add(-tc.ago))
			for _, turn := range tc.after {
				h.appendTurn(t, turn)
			}
			if tc.pending != nil {
				tc.pending.ConversationID = h.convID
				if err := h.pause.Insert(ownedCtx(), *tc.pending); err != nil {
					t.Fatal(err)
				}
			}
			due, err := h.r.ContinuationDue(WithThreadLockHeld(ownedCtx()), h.convID)
			if err != nil || due != tc.want {
				t.Fatalf("due = %v, %v; want %v", due, err, tc.want)
			}
			if got := len(h.client.RecordedRequests()); got != 0 {
				t.Fatalf("the check called the model %d times", got)
			}
		})
	}
}

func TestContinuationDueRefusesToGuess(t *testing.T) {
	h, _ := newClosingHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	if due, err := h.r.ContinuationDue(ownedCtx(), h.convID); err == nil || due {
		t.Fatalf("without the lock: due = %v, %v; want a refusal", due, err)
	}
	locked := WithThreadLockHeld(ownedCtx())
	if due, err := h.r.ContinuationDue(locked, newConvID(t)); !errors.Is(err, conversations.ErrConversationNotFound) || due {
		t.Fatalf("a conversation that is gone: due = %v, %v", due, err)
	}
	h.r.paths = failingPaths{}
	if due, err := h.r.ContinuationDue(locked, h.convID); !errors.Is(err, errRead) || due {
		t.Fatalf("a failed read: due = %v, %v; want the read's error", due, err)
	}
}
