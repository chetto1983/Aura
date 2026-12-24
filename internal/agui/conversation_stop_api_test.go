package agui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/runner"
)

// stoppableRunner is an answered conversation that can be stopped. Its continuation stays due after
// a Stop, as the real one does: the thread then ends in the closed calls' answers.
type stoppableRunner struct {
	*answeredRunner
	closes atomic.Int32
	// failures fail the first closes.
	failures atomic.Int32
	// beforeLock is what another request does just before this one takes the lock.
	beforeLock func()
}

func (r *stoppableRunner) TryLockThread(ctx context.Context, conv string) (func(), bool) {
	if r.beforeLock != nil {
		r.beforeLock()
	}
	return r.answeredRunner.TryLockThread(ctx, conv)
}

func (r *stoppableRunner) StopApproved(ctx context.Context, conv string) error {
	if !r.locked.Load() || ctx.Err() != nil || conv != answeredConv || identityctx.IdentityID(ctx) != localIdentityID {
		return errors.New("closed without the lock, on an ended request, or for another conversation")
	}
	if r.failures.Add(-1) >= 0 {
		return errDSNLeak
	}
	r.closes.Add(1)
	return nil
}

func onStoppable(t *testing.T, test func(*testing.T, *Server, *stoppableRunner)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		run := &stoppableRunner{answeredRunner: newAnsweredRunner()}
		s := answerServer(run, ServerConfig{RunMaxLive: 1})
		defer stopServer(s)
		test(t, s, run)
	})
}

func postStopAs(ctx context.Context, s *Server, identity, conv string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/conversations/"+conv+"/stop", nil)
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, req.WithContext(identityctx.WithIdentityID(ctx, identity)))
	return rec
}

// wantStopped presses Stop and wants the calls closed within the given time.
func wantStopped(t *testing.T, s *Server, run *stoppableRunner, within time.Duration) {
	t.Helper()
	closes, start := run.closes.Load(), time.Now()
	if rec := postStopAs(t.Context(), s, localIdentityID, answeredConv); rec.Code != http.StatusAccepted {
		t.Fatalf("stop = %d %s, want 202", rec.Code, rec.Body)
	}
	if took := time.Since(start); took > within {
		t.Fatalf("the stop took %s, want at most %s", took, within)
	}
	if run.closes.Load() != closes+1 || run.locked.Load() {
		t.Fatalf("%d closes, locked = %v; want one more and the lock back", run.closes.Load(), run.locked.Load())
	}
}

func wantNothingToDo(t *testing.T, s *Server) {
	t.Helper()
	if rec := postRunAs(t.Context(), s, localIdentityID, bareRun); rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("a bare run = %d %q, want 204", rec.Code, rec.Body)
	}
}

func TestStopEndsTheServersWait(t *testing.T) {
	for name, after := range map[string]time.Duration{"at once": 0, "just before the server's turn": pageGoesFirst - time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
				answerHere(t, s)
				time.Sleep(after)
				wantStopped(t, s, run, 0)
				s.WaitBackground()
				wantNothingToDo(t, s)
				wantTurns(t, run.answeredRunner, 0)
			})
		})
	}
}

func TestStopCancelsTheRunThatGoesOn(t *testing.T) {
	for name, start := range map[string]func(*testing.T, *Server){
		"the page's":   func(t *testing.T, s *Server) { go postRunAs(t.Context(), s, localIdentityID, bareRun) },
		"the server's": func(*testing.T, *Server) { time.Sleep(pageGoesFirst) },
	} {
		t.Run(name, func(t *testing.T) {
			onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
				run.hold = make(chan struct{})
				answerHere(t, s)
				start(t, s)
				synctest.Wait()
				sess, live := s.runs.LiveForThread(localIdentityID, answeredConv)
				if !live {
					t.Fatal("no live run to stop")
				}
				run.due.Store(true)
				wantStopped(t, s, run, time.Second)
				if ended, _ := sess.terminalState(); !ended || run.ran()[0].Err() == nil {
					t.Fatal("the run was not cancelled before the calls were closed")
				}
				wantNothingToDo(t, s)
				wantTurns(t, run.answeredRunner, 1)
			})
		})
	}
}

// A run takes the conversation before it is registered, so Stop can find the lock taken and no run.
func TestStopReachesARunThatIsJustStarting(t *testing.T) {
	onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
		run.locked.Store(true)
		time.AfterFunc(time.Second, func() {
			dctx, sess, err := s.registerDetached(identityctx.WithIdentityID(context.Background(), localIdentityID),
				answeredConv, func() { run.locked.Store(false) })
			if err != nil {
				t.Error(err)
				return
			}
			context.AfterFunc(dctx, sess.finish)
		})
		wantStopped(t, s, run, 2*time.Second)
	})
}

