package swarm

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/steer"
)

// JobControls stops and corrects the background jobs of a chat for the person who sent them out. Every read and
// write is of that person's jobs in that chat alone.
type JobControls struct {
	Pool   *pgxpool.Pool
	Jobs   *documents.PostgresIngestionJobStore
	Pauses *askuser.Store
	// Steer says how long a correction may be.
	Steer *steer.PostgresStore
}

// ChatDelegationWorkers are the workers of one job of the chat, or without a key those of every job
// of it that has not ended.
func (c JobControls) ChatDelegationWorkers(ctx context.Context, identityID, conversationID, fanoutKey string) ([]documents.DelegationWorker, error) {
	return c.Jobs.ChatDelegationWorkers(ctx, identityID, conversationID, fanoutKey)
}

// StopJob ends, in one transaction, every worker of the job that has not ended, closes the questions
// they had asked, and queues what the job's answer is to say of them. It returns the job's workers as
// they are now and how many this call stopped. The caller interrupts the stopped ones that run: the
// stop does not depend on it, because the row they would write to is no longer theirs.
func (c JobControls) StopJob(ctx context.Context, identityID, conversationID, fanoutKey string) ([]documents.DelegationWorker, int, error) {
	if fanoutKey == "" {
		return nil, 0, errors.New("swarm: stop a job: which one is missing")
	}
	var workers []documents.DelegationWorker
	var count int
	err := db.WithIdentityTx(ctx, c.Pool, identityID, func(q *sqlc.Queries) error {
		stopped, err := c.stopTx(ctx, q, identityID, conversationID, fanoutKey)
		if err != nil {
			return err
		}
		for _, worker := range stopped {
			result, err := WorkerResult(identityID, terminalDeliveryKey(worker.jobID), worker.payload, ChildReport{
				ChildID: worker.payload.ChildID, Status: StatusCanceled, Files: worker.payload.deliveredBefore(),
			})
			if err != nil {
				return err
			}
			if err := steer.PushJobResultTx(ctx, q, result); err != nil {
				return err
			}
		}
		count = len(stopped)
		workers, err = c.Jobs.ChatDelegationWorkersTx(ctx, q, identityID, conversationID, fanoutKey)
		return err
	})
	if err != nil {
		return nil, 0, fmt.Errorf("stop a background job: %w", err)
	}
	return workers, count, nil
}

// CorrectJob keeps a change of the person's with every worker of the job that has not ended: each one
// begins with it, whenever it starts. It returns the job's workers as they are now, and the ones not
// ended have the change. The caller also sends it to those that run, for their next step.
func (c JobControls) CorrectJob(ctx context.Context, identityID, conversationID, fanoutKey, text string) ([]documents.DelegationWorker, error) {
	if fanoutKey == "" {
		return nil, errors.New("swarm: correct a job: which one is missing")
	}
	if err := c.Steer.CheckText(text); err != nil {
		return nil, err
	}
	id, err := steer.CorrectionID(ctx, identityID)
	if err != nil {
		return nil, err
	}
	var workers []documents.DelegationWorker
	err = db.WithIdentityTx(ctx, c.Pool, identityID, func(q *sqlc.Queries) error {
		kept, err := c.Jobs.CorrectDelegationWorkersTx(ctx, q, identityID, conversationID, fanoutKey, id, text)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(kept, func(n int32) bool { return n > steer.MaxCorrections }) {
			return steer.ErrTooManyCorrections
		}
		workers, err = c.Jobs.ChatDelegationWorkersTx(ctx, q, identityID, conversationID, fanoutKey)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("correct a background job: %w", err)
	}
	return workers, nil
}

// StopChat ends every job of a chat the person deleted. Nothing is left to tell, and what its
// workers had already brought is let go. It returns the workers it stopped, by their child id.
func (c JobControls) StopChat(ctx context.Context, identityID, conversationID string) ([]string, error) {
	identity, err := db.ParseUUID("stop a chat's jobs identity", identityID)
	if err != nil {
		return nil, err
	}
	var children []string
	err = db.WithIdentityTx(ctx, c.Pool, identityID, func(q *sqlc.Queries) error {
		stopped, err := c.stopTx(ctx, q, identityID, conversationID, "")
		if err != nil {
			return err
		}
		settled := map[string]bool{}
		for _, worker := range stopped {
			children = append(children, worker.payload.ChildID)
			job := worker.payload.FanoutKey
			if job == "" || settled[job] {
				continue
			}
			settled[job] = true
			if _, err := steer.SettleJobTx(ctx, q, identity, conversationID, job); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("stop a chat's background jobs: %w", err)
	}
	return children, nil
}

type stoppedWorker struct {
	jobID   string
	payload DelegationPayload
}

// stopTx ends the workers and closes the questions they had asked.
func (c JobControls) stopTx(ctx context.Context, q *sqlc.Queries, identityID, conversationID, fanoutKey string) ([]stoppedWorker, error) {
	rows, err := c.Jobs.StopDelegationWorkersTx(ctx, q, identityID, conversationID, fanoutKey)
	if err != nil {
		return nil, err
	}
	stopped := make([]stoppedWorker, len(rows))
	for i, row := range rows {
		payload, err := delegationPayloadFromMap(row.Payload)
		if err != nil {
			return nil, err
		}
		if payload.ChildID == "" {
			payload.ChildID = row.JobID
		}
		stopped[i] = stoppedWorker{jobID: row.JobID, payload: payload}
		if !row.Waited || payload.Resume == nil {
			continue
		}
		err = c.Pauses.MarkResumedFencedTx(ctx, q, payload.Resume.PauseToken,
			askuser.ResumeAnswer{Action: askuser.ActionCancel, Content: "<the background job was stopped>"}, payload.Resume.PendingActionID)
		// A question answered a moment ago has no card to close: its worker is stopped all the same.
		if err != nil && !errors.Is(err, askuser.ErrPauseNotFound) {
			return nil, err
		}
	}
	return stopped, nil
}
