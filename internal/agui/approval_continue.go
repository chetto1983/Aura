package agui

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/chetto1983/aura/internal/runner"
)

// approval_continue.go makes a conversation go on after its last card was answered from a page that
// does not have it open (spec 2026-12-22, "Decide from the panel"). The open thread does it by
// itself, with a POST /agent/run.

// outcomeContinued is the resolve's outcome when the server has taken charge of the conversation's
// run, so that no page starts another.
const outcomeContinued = "continued"

// continueRetryPause is between two tries at a conversation that is busy, or with no slot free.
const continueRetryPause = time.Second

// continuingRunner tells whether an answered conversation still waits for its turn.
type continuingRunner interface {
	ContinuationDue(ctx context.Context, convID string) (bool, error)
}

var _ continuingRunner = (*runner.Runner)(nil)

// continueAnswered takes charge of the run that goes on from the conversation's last answer, and
// reports whether it could. ctx is the answer's: the run outlives it and keeps its values, among
// them the operation without which the gateway refuses the approved call. The wait for a free
// conversation ends with the accepted call's window, or with BeginShutdown; a restart loses it, and
// the sweep then closes the call as not run.
//
// A conversation has one wait: a later answer's takes the place of the earlier one, whose work it
// also does.
func (s *Server) continueAnswered(ctx context.Context, conv string) bool {
	run, ok := s.run.(continuingRunner)
	if !ok || s.runs == nil {
		slog.Warn("agui: an answered conversation has nobody to go on: the server hosts no run with AURA_AGUI_RUN_DETACH=false",
			"conv", redact.Line(conv))
		return false
	}
	ctx = context.WithoutCancel(scopedCtx(ctx))
	running, stop := s.untilShutdown(ctx)
	waiting, cancel := context.WithTimeout(running, runner.AcceptedRunWindow)
	key := threadKey{identity: scopedIdentityID(ctx), thread: conv}
	if earlier, loaded := s.continuing.Swap(key, &cancel); loaded {
		(*earlier.(*context.CancelFunc))()
	}
	s.background.Go(func() {
		defer stop()
		defer cancel()
		defer s.continuing.CompareAndDelete(key, &cancel)
		s.continueWhenFree(ctx, waiting, run, conv)
	})
	return true
}

func (s *Server) continueWhenFree(ctx, waiting context.Context, run continuingRunner, conv string) {
	told := false
	for {
		err := s.tryContinue(ctx, waiting, run, conv)
		if err == nil || errors.Is(err, conversations.ErrConversationNotFound) {
			return
		}
		if !told && waiting.Err() == nil && !errors.Is(err, runner.ErrThreadBusy) && !errors.Is(err, errRunRegistryFull) {
			told = true
			slog.Warn("agui: an answered conversation cannot go on yet",
				"conv", redact.Line(conv), "err", redact.Line(err.Error()))
		}
		select {
		case <-time.After(continueRetryPause):
		case <-waiting.Done():
			if errors.Is(waiting.Err(), context.DeadlineExceeded) {
				slog.Warn("agui: an answered conversation never went on",
					"conv", redact.Line(conv), "err", redact.Line(err.Error()))
			}
			return
		}
	}
}

// tryContinue starts the conversation's run if one is due. A nil error means that nothing is left
// to do, whoever did it. Whether it is due is asked before the run is registered: an open cockpit
// would show an empty one.
func (s *Server) tryContinue(ctx, waiting context.Context, run continuingRunner, conv string) error {
	if s.runs.atCapacity() {
		return errRunRegistryFull
	}
	unlock, locked := s.run.TryLockThread(ctx, conv)
	if !locked {
		return runner.ErrThreadBusy
	}
	due, err := run.ContinuationDue(runner.WithThreadLockHeld(waiting), conv)
	if err != nil || !due {
		unlock()
		return err
	}
	dctx, sess, err := s.registerDetached(runner.WithThreadLockHeld(ctx), conv, unlock)
	if err != nil {
		unlock()
		return err
	}
	s.produceTurn(dctx, sess, nil, nil)
	return nil
}
