package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// batchClosingCommitter is closingCommitter for a resolve of several cards: each claim commits as
// CommitResume does.
type batchClosingCommitter struct{ *closingCommitter }

func (c batchClosingCommitter) CommitResumeBatch(ctx context.Context, claims []ResumeClaim) error {
	for _, claim := range claims {
		if err := c.CommitResume(ctx, claim); err != nil {
			return err
		}
	}
	return nil
}

// ownerCommitter is openCommitter that commits only under the identity a row's RLS allows.
type ownerCommitter struct {
	*openCommitter
	owner string
}

func (c ownerCommitter) CommitParkedOutcome(ctx context.Context, id string, from, to toolapprovals.Status, result toolapprovals.CallResult, turn conversations.AppendTurnParams) error {
	if got := identityctx.IdentityID(ctx); got != c.owner {
		return fmt.Errorf("committed as %q, want the owner %q", got, c.owner)
	}
	return c.openCommitter.CommitParkedOutcome(ctx, id, from, to, result, turn)
}

// T5-M10: a delete names the conversation's owner, while its context may carry no identity. The
// parked turn is read and closed as that owner, so the close is not refused for the context's.
func TestADeleteClosesTheParkedTurnAsItsOwner(t *testing.T) {
	h := newOpenHarness(t)
	h.r.resumeCommitter = ownerCommitter{openCommitter: h.r.resumeCommitter.(*openCommitter), owner: parkOwner}
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	if err := h.r.cancelParkedTurn(context.Background(), parkOwner, h.convID); err != nil {
		t.Fatalf("close as the owner: %v", err)
	}
	if got := h.records.status("rec-1"); got != toolapprovals.StatusCancelled {
		t.Fatalf("record = %s, want cancelled", got)
	}
}

// T6-F1: once a resolve committed, giving the held steers back is log-only. A release that fails
// leaves them held, which the next run still drains, and neither resolve path reports the
// committed decline of a parked call as failed.
func TestAResolveWhoseReleaseFailsStillAnswers(t *testing.T) {
	for name, resolve := range map[string]func(h *openHarness) error{
		"SubmitAnswer": func(h *openHarness) error {
			_, err := h.r.SubmitAnswer(ownedCtx(), "rec-1", ResponseInput{Action: askuser.ActionDecline})
			return err
		},
		"SubmitAnswers": func(h *openHarness) error {
			_, err := h.r.SubmitAnswers(ownedCtx(), map[string]ResponseInput{"rec-1": {Action: askuser.ActionDecline}})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			logs := captureLogs(t)
			h, c := newClosingHarness(t)
			h.r.resumeCommitter = batchClosingCommitter{c}
			h.r.steerHold = failingRelease{}
			h.record("rec-1", "G", toolapprovals.StatusPending, time.Time{})
			if err := h.pause.Insert(ownedCtx(), askuser.InsertParams{
				Token: "rec-1", ConversationID: h.convID, Kind: "approval", ToolCallID: "G",
				ResumeContext: json.RawMessage(`{"type":"` + approvaltext.ToolApprovalType + `","allowed_decisions":["accept","decline","cancel"]}`),
			}); err != nil {
				t.Fatal(err)
			}
			if err := resolve(h); err != nil {
				t.Fatalf("a failed release failed the resolve: %v", err)
			}
			if got := h.records.status("rec-1"); got != toolapprovals.StatusDeclined {
				t.Fatalf("record = %s, want the decline committed", got)
			}
			if out := logs.String(); !strings.Contains(out, "the steers behind a closed parked turn stay held") {
				t.Fatalf("log = %q, want the failed release named", out)
			}
		})
	}
}
