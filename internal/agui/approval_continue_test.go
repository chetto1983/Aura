package agui

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/elicit"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/runner"
)

const (
	answeredConv  = "41414141-4141-4141-4141-414141414141"
	answeredToken = "42424242-4242-4242-4242-424242424242"
	acceptAndGo   = `{"action":"accept","content":"ok","continue":true}`
)

// answeredRunner is a conversation whose pause is answered over HTTP. Its continuation is due
// until a turn takes it, as the stored conversation says it to the real runner.
type answeredRunner struct {
	detachLockRunner
	due    atomic.Bool
	checks atomic.Int32
	// hold keeps a turn running until it is closed.
	hold chan struct{}

	mu      sync.Mutex
	answers int
	// dueErrs fail the first checks, in order.
	dueErrs []error
	turns   []context.Context
}

func newAnsweredRunner() *answeredRunner {
	r := &answeredRunner{}
	r.due.Store(true)
	return r
}

func (r *answeredRunner) SubmitAnswer(context.Context, string, runner.ResponseInput) (runner.ResolveDirective, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answers++
	return r.directive, nil
}

func (r *answeredRunner) ContinuationDue(ctx context.Context, conv string) (bool, error) {
	r.checks.Add(1)
	if !r.locked.Load() || conv != answeredConv || identityctx.IdentityID(ctx) != localIdentityID {
		return false, errors.New("asked without the lock, or for another conversation")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.dueErrs) > 0 {
		err := r.dueErrs[0]
		r.dueErrs = r.dueErrs[1:]
		return false, err
	}
	return r.due.Load(), nil
}

func (r *answeredRunner) failChecks(errs ...error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dueErrs = errs
}

func (r *answeredRunner) Turn(ctx context.Context, _ string, userMsg *string) iter.Seq2[*agent.Event, error] {
	return func(yield func(*agent.Event, error) bool) {
		r.mu.Lock()
		r.turns = append(r.turns, ctx)
		r.mu.Unlock()
		if !r.due.Swap(false) || userMsg != nil {
			yield(nil, errors.New("a second turn, or one with a message"))
			return
		}
		if r.hold != nil {
			select {
			case <-r.hold:
			case <-ctx.Done():
				return
			}
		}
		for _, ev := range textTurn("sent") {
			if !yield(ev, nil) {
				return
			}
		}
	}
}

// ran are the contexts of the turns driven so far.
func (r *answeredRunner) ran() []context.Context {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.turns)
}

// answerServer serves answeredConv's waiting card on a server that can host runs.
func answerServer(run Runner, cfg ServerConfig) *Server {
	s := NewServer(run, &fakeConvStore{known: map[string]bool{answeredConv: true}}, cfg)
	s.SetApprovalStore(&fakeApprovalStore{got: askuser.Pending{Token: answeredToken, ConversationID: answeredConv}})
	s.SetRunRegistry(NewRunRegistry(cfg))
	return s
}

// stopServer is the daemon's drain, and ends what a test left waiting.
func stopServer(s *Server) {
	s.BeginShutdown()
	s.runs.Close()
	s.WaitBackground()
}

// operationCtx is ctx inside a mutation's operation, as idempotencyMutation makes it.
func operationCtx(t *testing.T, ctx context.Context, key string) context.Context {
	t.Helper()
	ctx, err := idempotency.WithOperation(ctx, idempotency.Operation{
		Key:         idempotency.OperationKey{IdentityID: localIdentityID, Scope: idempotency.ScopeHTTPMutation, Key: key},
		Fingerprint: [32]byte{1}, ClaimToken: 1,
	})
	if err != nil {
		t.Error(err)
	}
	return ctx
}

// postAnswer resolves the card as its owner, and closes the page once the reply is there.
func postAnswer(t *testing.T, s *Server, body string) (int, string) {
	t.Helper()
	ctx, closePage := context.WithCancel(identityctx.WithIdentityID(context.Background(), localIdentityID))
	defer closePage()
	ctx = operationCtx(t, ctx, "the-answer")
	req := httptest.NewRequest(http.MethodPost, "/api/approvals/"+answeredToken+"/resolve", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, req.WithContext(ctx))
	var got struct{ Outcome string }
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	return rec.Code, got.Outcome
}

func wantContinued(t *testing.T, s *Server) {
	t.Helper()
	if code, outcome := postAnswer(t, s, acceptAndGo); code != http.StatusOK || outcome != "continued" {
		t.Errorf("answer = %d %q, want continued", code, outcome)
	}
}

