package agui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/runner"
)

// The page that answers says nothing to the server and goes on by itself, with a bare /agent/run.
// The server goes on in its place when it does not, and the two never both run.

const (
	acceptHere = `{"action":"accept","content":"ok"}`
	bareRun    = `{"threadId":"` + answeredConv + `","messages":[]}`
	aMessage   = `{"threadId":"` + answeredConv + `","messages":[{"id":"m","role":"user","content":"never mind"}]}`
)

// postRunAs posts /agent/run as identity and returns when its stream has ended.
func postRunAs(ctx context.Context, s *Server, identity, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/agent/run", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, req.WithContext(identityctx.WithIdentityID(ctx, identity)))
	return rec
}

// ownedOnly is a store whose conversations are all the local identity's.
type ownedOnly struct{ ConversationStore }

func (o ownedOnly) GetForIdentity(ctx context.Context, id, identity string) (conversations.Conversation, error) {
	if identity != localIdentityID {
		return conversations.Conversation{}, conversations.ErrConversationNotFound
	}
	return o.ConversationStore.GetForIdentity(ctx, id, identity)
}

func answerHere(t *testing.T, s *Server) {
	t.Helper()
	if code, outcome := postAnswer(t, s, acceptHere); code != http.StatusOK || outcome != "continue" {
		t.Fatalf("answer = %d %q, want continue", code, outcome)
	}
}

// wantTurns looks past every wait of the server.
func wantTurns(t *testing.T, run *answeredRunner, want int) {
	t.Helper()
	time.Sleep(time.Hour)
	synctest.Wait()
	if got := len(run.ran()); got != want || run.locked.Load() {
		t.Fatalf("%d turns, locked = %v; want %d and the lock back", got, run.locked.Load(), want)
	}
}

func onAnswered(t *testing.T, cfg ServerConfig, test func(*testing.T, *Server, *answeredRunner)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		run := newAnsweredRunner()
		s := answerServer(run, cfg)
		defer stopServer(s)
		test(t, s, run)
	})
}

func TestThePageThatNeverCameIsReplaced(t *testing.T) {
	onAnswered(t, ServerConfig{}, func(t *testing.T, s *Server, run *answeredRunner) {
		answerHere(t, s)
		time.Sleep(pageGoesFirst - time.Millisecond)
		synctest.Wait()
		if len(run.ran()) != 0 || run.checks.Load() != 0 {
			t.Fatal("the server did not leave the page its time")
		}
		wantTurns(t, run, 1)
	})
}

func TestThePageGoesOnAndTheServerDoesNot(t *testing.T) {
	for name, late := range map[string]time.Duration{"at once": 0, "just before the server": pageGoesFirst - time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			onAnswered(t, ServerConfig{}, func(t *testing.T, s *Server, run *answeredRunner) {
				answerHere(t, s)
				time.Sleep(late)
				start := time.Now()
				if rec := postRunAs(t.Context(), s, localIdentityID, bareRun); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "sent") {
					t.Fatalf("run = %d %s", rec.Code, rec.Body)
				}
				if took := time.Since(start); took != 0 {
					t.Fatalf("the page waited %s", took)
				}
				wantTurns(t, run, 1)
			})
		})
	}
}

// The page's request can come when the server's run has ended, or while it is on.
func TestThePageComesAfterTheServer(t *testing.T) {
	for name, live := range map[string]bool{"the run has ended": false, "the run is on": true} {
		t.Run(name, func(t *testing.T) {
			onAnswered(t, ServerConfig{}, func(t *testing.T, s *Server, run *answeredRunner) {
				if live {
					run.hold = make(chan struct{})
				}
				answerHere(t, s)
				time.Sleep(pageGoesFirst)
				synctest.Wait()
				// Twice: a second tab's is no different.
				for range 2 {
					if rec := postRunAs(t.Context(), s, localIdentityID, bareRun); rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
						t.Fatalf("run = %d %q, want nothing to do", rec.Code, rec.Body)
					}
				}
				if live {
					close(run.hold)
				}
				wantTurns(t, run, 1)
			})
		})
	}
}

