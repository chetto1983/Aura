package documents

import (
	"context"
	"fmt"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// DelegationWorker is one worker of a background job of a chat, as stopping and correcting the job
// read it.
type DelegationWorker struct {
	JobID, FanoutKey, Title, ChildID, Status string
	CreatedAt                                time.Time
	// Reported is a worker whose report is stored: it has ended, whatever Status still says.
	Reported bool
	// Worked is a worker that did its part.
	Worked bool
}

// StoppedDelegation is a worker StopDelegationWorkersTx ended.
type StoppedDelegation struct {
	JobID string
	// Waited is a worker that was waiting for the person's answer.
	Waited  bool
	Payload map[string]any
}

// ChatDelegationWorkers are the workers of one background job of a chat of identityID's, or without a
// key those of every job of the chat that has not ended: the oldest job first, in goal order.
func (s *PostgresIngestionJobStore) ChatDelegationWorkers(ctx context.Context, identityID, conversationID, fanoutKey string) ([]DelegationWorker, error) {
	var workers []DelegationWorker
	err := s.withIdentity(ctx, identityID, func(q *sqlc.Queries) error {
		var err error
		workers, err = s.ChatDelegationWorkersTx(ctx, q, identityID, conversationID, fanoutKey)
		return err
	})
	return workers, err
}

// ChatDelegationWorkersTx is ChatDelegationWorkers in the caller's identity transaction.
func (s *PostgresIngestionJobStore) ChatDelegationWorkersTx(ctx context.Context, q *sqlc.Queries, identityID, conversationID, fanoutKey string) ([]DelegationWorker, error) {
	owner, err := db.ParseUUID("ingestion job identity id", identityID)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListChatDelegationWorkers(ctx, sqlc.ListChatDelegationWorkersParams{
		IdentityID: owner, ConversationID: conversationID, FanoutKey: db.OptionalText(fanoutKey),
	})
	if err != nil {
		return nil, fmt.Errorf("list a chat's delegation workers: %w", err)
	}
	workers := make([]DelegationWorker, len(rows))
	for i, row := range rows {
		workers[i] = DelegationWorker{
			JobID: row.ID.String(), FanoutKey: row.FanoutKey, Title: row.Title, ChildID: row.ChildID, Status: row.Status,
			CreatedAt: timeValue(row.CreatedAt), Reported: row.Reported, Worked: row.Worked,
		}
	}
	return workers, nil
}

// StopDelegationWorkersTx ends, in the caller's identity transaction, the workers of one background
// job of a chat that have not ended, or without a key those of every job of the chat.
func (s *PostgresIngestionJobStore) StopDelegationWorkersTx(ctx context.Context, q *sqlc.Queries, identityID, conversationID, fanoutKey string) ([]StoppedDelegation, error) {
	owner, err := db.ParseUUID("ingestion job identity id", identityID)
	if err != nil {
		return nil, err
	}
	rows, err := q.StopDelegationWorkers(ctx, sqlc.StopDelegationWorkersParams{
		IdentityID: owner, ConversationID: conversationID, FanoutKey: db.OptionalText(fanoutKey),
	})
	if err != nil {
		return nil, fmt.Errorf("stop delegation workers: %w", err)
	}
	stopped := make([]StoppedDelegation, len(rows))
	for i, row := range rows {
		payload, err := ingestionJobPayloadFromJSON(row.Payload)
		if err != nil {
			return nil, err
		}
		stopped[i] = StoppedDelegation{JobID: row.ID.String(), Waited: row.PriorStatus == "awaiting_input", Payload: payload}
	}
	return stopped, nil
}
