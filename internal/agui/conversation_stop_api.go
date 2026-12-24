package agui

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/chetto1983/aura/internal/runner"
)

// conversation_stop_api.go is Stop for a conversation that goes on from an answer (spec 2026-12-24,
// "Stop after Invia"). It cancels the run, if one is on, and closes the approved calls that have not
// begun, which a cancel by the run's id (handleRunCancel) does not: the page asks for it from the
// answer on, also when it knows the run's id. A run that a message started is cancelled by its id.

const (
	// stopLockWait is what a cancelled run has to let its conversation go.
	stopLockWait  = 5 * time.Second
	stopLockPause = 10 * time.Millisecond
	// stopTimeout bounds the whole Stop, which outlives its request.
	stopTimeout = 2 * stopLockWait
)

// approvedStopper closes the approved calls of a conversation that have not begun.
type approvedStopper interface {
	StopApproved(ctx context.Context, convID string) error
}

// handleStopConversation answers 202 once nothing of what the person approved can start any more.
// 409 is a conversation that was not free in time: no new run goes on from the answers given before
// the Stop, but the turn that holds it may still be running them. No call was closed, so the page may
// ask again.
func (s *Server) handleStopConversation(w http.ResponseWriter, r *http.Request) {
	stopper, ok := s.run.(approvedStopper)
	if !ok {
		http.Error(w, "stop unavailable", http.StatusServiceUnavailable)
		return
	}
	id, ok := s.ownedConversation(w, r)
	if !ok {
		return
	}
	// A person can press Stop and leave: the page's end does not take the Stop back.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(scopedCtx(r.Context())), stopTimeout)
	defer cancel()
	err := s.stopConversation(ctx, stopper, id)
	if errors.Is(err, runner.ErrThreadBusy) {
		http.Error(w, "conversation busy", http.StatusConflict)
		return
	}
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSONStatus(w, http.StatusAccepted, map[string]string{"status": "stopped"})
}

func (s *Server) stopConversation(ctx context.Context, stopper approvedStopper, conv string) error {
	s.stopsHere(ctx, conv)
	unlock, ok := s.cancelRunAndLock(ctx, conv)
	if !ok {
		return runner.ErrThreadBusy
	}
	defer unlock()
	// Again, for an answer given during the wait: its call is closed below with the others.
	s.stopsHere(ctx, conv)
	return stopper.StopApproved(runner.WithThreadLockHeld(ctx), conv)
}

// cancelRunAndLock cancels the conversation's run and takes its lock. A run takes the lock before it
// is registered, so it is looked for until one is found. Only the first is cancelled: one that comes
// after it is a new message's, since a bare run finds the mark of stopsHere.
func (s *Server) cancelRunAndLock(ctx context.Context, conv string) (unlock func(), ok bool) {
	waiting, cancel := context.WithTimeout(ctx, stopLockWait)
	defer cancel()
	waiting, stop := s.untilShutdown(waiting)
	defer stop()
	cancelled := s.runs == nil
	for {
		if !cancelled {
			var live *RunSession
			if live, cancelled = s.runs.LiveForThread(scopedIdentityID(ctx), conv); cancelled {
				live.cancel()
			}
		}
		if unlock, ok = s.run.TryLockThread(ctx, conv); ok {
			return unlock, true
		}
		select {
		case <-time.After(stopLockPause):
		case <-waiting.Done():
			return nil, false
		}
	}
}