// What stops the page's run would have stopped it for good; the server's wait gets through, and runs
// what the page asked for, though the stored conversation says by then that nothing is due.
func TestThePageFindsTheWayBlocked(t *testing.T) {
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
	} {
		t.Run(name, func(t *testing.T) {
			onAnswered(t, ServerConfig{RunMaxLive: 1}, func(t *testing.T, s *Server, run *answeredRunner) {
				answerHere(t, s)
				free := block(t, s, run)
				if rec := postRunAs(t.Context(), s, localIdentityID, bareRun); rec.Code != http.StatusNoContent {
					t.Fatalf("run = %d %s, want it left to the server", rec.Code, rec.Body)
				}
				time.Sleep(time.Minute)
				if len(run.ran()) != 0 {
					t.Fatal("a run started with the way blocked")
				}
				run.due.Store(false)
				free()
				wantTurns(t, run, 1)
			})
		})
	}
}

// A run stopped before it took the approved call leaves it due. The person stopped it: the server
// does not start it again.
func TestAStoppedRunIsNotStartedAgain(t *testing.T) {
	onAnswered(t, ServerConfig{}, func(t *testing.T, s *Server, run *answeredRunner) {
		run.hold = make(chan struct{})
		answerHere(t, s)
		go postRunAs(t.Context(), s, localIdentityID, bareRun)
		synctest.Wait()
		sess, live := s.runs.LiveForThread(localIdentityID, answeredConv)
		if !live {
			t.Fatal("no live run to stop")
		}
		req := httptest.NewRequest(http.MethodPost, "/agent/runs/"+sess.RunID+"/cancel", nil)
		rec := httptest.NewRecorder()
		s.Mux().ServeHTTP(rec, req.WithContext(identityctx.WithIdentityID(t.Context(), localIdentityID)))
		if rec.Code != http.StatusAccepted {
			t.Fatalf("stop = %d %s", rec.Code, rec.Body)
		}
		run.due.Store(true)
		wantTurns(t, run, 1)
	})
}

// A message reads the answers before it. The page's own request, still on its way, adds nothing.
func TestAMessageInBetweenAnswersForBoth(t *testing.T) {
	onAnswered(t, ServerConfig{}, func(t *testing.T, s *Server, run *answeredRunner) {
		answerHere(t, s)
		postRunAs(t.Context(), s, localIdentityID, aMessage)
		if rec := postRunAs(t.Context(), s, localIdentityID, bareRun); rec.Code != http.StatusNoContent {
			t.Fatalf("run = %d %s, want nothing to do", rec.Code, rec.Body)
		}
		wantTurns(t, run, 1)
	})
}

// An edit closes the turn that was answered and runs over its own branch. One that could not fork ran
// nothing, so the answer still waits for its run.
func TestAnEditGoesOnInThePagesPlace(t *testing.T) {
	for name, tc := range map[string]struct {
		forkErr           error
		edited, bare, ran int
	}{
		"it ran":           {nil, http.StatusOK, http.StatusNoContent, 0},
		"it could not run": {conversations.ErrTurnNotFound, http.StatusNotFound, http.StatusOK, 1},
	} {
		t.Run(name, func(t *testing.T) {
			onAnswered(t, ServerConfig{}, func(t *testing.T, s *Server, run *answeredRunner) {
				s.conv = forkStore{s.conv, tc.forkErr}
				answerHere(t, s)
				req := httptest.NewRequest(http.MethodPost, "/api/conversations/"+answeredConv+"/edit", strings.NewReader(`{"diverge_seq":1,"content":"instead"}`))
				rec := httptest.NewRecorder()
				s.Mux().ServeHTTP(rec, req.WithContext(identityctx.WithIdentityID(t.Context(), localIdentityID)))
				if rec.Code != tc.edited {
					t.Fatalf("edit = %d %s, want %d", rec.Code, rec.Body, tc.edited)
				}
				if rec := postRunAs(t.Context(), s, localIdentityID, bareRun); rec.Code != tc.bare {
					t.Fatalf("run = %d %s, want %d", rec.Code, rec.Body, tc.bare)
				}
				wantTurns(t, run, tc.ran)
			})
		})
	}
}

type forkStore struct {
	ConversationStore
	err error
}

func (f forkStore) ForkBranch(context.Context, string, int, string, string) (int, error) {
	return 1, f.err
}

