package documents

import (
	"context"
	"fmt"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// StageDelegationDeliveryRequest stores a claimed worker's report beside its brief, for
// delivery-only retries.
type StageDelegationDeliveryRequest struct {
	IdentityID      string
	JobID           string
	WorkerID        string
	LeaseGeneration int64
	Payload         map[string]any
}

// StageDelegationDelivery persists terminal work under the active lease fence.
func (s *PostgresIngestionJobStore) StageDelegationDelivery(ctx context.Context, req StageDelegationDeliveryRequest) (IngestionJob, error) {
	identityID, jobID, err := ingestionJobFence(req.IdentityID, req.JobID)
	if err != nil {
		return IngestionJob{}, err
	}
	payload, err := ingestionJobPayloadJSON(req.Payload)
	if err != nil {
		return IngestionJob{}, fmt.Errorf("stage delegation delivery payload: %w", err)
	}
	var row sqlc.AuraIngestionJobs
	err = s.withIdentity(ctx, req.IdentityID, func(q *sqlc.Queries) error {
		var queryErr error
		row, queryErr = q.StageDelegationDelivery(ctx, sqlc.StageDelegationDeliveryParams{
			ID:              jobID,
			IdentityID:      identityID,
			LockedBy:        db.OptionalText(req.WorkerID),
			LeaseGeneration: req.LeaseGeneration,
			Payload:         payload,
		})
		return queryErr
	})
	if err != nil {
		return IngestionJob{}, fencedIngestionJobError("stage delegation delivery", err)
	}
	return ingestionJobFromSQL(row)
}
