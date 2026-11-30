package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/redact"
)

const expiredApprovalContent = "approval expired before a decision was made"

// ExpirePendingApprovals resolves due approval pauses without driving a model turn.
// Each candidate uses the same ResumeCommitter transaction as a human decision, so
// the conditional claim and its wire-valid RoleTool answer commit together.
func (r *Runner) ExpirePendingApprovals(ctx context.Context, cutoff time.Time, limit int) (int, error) {
	if r.approvalExpiry == nil {
		return 0, fmt.Errorf("expire pending approvals: expiry store is not configured")
	}
	due, err := r.approvalExpiry.ListExpiredPendingApprovals(ctx, cutoff, limit)
	if err != nil {
		return 0, fmt.Errorf("expire pending approvals: %w", err)
	}
	// A failure of the stale-record half is only logged: the pending expiry below has its own
	// candidates, and one unreadable record list must not hold every due pause past its TTL. Its
	// count is logged here, not returned: the caller reports expired pauses.
	settled, err := r.settleStaleRecords(ctx, time.Now())
	if err != nil {
		slog.Warn("expire pending approvals: stale tool approval records were left", "err", redact.Line(err.Error()))
	}
	if settled > 0 {
		slog.Info("expire pending approvals: settled stale tool approval records", "count", settled)
	}
	expired := 0
	for _, pending := range due {
		resp := ResponseInput{Action: askuser.ActionExpired, Content: expiredApprovalContent}
		claim := r.resumeClaim(pending.Token, pending, resp)
		if err := r.answerFromRecord(ctx, &claim, pending, resp); err != nil {
			return expired, fmt.Errorf("expire pending approval %s: %w", pending.Token, err)
		}
		if err := r.resumeCommitter.CommitResume(ctx, claim); err != nil {
			if errors.Is(err, askuser.ErrPauseNotFound) {
				continue
			}
			// A tool_approval pause no park wrote (D10) is refused on every sweep; stopping on it
			// would leave every due row behind it unexpired.
			if errors.Is(err, errNoOpenRecord) {
				slog.Warn("expire pending approvals: a tool approval pause has no open record; left pending", "token", pending.Token)
				continue
			}
			return expired, fmt.Errorf("expire pending approval %s: %w", pending.Token, err)
		}
		expired++
		r.releaseAfterClaims(ctx, pending.ConversationID, claim)
	}
	return expired, nil
}