// Only the run that Stop meets is cancelled: a message sent right after it is the person's next word.
func TestStopLeavesTheNextMessageAlone(t *testing.T) {
	onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
		run.locked.Store(true)
		starts := func(cancel func()) *RunSession {
			sess, err := s.runs.Start(runParams{runID: "run-" + time.Now().String(), threadID: answeredConv, identityID: localIdentityID, cancel: cancel})
			if err != nil {
				t.Error(err)
			}
			return sess
		}
		cancelled := false
		var stopped *RunSession
		stopped = starts(func() {
			stopped.finish()
			starts(func() { cancelled = true })
		})
		if rec := postStopAs(t.Context(), s, localIdentityID, answeredConv); rec.Code != http.StatusConflict {
			t.Fatalf("stop = %d %s, want 409: the message's run holds the conversation", rec.Code, rec.Body)
		}
		if cancelled {
			t.Fatal("the message's run was cancelled")
		}
		run.locked.Store(false)
	})
}

func TestStopOfAConversationThatStaysBusy(t *testing.T) {
	onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
		answerHere(t, s)
		run.locked.Store(true)
		start := time.Now()
		if rec := postStopAs(t.Context(), s, localIdentityID, answeredConv); rec.Code != http.StatusConflict {
			t.Fatalf("stop = %d %s, want 409", rec.Code, rec.Body)
		}
		if took := time.Since(start); took != stopLockWait || run.closes.Load() != 0 {
			t.Fatalf("it gave up after %s with %d closes, want %s and none", took, run.closes.Load(), stopLockWait)
		}
		run.locked.Store(false)
		// Refused, it still holds what was approved, and the page asks again.
		wantNothingToDo(t, s)
		wantStopped(t, s, run, 0)
		wantTurns(t, run.answeredRunner, 0)
	})
}

func TestStopDoesNotHoldTheShutdown(t *testing.T) {
	onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
		run.locked.Store(true)
		time.AfterFunc(time.Second, s.BeginShutdown)
		start := time.Now()
		if rec := postStopAs(t.Context(), s, localIdentityID, answeredConv); rec.Code != http.StatusConflict {
			t.Fatalf("stop = %d, want 409", rec.Code)
		}
		if took := time.Since(start); took != time.Second {
			t.Fatalf("the stop ended after %s, want with the shutdown", took)
		}
	})
}

// After a restart the server knows of no answer, and the page's request can still be on its way.
func TestStopOfAnAnswerTheServerNeverKnew(t *testing.T) {
	for name, block := range map[string]func(*testing.T, *Server, *stoppableRunner) (free func()){
		"the conversation is free": func(*testing.T, *Server, *stoppableRunner) func() { return func() {} },
		"the conversation is busy": func(_ *testing.T, _ *Server, run *stoppableRunner) func() {
			run.locked.Store(true)
			return func() { run.locked.Store(false) }
		},
		"no free slot for a run": func(t *testing.T, s *Server, _ *stoppableRunner) func() {
			busy, err := s.runs.Start(runParams{runID: "run-busy", threadID: "other", identityID: localIdentityID, cancel: func() {}})
			if err != nil {
				t.Fatal(err)
			}
			return busy.finish
		},
	} {
		t.Run(name, func(t *testing.T) {
			onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
				wantStopped(t, s, run, 0)
				free := block(t, s, run)
				wantNothingToDo(t, s)
				free()
				wantTurns(t, run.answeredRunner, 0)
			})
		})
	}
}

func TestAMessageAfterStopRuns(t *testing.T) {
	onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
		answerHere(t, s)
		wantStopped(t, s, run, 0)
		if rec := postRunAs(t.Context(), s, localIdentityID, aMessage); rec.Code != http.StatusOK {
			t.Fatalf("message = %d %s, want it to run", rec.Code, rec.Body)
		}
		wantTurns(t, run.answeredRunner, 1)
	})
}

// The card left open is answered later, and the conversation goes on from it.
func TestAnAnswerAfterStopGoesOn(t *testing.T) {
	onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
		answerHere(t, s)
		wantStopped(t, s, run, 0)
		answerHere(t, s)
		wantTurns(t, run.answeredRunner, 1)
	})
}

// An answer given while Stop waits is closed with the others, so nothing goes on from it either.
func TestAnAnswerWhileStopWaitsIsStoppedToo(t *testing.T) {
	onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
		answerHere(t, s)
		run.locked.Store(true)
		time.AfterFunc(time.Second, func() {
			answerHere(t, s)
			run.locked.Store(false)
		})
		wantStopped(t, s, run, 2*time.Second)
		wantNothingToDo(t, s)
		wantTurns(t, run.answeredRunner, 0)
	})
}

// The page's run finds the conversation free only once the Stop before it is over: what the Stop said
// of the last answer has to be read after that.
func TestThePagesRunReadsTheLastAnswerUnderTheLock(t *testing.T) {
	onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
		answerHere(t, s)
		ctx := identityctx.WithIdentityID(t.Context(), localIdentityID)
		run.beforeLock = func() { s.stopsHere(ctx, answeredConv) }
		wantNothingToDo(t, s)
		run.beforeLock = nil
		wantTurns(t, run.answeredRunner, 0)
	})
}