// The run outlives the page, belongs to the person, is found as the conversation's live run, and
// carries what an approved call needs: the answer's operation and somewhere to ask a form.
func TestTheLastAnswerStartsTheConversationsRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := newAnsweredRunner()
		run.hold = make(chan struct{})
		s := answerServer(run, ServerConfig{})
		defer stopServer(s)
		wantContinued(t, s)
		synctest.Wait()

		sess, live := s.runs.LiveForThread(localIdentityID, answeredConv)
		turns := run.ran()
		if !live || len(turns) != 1 {
			t.Fatalf("live = %v with %d turns, want one live run", live, len(turns))
		}
		if turns[0].Err() != nil {
			t.Fatal("the run ended with the page")
		}
		if op, ok := idempotency.OperationFromContext(turns[0]); !ok || op.Key.Key != "the-answer" {
			t.Fatalf("the run's operation = %+v, %v; want the answer's", op, ok)
		}
		if elicit.AskerFrom(turns[0]) == nil {
			t.Fatal("the run has nowhere to show a form")
		}
		close(run.hold)
		synctest.Wait()
		if done, _ := sess.terminalState(); !done || run.locked.Load() {
			t.Fatalf("ended = %v, still locked = %v", done, run.locked.Load())
		}
	})
}

func TestAnAnswerThatStartsNoRun(t *testing.T) {
	const accept = `{"action":"accept","content":"ok"}`
	for name, tc := range map[string]struct {
		body    string
		outcome runner.ResolveOutcome
		want    string
		server  func(*Server)
	}{
		"without the flag":     {body: accept, want: "continue"},
		"another card waits":   {body: acceptAndGo, outcome: runner.OutcomePending, want: "pending"},
		"a cancel":             {body: `{"action":"cancel","continue":true}`, outcome: runner.OutcomeTerminated, want: "terminated"},
		"a worker's card":      {body: acceptAndGo, outcome: runner.OutcomeApproved, want: "approved"},
		"runs are not hosted":  {body: acceptAndGo, want: "continue", server: func(s *Server) { s.SetRunRegistry(nil) }},
		"nobody owns the card": {body: acceptAndGo, want: "continue", server: func(s *Server) { s.approvals = nil }},
	} {
		t.Run(name, func(t *testing.T) {
			run := newAnsweredRunner()
			run.directive = runner.ResolveDirective{Outcome: tc.outcome}
			s := answerServer(run, ServerConfig{})
			t.Cleanup(s.runs.Close)
			if tc.server != nil {
				tc.server(s)
			}
			if code, outcome := postAnswer(t, s, tc.body); code != http.StatusOK || outcome != tc.want {
				t.Fatalf("answer = %d %q, want %q", code, outcome, tc.want)
			}
			s.WaitBackground()
			if n := len(run.ran()); n != 0 || run.checks.Load() != 0 {
				t.Fatalf("%d runs after %d checks, want none", n, run.checks.Load())
			}
		})
	}
}

func TestAStrangersAnswerStartsNothing(t *testing.T) {
	run := newAnsweredRunner()
	s := answerServer(run, ServerConfig{})
	defer stopServer(s)
	s.SetApprovalStore(&fakeApprovalStore{getErr: askuser.ErrPauseNotFound})
	if code, _ := postAnswer(t, s, acceptAndGo); code != http.StatusNotFound {
		t.Fatalf("answer = %d, want 404", code)
	}
	s.WaitBackground()
	if run.answers != 0 || run.checks.Load() != 0 {
		t.Fatal("a foreign card was answered, or its conversation was touched")
	}
}

// What is in the way of the run when the answer comes, and passes.
func TestTheRunIsTriedAgainUntilItStarts(t *testing.T) {
	for name, block := range map[string]func(*testing.T, *Server, *answeredRunner) (free func()){
		"another run holds the conversation": func(_ *testing.T, _ *Server, run *answeredRunner) func() {
			run.locked.Store(true)
			return func() { run.locked.Store(false) }
		},
		"no free slot for a run": func(t *testing.T, s *Server, _ *answeredRunner) func() {
			busy, err := s.runs.Start(runParams{runID: "run-busy", threadID: "other", identityID: localIdentityID, cancel: func() {}})
			if err != nil {
				t.Fatal(err)
			}
			return busy.finish
		},
		"the database is away": func(_ *testing.T, _ *Server, run *answeredRunner) func() {
			run.failChecks(errDSNLeak, errDSNLeak)
			return func() {}
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				run := newAnsweredRunner()
				s := answerServer(run, ServerConfig{RunMaxLive: 1})
				defer stopServer(s)
				free := block(t, s, run)
				wantContinued(t, s)
				synctest.Wait()
				if len(run.ran()) != 0 {
					t.Fatal("the run started with the way blocked")
				}
				free()
				time.Sleep(3 * continueRetryPause)
				synctest.Wait()
				if len(run.ran()) != 1 || run.locked.Load() {
					t.Fatalf("%d turns, locked = %v; want one, and the lock back", len(run.ran()), run.locked.Load())
				}
				checks := run.checks.Load()
				time.Sleep(time.Hour)
				if run.checks.Load() != checks {
					t.Fatal("it went on trying after the run")
				}
			})
		})
	}
}