// A turn lost is worse than an extra answer: only a run the server saw start refuses the page's.
// The stored conversation says "not due" when a record landed after the last decline.
func TestABareRunTheServerCannotVouchForGoes(t *testing.T) {
	for name, before := range map[string]func(*testing.T, *Server, *answeredRunner){
		"no answer is known, as after a restart": func(*testing.T, *Server, *answeredRunner) {},
		"the server found nothing due": func(t *testing.T, s *Server, run *answeredRunner) {
			run.due.Store(false)
			answerHere(t, s)
			time.Sleep(pageGoesFirst)
			synctest.Wait()
			if len(run.ran()) != 0 || run.checks.Load() != 1 {
				t.Fatalf("%d runs after %d checks, want none after one", len(run.ran()), run.checks.Load())
			}
		},
		"a new answer came after a run": func(t *testing.T, s *Server, run *answeredRunner) {
			answerHere(t, s)
			postRunAs(t.Context(), s, localIdentityID, bareRun)
			run.forget()
			answerHere(t, s)
		},
	} {
		t.Run(name, func(t *testing.T) {
			onAnswered(t, ServerConfig{}, func(t *testing.T, s *Server, run *answeredRunner) {
				before(t, s, run)
				run.due.Store(true)
				if rec := postRunAs(t.Context(), s, localIdentityID, bareRun); rec.Code != http.StatusOK {
					t.Fatalf("run = %d %s, want it to go", rec.Code, rec.Body)
				}
				wantTurns(t, run, 1)
			})
		})
	}
}

func TestTheServerStopsBeforeThePagesTimeIsOver(t *testing.T) {
	onAnswered(t, ServerConfig{}, func(t *testing.T, s *Server, run *answeredRunner) {
		answerHere(t, s)
		start := time.Now()
		s.BeginShutdown()
		s.WaitBackground()
		if took := time.Since(start); took != 0 {
			t.Fatalf("the shutdown waited %s", took)
		}
		wantTurns(t, run, 0)
	})
}

// Another person's request reaches neither the conversation nor what is known of it.
func TestAStrangersRunTakesNobodysPlace(t *testing.T) {
	const stranger = "43434343-4343-4343-4343-434343434343"
	onAnswered(t, ServerConfig{}, func(t *testing.T, s *Server, run *answeredRunner) {
		s.conv = ownedOnly{s.conv}
		answerHere(t, s)
		if rec := postRunAs(t.Context(), s, stranger, bareRun); rec.Code != http.StatusNotFound {
			t.Fatalf("run = %d, want 404", rec.Code)
		}
		if s.lastAnswer(identityctx.WithIdentityID(t.Context(), stranger), answeredConv) != nil {
			t.Fatal("another identity reads the answer")
		}
		wantTurns(t, run, 1)
	})
}

// A scheduled message under review goes out at its own time, but Aura still owes the reply.
func TestAReviewedDraftIsRepliedToWithNoPage(t *testing.T) {
	for name, tc := range map[string]struct {
		outcome runner.ResolveOutcome
		turns   int
	}{
		"its last card":       {runner.OutcomeContinue, 1},
		"another card waits":  {runner.OutcomePending, 0},
		"a worker's own card": {runner.OutcomeApproved, 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				run := &draftRunner{answeredRunner: newAnsweredRunner(), outcome: tc.outcome}
				s := answerServer(run, ServerConfig{})
				defer stopServer(s)
				req := httptest.NewRequest(http.MethodPost, "/api/message-drafts/"+answeredToken+"/resolve", strings.NewReader(`{"action":"send"}`))
				rec := httptest.NewRecorder()
				s.Mux().ServeHTTP(rec, req.WithContext(identityctx.WithIdentityID(t.Context(), localIdentityID)))
				if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), answeredConv) {
					t.Fatalf("review = %d %s", rec.Code, rec.Body)
				}
				wantTurns(t, run.answeredRunner, tc.turns)
			})
		})
	}
}

type draftRunner struct {
	*answeredRunner
	outcome runner.ResolveOutcome
}

func (r *draftRunner) ListMessageDrafts(context.Context, string) ([]messagedrafts.Draft, error) {
	return nil, errors.New("not read here")
}

func (r *draftRunner) ResolveMessageDraft(context.Context, string, string, json.RawMessage) (runner.MessageDraftResolution, error) {
	return runner.MessageDraftResolution{
		ConversationID: answeredConv, Status: messagedrafts.StatusApproved,
		Directive: runner.ResolveDirective{Outcome: r.outcome},
	}, nil
}