// The server's try can be past its wait when Stop ends it. asked is the case that reads nothing else.
func TestATryThatStopOvertookStartsNothing(t *testing.T) {
	onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
		answerHere(t, s)
		ctx := identityctx.WithIdentityID(context.Background(), localIdentityID)
		s.lastAnswer(ctx, answeredConv).asked.Store(true)
		waiting, stop := context.WithCancel(ctx)
		stop()
		if err := s.tryContinue(ctx, waiting, run, answeredConv); !errors.Is(err, context.Canceled) {
			t.Fatalf("a try after its wait = %v, want it refused", err)
		}
		wantStopped(t, s, run, 0)
		wantTurns(t, run.answeredRunner, 0)
	})
}

func TestStopOfWhatIsNotTheCallersIs404(t *testing.T) {
	const stranger = "43434343-4343-4343-4343-434343434343"
	for name, tc := range map[string]struct{ identity, conv string }{
		"another identity's":  {stranger, answeredConv},
		"no conversation":     {localIdentityID, answeredToken},
		"not an id of any":    {localIdentityID, "nope"},
		"a stranger's no-one": {stranger, answeredToken},
	} {
		t.Run(name, func(t *testing.T) {
			onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
				s.conv = ownedOnly{s.conv}
				answerHere(t, s)
				if rec := postStopAs(t.Context(), s, tc.identity, tc.conv); rec.Code != http.StatusNotFound {
					t.Fatalf("stop = %d, want 404", rec.Code)
				}
				if run.closes.Load() != 0 {
					t.Fatal("a call was closed")
				}
				wantTurns(t, run.answeredRunner, 1)
			})
		})
	}
}

func TestStopWithNoDetachedRunsClosesTheCalls(t *testing.T) {
	run := &stoppableRunner{answeredRunner: newAnsweredRunner()}
	s := NewServer(run, &fakeConvStore{known: map[string]bool{answeredConv: true}}, ServerConfig{})
	wantStopped(t, s, run, time.Second)
	if s.lastAnswer(identityctx.WithIdentityID(t.Context(), localIdentityID), answeredConv) != nil {
		t.Fatal("a mark was left that no answer would replace")
	}
}

func TestStopThatFailsIsReportedAndHoldsWhatWasApproved(t *testing.T) {
	onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
		run.failures.Store(1)
		answerHere(t, s)
		rec := postStopAs(t.Context(), s, localIdentityID, answeredConv)
		if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "supersecret") || run.locked.Load() {
			t.Fatalf("stop = %d %q, locked = %v; want a clean 500 and the lock back", rec.Code, rec.Body, run.locked.Load())
		}
		wantNothingToDo(t, s)
		wantStopped(t, s, run, 0)
		wantTurns(t, run.answeredRunner, 0)
	})
}

func TestStopGoesThroughWithThePageClosed(t *testing.T) {
	onStoppable(t, func(t *testing.T, s *Server, run *stoppableRunner) {
		run.locked.Store(true)
		page, closePage := context.WithCancel(t.Context())
		closePage()
		time.AfterFunc(time.Second, func() { run.locked.Store(false) })
		postStopAs(page, s, localIdentityID, answeredConv)
		if run.closes.Load() != 1 {
			t.Fatalf("%d closes, want one", run.closes.Load())
		}
	})
}

func TestStopNeedsARunnerThatCanStop(t *testing.T) {
	onAnswered(t, ServerConfig{}, func(t *testing.T, s *Server, run *answeredRunner) {
		if rec := postStopAs(t.Context(), s, localIdentityID, answeredConv); rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("stop = %d, want 503", rec.Code)
		}
	})
}

// The answer, the page's run and two Stops race on real goroutines. Whatever the order, both Stops
// go through, and nothing is left running or waiting.
func TestStopsRacingTheAnswerAndItsRun(t *testing.T) {
	for range 50 {
		run := &stoppableRunner{answeredRunner: newAnsweredRunner()}
		run.hold = make(chan struct{})
		s := answerServer(run, ServerConfig{})
		answerHere(t, s)
		var page, stops sync.WaitGroup
		page.Go(func() { postRunAs(t.Context(), s, localIdentityID, bareRun) })
		for range 2 {
			stops.Go(func() {
				if rec := postStopAs(t.Context(), s, localIdentityID, answeredConv); rec.Code != http.StatusAccepted {
					t.Errorf("stop = %d %s", rec.Code, rec.Body)
				}
			})
		}
		stops.Wait()
		close(run.hold)
		page.Wait()
		s.WaitBackground()
		if _, live := s.runs.LiveForThread(localIdentityID, answeredConv); live || run.locked.Load() || run.closes.Load() != 2 || len(run.ran()) > 1 {
			t.Fatalf("live = %v, locked = %v, %d closes, %d turns", live, run.locked.Load(), run.closes.Load(), len(run.ran()))
		}
		stopServer(s)
	}
}

var _ approvedStopper = (*runner.Runner)(nil)
