package runner

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

type scriptedApprovalExpiryStore struct {
	due []askuser.Pending
	err error
}

func (s *scriptedApprovalExpiryStore) ListExpiredPendingApprovals(context.Context, time.Time, int) ([]askuser.Pending, error) {
	return s.due, s.err
}

type scriptedExpiryCommitter struct {
	errs   map[string]error
	claims []ResumeClaim
}

func (s *scriptedExpiryCommitter) CommitResume(_ context.Context, claim ResumeClaim) error {
	s.claims = append(s.claims, claim)
	return s.errs[claim.Token]
}

func (*scriptedExpiryCommitter) CommitResumeBatch(context.Context, []ResumeClaim) error {
	return nil
}

func (*scriptedExpiryCommitter) CommitPause(context.Context, conversations.AppendTurnParams, []askuser.InsertParams, []toolapprovals.Input) error {
	return nil
}

func (*scriptedExpiryCommitter) CommitParkedOutcome(context.Context, string, toolapprovals.Status, toolapprovals.Status, toolapprovals.CallResult, conversations.AppendTurnParams) error {
	return nil
}

func (*scriptedExpiryCommitter) HasToolApprovals() bool { return false }

func TestExpirePendingApprovalsPersistsDistinctRefusalAndToolAnswer(t *testing.T) {
	r, conv, pause := newTestRunner(t, agenttest.NewFakeClient())
	convID := newConvID(t)
	ctx := context.Background()
	mustCreate(t, r, convID)

	token := newConvID(t)
	if err := pause.Insert(ctx, askuser.InsertParams{
		Token: token, ConversationID: convID, Kind: "approval", Question: "approve?", ToolCallID: "call-expiry",
	}); err != nil {
		t.Fatalf("insert pause: %v", err)
	}

	expired, err := r.ExpirePendingApprovals(ctx, time.Now(), 10)
	if err != nil {
		t.Fatalf("ExpirePendingApprovals: %v", err)
	}
	if expired != 1 {
		t.Fatalf("expired = %d, want 1", expired)
	}
	answer := pause.answers[token]
	if answer.Action != askuser.ActionExpired || answer.Content != expiredApprovalContent {
		t.Fatalf("answer = %#v, want distinct expired refusal", answer)
	}
	turns := conv.turns[convID]
	if len(turns) == 0 {
		t.Fatal("expiry appended no RoleTool answer")
	}
	last := turns[len(turns)-1]
	if last.Role != llm.RoleTool || last.ToolCallID != "call-expiry" || last.Content != expiredApprovalContent {
		t.Fatalf("expiry turn = %#v, want matching RoleTool refusal", last)
	}
}

func TestExpirePendingApprovalsErrorAndConflictPaths(t *testing.T) {
	testErr := errors.New("expiry test error")
	first := askuser.Pending{Token: "first", ConversationID: "conv", ToolCallID: "call-first"}
	second := askuser.Pending{Token: "second", ConversationID: "conv", ToolCallID: "call-second"}

	t.Run("unconfigured store", func(t *testing.T) {
		expired, err := (&Runner{}).ExpirePendingApprovals(context.Background(), time.Now(), 10)
		if expired != 0 || err == nil {
			t.Fatalf("ExpirePendingApprovals = %d, %v; want 0 and error", expired, err)
		}
	})

	t.Run("list error", func(t *testing.T) {
		r := &Runner{
			approvalExpiry:  &scriptedApprovalExpiryStore{err: testErr},
			resumeCommitter: &scriptedExpiryCommitter{},
		}
		expired, err := r.ExpirePendingApprovals(context.Background(), time.Now(), 10)
		if expired != 0 || !errors.Is(err, testErr) {
			t.Fatalf("ExpirePendingApprovals = %d, %v; want 0 and wrapped list error", expired, err)
		}
	})

	t.Run("lost claim continues to next candidate", func(t *testing.T) {
		committer := &scriptedExpiryCommitter{errs: map[string]error{"first": askuser.ErrPauseNotFound}}
		r := &Runner{
			approvalExpiry:  &scriptedApprovalExpiryStore{due: []askuser.Pending{first, second}},
			resumeCommitter: committer,
		}
		expired, err := r.ExpirePendingApprovals(context.Background(), time.Now(), 10)
		if err != nil || expired != 1 {
			t.Fatalf("ExpirePendingApprovals = %d, %v; want 1, nil", expired, err)
		}
		if len(committer.claims) != 2 || committer.claims[1].Token != second.Token {
			t.Fatalf("commit claims = %#v; want both candidates in order", committer.claims)
		}
	})

	t.Run("commit error returns completed count", func(t *testing.T) {
		committer := &scriptedExpiryCommitter{errs: map[string]error{"second": testErr}}
		r := &Runner{
			approvalExpiry:  &scriptedApprovalExpiryStore{due: []askuser.Pending{first, second}},
			resumeCommitter: committer,
		}
		expired, err := r.ExpirePendingApprovals(context.Background(), time.Now(), 10)
		if expired != 1 || !errors.Is(err, testErr) {
			t.Fatalf("ExpirePendingApprovals = %d, %v; want 1 and wrapped commit error", expired, err)
		}
	})
}

// failingRelease holds the steers and never gives them back.
type failingRelease struct{}

func (failingRelease) Hold(context.Context, string) error { return nil }

func (failingRelease) Release(context.Context, string) error {
	return errors.New("the steer queue is unreachable")
}

// I3: the steer release after a committed resolve is log-only. A failure leaves the steers held,
// and the sweep still expires the rest of its candidates.
func TestAFailedReleaseAfterTheCommitStillExpiresTheRest(t *testing.T) {
	parked := askuser.Pending{Token: "parked", ConversationID: "conv", ToolCallID: "call-parked",
		ResumeContext: []byte(`{"type":"` + approvaltext.ToolApprovalType + `"}`)}
	other := askuser.Pending{Token: "other", ConversationID: "other", ToolCallID: "call-other", ResumeContext: []byte(`{}`)}
	committer := &scriptedExpiryCommitter{}
	r := &Runner{
		approvalExpiry:  &scriptedApprovalExpiryStore{due: []askuser.Pending{parked, other}},
		resumeCommitter: committer,
		steerHold:       failingRelease{},
	}
	expired, err := r.ExpirePendingApprovals(context.Background(), time.Now(), 10)
	var tokens []string
	for _, claim := range committer.claims {
		tokens = append(tokens, claim.Token)
	}
	if err != nil || expired != 2 || !slices.Equal(tokens, []string{"parked", "other"}) {
		t.Fatalf("ExpirePendingApprovals = %d, %v, committed %v; want both expired", expired, err, tokens)
	}
}

// The sweep reports the pauses it expired. The stale accepted records it settles on the way are
// logged on their own line, never added to that count: "expired unanswered approvals" would
// otherwise count a call the operator accepted.
func TestTheExpiryCountsOnlyThePausesItExpired(t *testing.T) {
	h := newOpenHarness(t)
	h.record("lapsed", "G", toolapprovals.StatusAccepted, time.Now().Add(-time.Hour))
	h.r.approvalExpiry = &scriptedApprovalExpiryStore{}
	expired, err := h.r.ExpirePendingApprovals(ownedCtx(), time.Now(), 10)
	if err != nil || expired != 0 {
		t.Fatalf("ExpirePendingApprovals = %d, %v; want 0 and no error", expired, err)
	}
	if got := h.records.status("lapsed"); got != toolapprovals.StatusNotRun {
		t.Fatalf("lapsed record = %s, want the sweep to have settled it not_run", got)
	}
}
