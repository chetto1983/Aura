package steer

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

// JobResult is one worker's report as it waits for the answer of its job. FanoutKey names the job,
// one swarm_spawn call, and DeliveryKey the report: pushed twice, it waits once.
type JobResult struct {
	IdentityID     string
	ConversationID string
	FanoutKey      string
	DeliveryKey    string
	Body           string
}

// EndedJob is a job whose workers are all done and whose answer is owed.
type EndedJob struct {
	ConversationID string
	FanoutKey      string
}

// PushJobResult queues a worker's report until its job's answer is stored. Unlike a steer it has no
// cap and no expiry: it is the only thing that brings the result to the person.
func (s *PostgresStore) PushJobResult(ctx context.Context, result JobResult) error {
	if s == nil || s.pool == nil {
		return errors.New("steer: push job result: store is not configured")
	}
	return db.WithIdentityTx(ctx, s.pool, result.IdentityID, func(q *sqlc.Queries) error {
		return PushJobResultTx(ctx, q, result)
	})
}

// PushJobResultTx is PushJobResult in the caller's transaction, for a job ended by what the same
// transaction writes.
func PushJobResultTx(ctx context.Context, q *sqlc.Queries, result JobResult) error {
	identity, err := db.ParseUUID("job result identity", result.IdentityID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(result.FanoutKey) == "" || strings.TrimSpace(result.DeliveryKey) == "" ||
		result.ConversationID == "" || strings.TrimSpace(result.Body) == "" {
		return errors.New("steer: a job result needs a conversation, a job key, a delivery key and a body")
	}
	if err := q.PushJobResult(ctx, sqlc.PushJobResultParams{
		IdentityID: identity, ConversationID: result.ConversationID, Source: SourceWorker,
		Body: result.Body, FanoutKey: result.FanoutKey, DeliveryKey: result.DeliveryKey,
	}); err != nil {
		return fmt.Errorf("steer: push job result: %w", err)
	}
	return nil
}

// EndedJobs are the person's jobs whose answer is owed, the oldest first.
func (s *PostgresStore) EndedJobs(ctx context.Context, identityID string, limit int) ([]EndedJob, error) {
	if s == nil || s.pool == nil {
		return nil, errors.New("steer: ended jobs: store is not configured")
	}
	identity, err := db.ParseUUID("ended jobs identity", identityID)
	if err != nil {
		return nil, err
	}
	var rows []sqlc.ListEndedJobsRow
	if err := db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		var err error
		rows, err = q.ListEndedJobs(ctx, sqlc.ListEndedJobsParams{
			IdentityID: identity, RowLimit: int32(limit), //nolint:gosec // bounded sweep batch.
		})
		return err
	}); err != nil {
		return nil, fmt.Errorf("steer: ended jobs: %w", err)
	}
	jobs := make([]EndedJob, 0, len(rows))
	for _, row := range rows {
		jobs = append(jobs, EndedJob{ConversationID: row.ConversationID, FanoutKey: row.FanoutKey})
	}
	return jobs, nil
}

// JobResults are the reports of a job that still wait, the first pushed first. Reading them takes
// nothing: SettleJobTx does, once the answer is stored.
func (s *PostgresStore) JobResults(ctx context.Context, identityID, conversationID, fanoutKey string) ([]string, error) {
	if s == nil || s.pool == nil {
		return nil, errors.New("steer: job results: store is not configured")
	}
	identity, err := db.ParseUUID("job results identity", identityID)
	if err != nil {
		return nil, err
	}
	bodies, err := sqlc.New(s.pool).ListJobResults(ctx, sqlc.ListJobResultsParams{
		IdentityID: identity, ConversationID: conversationID, FanoutKey: fanoutKey,
	})
	if err != nil {
		return nil, fmt.Errorf("steer: job results: %w", err)
	}
	return bodies, nil
}

// SettleJobTx takes a job's reports off the queue, their answer being stored, and reports whether
// this call was the one that took them.
func SettleJobTx(ctx context.Context, q *sqlc.Queries, identity pgtype.UUID, conversationID, fanoutKey string) (bool, error) {
	taken, err := q.DrainJobResults(ctx, sqlc.DrainJobResultsParams{
		IdentityID: identity, ConversationID: conversationID, FanoutKey: fanoutKey,
	})
	if err != nil {
		return false, fmt.Errorf("steer: settle job: %w", err)
	}
	return taken > 0, nil
}
