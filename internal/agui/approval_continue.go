package agui

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/chetto1983/aura/internal/runner"
)

// approval_continue.go makes a conversation go on after its last card was answered. The thread that
// has it open does it by itself, with a bare POST /agent/run: no message, no resume, no branch. The
// server does it for a page that does not have it open (spec 2026-12-22, "Decide from the panel"),
// and for one that was left before its run started. Whoever comes second finds that the other went.

// outcomeContinued is the resolve's outcome when the server has taken charge of the conversation's
// run, so that no page starts another.
const outcomeContinued = "continued"

// continueRetryPause is between two tries at a conversation that is busy, or with no slot free.
const continueRetryPause = time.Second

// pageGoesFirst is what the server leaves to the page that said it would go on. Its run follows the
// answer's reply at once, and an open page shows it from its first word, so the server comes only
// when the page must be gone: longer than a slow phone's request takes, and short for a person who
// pressed Send and left.
const pageGoesFirst = 12 * time.Second

// answered is a conversation's last answer. It is kept while the server waits to go on from it, and
// once a run did, until the next answer: a page's own run can still be on its way.
type answered struct {
	stop   context.CancelFunc
	wentOn atomic.Bool
	// asked: the page's run came and could not start. The server's then starts without asking whether
	// it is due, as the page's would have: a record that lands after the last decline hides that it is.
	asked atomic.Bool
}

// continuingRunner tells whether an answered conversation still waits for its turn.
type continuingRunner interface {
	ContinuationDue(ctx context.Context, convID string) (bool, error)
}

var _ continuingRunner = (*runner.Runner)(nil)

// continueAnswered takes charge of the run that goes on from the conversation's last answer, first
// tried after delay, and reports whether it could. ctx is the answer's: the run outlives it and
// keeps its values, among them the operation without which the gateway refuses the approved call.
// The wait for a free conversation ends with the accepted call's window, or with BeginShutdown; a
// restart loses it, and the sweep then closes the call as not run.
//
// A conversation has one wait: a later answer's takes the place of the earlier one, whose work it
// also does.
func (s *Server) continueAnswered(ctx context.Context, conv string, delay time.Duration) bool {
	run, ok := s.run.(continuingRunner)
	if !ok || s.runs == nil {
		if delay > 0 {
			return false // the page goes on by itself
		}
		slog.Warn("agui: an answered conversation has nobody to go on: the server hosts no run with AURA_AGUI_RUN_DETACH=false",
			"conv", redact.Line(conv))
		return false
	}
	ctx = context.WithoutCancel(scopedCtx(ctx))
	running, stop := s.untilShutdown(ctx)
	waiting, cancel := context.WithTimeout(running, runner.AcceptedRunWindow)
	key := threadKey{identity: scopedIdentityID(ctx), thread: conv}
	last := &answered{stop: cancel}
	if earlier, loaded := s.answered.Swap(key, last); loaded {
		earlier.(*answered).stop()
	}
	s.background.Go(func() {
		defer stop()
		defer cancel()
		s.continueWhenFree(ctx, waiting, run, conv, delay)
		if !last.wentOn.Load() {
			s.answered.CompareAndDelete(key, last)
		}
	})
	return true
}

// lastAnswer is the conversation's answer that the server waits to go on from, or that a run already
// went on from; nil when it knows of none, as after a restart.
func (s *Server) lastAnswer(ctx context.Context, conv string) *answered {
	last, _ := s.answered.Load(threadKey{identity: scopedIdentityID(ctx), thread: conv})
	known, _ := last.(*answered)
	return known
}

// goesOn says that a run of the conversation starts, with the thread lock held: it reads the last
// answer, so nobody else has to go on from it. A run the person then stops is not started again.
func (s *Server) goesOn(ctx context.Context, conv string) {
	if last := s.lastAnswer(ctx, conv); last != nil {
		last.wentOn.Store(true)
		last.stop()
	}
}

func (s *Server) continueWhenFree(ctx, waiting context.Context, run continuingRunner, conv string, delay time.Duration) {
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-waiting.Done():
			return
		}
	}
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

// tryContinue starts the conversation's run if one is due, or if the page asked for it. A nil error
// means that nothing is left to do, whoever did it. Whether it is due is asked before the run is
// registered: an open cockpit would show an empty one.
func (s *Server) tryContinue(ctx, waiting context.Context, run continuingRunner, conv string) error {
	if s.runs.atCapacity() {
		return errRunRegistryFull
	}
	unlock, locked := s.run.TryLockThread(ctx, conv)
	if !locked {
		return runner.ErrThreadBusy
	}
	if last := s.lastAnswer(ctx, conv); last == nil || !last.asked.Load() {
		due, err := run.ContinuationDue(runner.WithThreadLockHeld(waiting), conv)
		if err != nil || !due {
			unlock()
			return err
		}
	}
	dctx, sess, err := s.registerDetached(runner.WithThreadLockHeld(ctx), conv, unlock)
	if err != nil {
		unlock()
		return err
	}
	s.produceTurn(dctx, sess, nil, nil)
	return nil
}
