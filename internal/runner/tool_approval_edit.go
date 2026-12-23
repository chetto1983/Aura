package runner

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

var errEditStoredOtherwise = errors.New("the edited arguments do not read back as they were written")

// notEditable refuses edits whole, naming the first field.
func notEditable(edits map[string]string) error {
	return &toolapprovals.EditError{Field: slices.Min(slices.Collect(maps.Keys(edits))), Reason: toolapprovals.EditNotEditable}
}

// applyEditsTx makes the message just accepted the one its operator edited, in the transaction of
// the decision: the arguments that will run with their fingerprint, and the card, its question and
// its brief, which stay on record as what went out. Any error rolls the decision back, so an edit
// is applied whole or nothing is decided. Without a change the record is returned as it is.
func (p *PoolResumeCommitter) applyEditsTx(ctx context.Context, q *sqlc.Queries, rec toolapprovals.Record, d *toolApprovalDecision) (toolapprovals.Record, error) {
	if len(d.edits) == 0 {
		return rec, nil
	}
	args, changed, err := toolapprovals.ApplyEdits(rec, d.edits)
	if err != nil || len(changed) == 0 {
		return rec, err
	}
	was, err := rec.Texts()
	if err != nil {
		return rec, err
	}
	card, shown := approvaltext.FromContext(d.card)
	if shown {
		card, shown = approvaltext.WithGatewayArgs(card, was, changed)
	}
	if !shown {
		return rec, notEditable(changed)
	}
	edited, err := p.approvals.EditTx(ctx, q, rec.ID, toolapprovals.Edit{
		Args: args, Changed: changed, Fingerprint: tools.CallFingerprint(args), Brief: approvaltext.Brief(card),
	})
	if err != nil {
		return rec, err
	}
	// The dispatch checks the arguments it reads back against this fingerprint, after the decision.
	if tools.CallFingerprint(edited.ExecuteArgs) != edited.Fingerprint {
		return rec, errEditStoredOtherwise
	}
	return edited, p.pause.RewriteCardTx(ctx, q, rec.PauseToken, gateway.CardQuestion(card), card)
}