// Every way the wait ends with no run: each leaves the conversation free and nothing trying.
func TestTheWaitEndsWithNothingToRun(t *testing.T) {
	for name, tc := range map[string]struct {
		during func(*Server, *answeredRunner)
		within time.Duration
	}{
		"another run or a message went first": {
			during: func(_ *Server, run *answeredRunner) {
				run.due.Store(false)
				run.locked.Store(false)
			},
			within: 2 * continueRetryPause,
		},
		"the conversation was deleted": {
			during: func(_ *Server, run *answeredRunner) {
				run.failChecks(conversations.ErrConversationNotFound)
				run.locked.Store(false)
			},
			within: 2 * continueRetryPause,
		},
		"its 30 minutes are over": {
			during: func(*Server, *answeredRunner) {},
			within: runner.AcceptedRunWindow,
		},
		"the server stops": {
			during: func(s *Server, _ *answeredRunner) { s.BeginShutdown() },
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				run := newAnsweredRunner()
				run.locked.Store(true)
				s := answerServer(run, ServerConfig{})
				defer stopServer(s)
				wantContinued(t, s)
				synctest.Wait()
				start := time.Now()
				tc.during(s, run)
				s.WaitBackground()
				if took := time.Since(start); took > tc.within {
					t.Fatalf("it went on for %s, want at most %s", took, tc.within)
				}
				run.locked.Store(false)
				time.Sleep(time.Hour)
				if len(run.ran()) != 0 {
					t.Fatal("a run started after the wait ended")
				}
			})
		})
	}
}

// Two answers of one conversation, for one turn or for two, leave one wait. The later one has its
// own 30 minutes.
func TestTwoAnswersOfAConversationShareOneWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := newAnsweredRunner()
		run.locked.Store(true)
		s := answerServer(run, ServerConfig{})
		defer stopServer(s)
		wantContinued(t, s)
		time.Sleep(runner.AcceptedRunWindow - time.Minute)
		wantContinued(t, s)
		time.Sleep(10 * time.Minute)
		run.failChecks(errDSNLeak, errDSNLeak, errDSNLeak, errDSNLeak, errDSNLeak)
		run.locked.Store(false)
		time.Sleep(2*continueRetryPause + continueRetryPause/2)
		if n := run.checks.Load(); n < 2 || n > 3 {
			t.Fatalf("%d checks in two pauses and a half, want one wait's", n)
		}
		time.Sleep(time.Minute)
		if len(run.ran()) != 1 {
			t.Fatalf("%d turns, want one", len(run.ran()))
		}
	})
}

// The answers race each other and the run they start, on real goroutines.
func TestAnswersRacingForOneConversationRunItOnce(t *testing.T) {
	run := newAnsweredRunner()
	s := answerServer(run, ServerConfig{})
	defer stopServer(s)
	var answers sync.WaitGroup
	for range 8 {
		answers.Go(func() { wantContinued(t, s) })
	}
	answers.Wait()
	s.WaitBackground()
	for deadline := time.Now().Add(5 * time.Second); len(run.ran()) == 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if n := len(run.ran()); n != 1 {
		t.Fatalf("%d turns, want one", n)
	}
}

// A run that waits for a busy conversation is no news. What will not pass by itself is told as it
// happens, once, and not only when the wait is over.
func TestTheWaitSaysOnceWhatStopsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := captureWarnings(t)
		run := newAnsweredRunner()
		run.locked.Store(true)
		s := answerServer(run, ServerConfig{})
		defer stopServer(s)
		wantContinued(t, s)
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := logs.String(); strings.Contains(got, "answered conversation") {
			t.Fatalf("a busy conversation was logged: %s", got)
		}
		run.failChecks(slices.Repeat([]error{errDSNLeak}, 10)...)
		run.locked.Store(false)
		time.Sleep(3 * continueRetryPause)
		synctest.Wait()
		if n := strings.Count(logs.String(), "an answered conversation cannot go on yet"); n != 1 {
			t.Fatalf("told %d times after %d failures, want once: %s", n, run.checks.Load(), logs.String())
		}
	})
}

func TestAnAnswerTheServerCannotGoOnFromIsLogged(t *testing.T) {
	logs := captureWarnings(t)
	s := answerServer(newAnsweredRunner(), ServerConfig{})
	s.runs.Close()
	s.SetRunRegistry(nil)
	if _, outcome := postAnswer(t, s, `{"action":"accept","content":"ok"}`); outcome != "continue" || logs.String() != "" {
		t.Fatalf("without the flag: %q, log %q", outcome, logs.String())
	}
	if _, outcome := postAnswer(t, s, acceptAndGo); outcome != "continue" {
		t.Fatalf("outcome = %q, want continue", outcome)
	}
	if got := logs.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "AURA_AGUI_RUN_DETACH") {
		t.Fatalf("log = %q, want one line that names the switch", got)
	}
}
