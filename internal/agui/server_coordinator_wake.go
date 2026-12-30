package agui

import (
	"context"
	"fmt"
	"iter"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/google/uuid"
)

type pendingSteerRunner interface {
	PreparePendingSteer(ctx context.Context, convID, fanoutKey string) (iter.Seq2[*agent.Event, error], bool, error)
}

// ResumePendingSteer runs the answer to an ended background job in its conversation, as a detached
// run an open cockpit discovers and attaches to. False means that the conversation is busy, waits
// for the person, or owes the job nothing. The run is registered only when there is an answer to
// give: a card open for days would otherwise show the page a run every few seconds.
func (s *Server) ResumePendingSteer(ctx context.Context, owner, conv, fanoutKey string) (bool, error) {
	if s.runs == nil {
		return false, nil
	}
	ctx, err := s.wakeRoute(ctx, owner, conv)
	if err != nil {
		return false, err
	}
	ctx, err = idempotency.WithWake(ctx, owner, conv, steer.SourceWorker, "")
	if err != nil {
		return false, fmt.Errorf("coordinator wake: %w", err)
	}
	prepared, ok := s.run.(pendingSteerRunner)
	if !ok {
		return false, fmt.Errorf("coordinator wake: runner cannot answer an ended job")
	}
	unlock, locked := s.run.TryLockThread(ctx, conv)
	if !locked {
		return false, nil
	}
	dctx, cancel := context.WithTimeout(runner.WithThreadLockHeld(ctx), s.runs.cfg.maxWallclock)
	turn, ready, err := prepared.PreparePendingSteer(dctx, conv, fanoutKey)
	if err != nil || !ready {
		cancel()
		unlock()
		return false, err
	}
	sess, err := s.runs.Start(runParams{
		runID: "run-" + uuid.NewString(), threadID: conv, identityID: owner,
		cancel: cancel, unlock: unlock,
	})
	if err != nil {
		cancel()
		unlock()
		return false, err
	}
	go s.runProducer(dctx, cancel, sess, Translate(conv, sess.RunID, s.idgen, turn, true))
	return true, nil
}
