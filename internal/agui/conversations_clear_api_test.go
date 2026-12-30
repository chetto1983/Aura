package agui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/runner"
)

// clearingRunner is a conversation that can be cleared.
type clearingRunner struct {
	*answeredRunner
	err    error
	clears int
}

func (r *clearingRunner) ClearConversation(ctx context.Context, conv string) (int, error) {
	if !r.locked.Load() || conv != answeredConv {
		return 0, errors.New("cleared without the lock, or another conversation")
	}
	if r.err != nil {
		return 0, r.err
	}
	r.clears++
	return 7, nil
}

func TestClearAnswersWhereItStandsOrWhyNot(t *testing.T) {
	for name, tc := range map[string]struct {
		arrange func(*Server, *clearingRunner) (undo func())
		conv    string
		code    int
		body    string
	}{
		"cleared": {code: http.StatusOK, body: `{"cleared_seq":7}`},
		"a run goes on": {arrange: func(_ *Server, run *clearingRunner) func() {
			run.locked.Store(true)
			return func() { run.locked.Store(false) }
		}, code: http.StatusConflict, body: "conversation busy"},
		"an answered card is about to go on": {arrange: func(s *Server, _ *clearingRunner) func() {
			s.continueAnswered(t.Context(), answeredConv, pageGoesFirst)
			return nil
		}, code: http.StatusConflict, body: "conversation busy"},
		"the person stopped it there": {arrange: func(s *Server, _ *clearingRunner) func() {
			s.stopsHere(t.Context(), answeredConv)
			return nil
		}, code: http.StatusOK, body: `{"cleared_seq":7}`},
		"a card waits": {arrange: func(_ *Server, run *clearingRunner) func() {
			run.err = runner.ErrCardWaiting
			return nil
		}, code: http.StatusLocked, body: "waits for an answer"},
		"an approved call has to run": {arrange: func(_ *Server, run *clearingRunner) func() {
			run.err = runner.ErrThreadBusy
			return nil
		}, code: http.StatusConflict, body: "conversation busy"},
		"the store fails":            {arrange: func(_ *Server, run *clearingRunner) func() { run.err = errDSNLeak; return nil }, code: http.StatusInternalServerError},
		"another person's or no one": {conv: goodID, code: http.StatusNotFound, body: "not found"},
		"not an id":                  {conv: "x", code: http.StatusNotFound, body: "not found"},
	} {
		t.Run(name, func(t *testing.T) {
			run := &clearingRunner{answeredRunner: newAnsweredRunner()}
			s := answerServer(run, ServerConfig{RunMaxLive: 1})
			defer stopServer(s)
			if tc.arrange != nil {
				if undo := tc.arrange(s, run); undo != nil {
					defer undo()
				}
			}
			conv := tc.conv
			if conv == "" {
				conv = answeredConv
			}
			srv := httptest.NewServer(s.Mux())
			defer srv.Close()
			code, body := doCompactionReq(t, srv, http.MethodPost, "/api/conversations/"+conv+"/clear")
			if code != tc.code || !strings.Contains(body, tc.body) {
				t.Errorf("clear = %d %s, want %d %s", code, body, tc.code, tc.body)
			}
			if want := tc.code == http.StatusOK; (run.clears == 1) != want {
				t.Errorf("%d clears", run.clears)
			}
		})
	}
}

func TestClearIsUnavailableOnARunnerWithoutIt(t *testing.T) {
	srv := newTestServer(t, &scriptedRunner{}, knownConv())
	if code, _ := doCompactionReq(t, srv, http.MethodPost, "/api/conversations/"+goodID+"/clear"); code != http.StatusServiceUnavailable {
		t.Errorf("clear = %d, want 503", code)
	}
}
