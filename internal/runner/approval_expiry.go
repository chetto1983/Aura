package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/chetto1983/aura/internal/askuser"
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
	expired, err := r.closeStaleAccepted(ctx, time.Now())
	if err != nil {
		return expired, fmt.Errorf("expire pending approvals: %w", err)
	}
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
		if err := r.releaseAfterClaims(ctx, pending.ConversationID, claim); err != nil {
			return expired, fmt.Errorf("expire pending approval %s: %w", pending.Token, err)
		}
		if err := r.applyResumeHook(ctx, pending, resp); err != nil {
			return expired, fmt.Errorf("expire pending approval %s hook: %w", pending.Token, err)
		}
	}
	return expired, nil
}
