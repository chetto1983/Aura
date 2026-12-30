package documents

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// ActivityJob is one worker of a background job, as the Activity panel reads it.
type ActivityJob struct {
	FanoutKey, Title, ConversationID, ChildID, Status string
	CreatedAt                                         time.Time
}

// ListActivityDelegationJobs returns the workers of identityID's jobs that began since or have
// not ended, oldest job first and each job's workers in goal order.
func (s *PostgresIngestionJobStore) ListActivityDelegationJobs(ctx context.Context, identityID string, since time.Time) ([]ActivityJob, error) {
	owner, err := db.ParseUUID("ingestion job identity id", identityID)
	if err != nil {
		return nil, err
	}
	var rows []sqlc.ListActivityDelegationJobsRow
	err = s.withIdentity(ctx, identityID, func(q *sqlc.Queries) error {
		var queryErr error
		rows, queryErr = q.ListActivityDelegationJobs(ctx, sqlc.ListActivityDelegationJobsParams{
			IdentityID: owner, Since: pgtype.Timestamptz{Time: since, Valid: true},
		})
		return queryErr
	})
	if err != nil {
		return nil, fmt.Errorf("list activity delegation jobs: %w", err)
	}
	jobs := make([]ActivityJob, len(rows))
	for i, row := range rows {
		jobs[i] = ActivityJob{
			FanoutKey: row.FanoutKey, Title: row.Title, ConversationID: row.ConversationID,
			ChildID: row.ChildID, Status: row.Status, CreatedAt: row.CreatedAt.Time,
		}
	}
	return jobs, nil
}
