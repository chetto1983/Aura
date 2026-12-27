package cron

// store_activity.go holds the identity-scoped reads behind the cockpit's Activity panel, the tasks an
// identity has coming up and the runs of its tasks in a time window, and the one run a notice on the
// phone is about.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// IdentityRun is a run with what the panel needs of its task, copied when the run opened so it
// outlives a deleted one-shot: the kind and payload name it, and the conversation it answers in
// opens from the row.
type IdentityRun struct {
	Run
	TaskKind             TaskKind
	TaskPayload          []byte
	OriginConversationID string
}

// ListUpcomingForIdentity returns up to limit of one identity's tasks that will still fire or
// await their approval, soonest first. The sweep of the followed mail and the proposals are left out:
// the person scheduled neither, and what they find is shown on its own.
func (s *Store) ListUpcomingForIdentity(ctx context.Context, identityID string, limit int) ([]Task, error) {
	rows, err := s.q.ListUpcomingForIdentity(ctx, sqlc.ListUpcomingForIdentityParams{
		IdentityID: identityID, Kinds: identityKindsWithout(KindMailFollow, KindProposals), RowLimit: int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list upcoming tasks of identity %q: %w", identityID, err)
	}
	out := make([]Task, 0, len(rows))
	for _, r := range rows {
		out = append(out, taskFromRow(r))
	}
	return out, nil
}

// ListRunsForIdentity returns the runs of one identity's tasks that started in [from, to),
// oldest first, those of a deleted one-shot included. The two mail sweeps are left out: a run of
// theirs fires every few minutes and says nothing; the alerts' own facts are the panel's rows. So are
// the proposals, whose place is the empty chat.
func (s *Store) ListRunsForIdentity(ctx context.Context, identityID string, from, to time.Time) ([]IdentityRun, error) {
	rows, err := s.q.ListRunsForIdentity(ctx, sqlc.ListRunsForIdentityParams{
		IdentityID: identityID,
		Kinds:      identityKindsWithout(KindMailAlert, KindMailFollow, KindProposals),
		FromTime:   pgtype.Timestamptz{Time: from, Valid: true},
		ToTime:     pgtype.Timestamptz{Time: to, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("list runs of identity %q: %w", identityID, err)
	}
	out := make([]IdentityRun, 0, len(rows))
	for _, r := range rows {
		out = append(out, identityRunFromRow(r))
	}
	return out, nil
}

// GetIdentityRun is one run of one identity's tasks. One that is gone, or another identity's, is
// ErrTaskNotFound.
func (s *Store) GetIdentityRun(ctx context.Context, identityID, runID string) (IdentityRun, error) {
	id, err := db.ParseUUID("uuid", runID)
	if err != nil {
		return IdentityRun{}, fmt.Errorf("get identity run: %w", err)
	}
	row, err := s.q.GetRun(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && row.IdentityID != identityID) {
		return IdentityRun{}, fmt.Errorf("get run %q of identity %q: %w", runID, identityID, ErrTaskNotFound)
	}
	if err != nil {
		return IdentityRun{}, fmt.Errorf("get run %q of identity %q: %w", runID, identityID, err)
	}
	return identityRunFromRow(row), nil
}

func identityRunFromRow(r sqlc.AuraAgentJobRuns) IdentityRun {
	return IdentityRun{
		Run: runFromRow(r), TaskKind: TaskKind(r.TaskKind), TaskPayload: r.TaskPayload,
		OriginConversationID: r.OriginConversationID.String(),
	}
}
