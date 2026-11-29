package agui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/conversations"
)

type guardedScriptedRunner struct {
	scriptedRunner
	busy bool
}

func (g *guardedScriptedRunner) TryLockThread(_ context.Context, _ string) (func(), bool) {
	if g.busy {
		return nil, false
	}
	g.busy = true
	return func() { g.busy = false }, true
}

func TestServerMetricsCompatibilityExcludesOTelAgentCatalog(t *testing.T) {
	srv := newTestServerCfg(t, nil, nil, ServerConfig{})
	resp, err := http.Get(srv.URL + "/metrics")
	if err != nil {
		t.Fatalf("GET /metrics: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", resp.StatusCode, raw)
	}
	body := string(raw)
	if !strings.Contains(body, "aura_agui_sse_dropped_total") {
		t.Fatalf("/metrics missing legacy compatibility counters: %s", body)
	}
	if strings.Contains(body, "aura_agent_tool_dispatch_total") {
		t.Fatalf("public compatibility route exposed OTel-owned agent metric: %s", body)
	}
}

func TestServer_RunBusyThread409(t *testing.T) {
	const tid = "12121212-1212-1212-1212-121212121212"
	srv := newTestServer(t,
		&guardedScriptedRunner{busy: true},
		&fakeConvStore{known: map[string]bool{tid: true}})

	resp := postRun(t, srv, runPayload(tid))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 409: %s", resp.StatusCode, raw)
	}
}

// TestBranchEdit_BusyThread409DoesNotFork proves an edit on an already-running thread is
// rejected 409 by the same per-thread lock as a normal turn, and that the fork waits for
// the lock: a refused edit leaves no orphan turn behind (spec 2026-10-27, D10).
func TestBranchEdit_BusyThread409DoesNotFork(t *testing.T) {
	const tid = "13131313-1313-1313-1313-131313131313"
	store := &fakeConvStore{known: map[string]bool{tid: true}}
	srv := newTestServer(t, &guardedScriptedRunner{busy: true}, store)

	resp, err := http.Post(srv.URL+"/api/conversations/"+tid+"/edit", "application/json",
		strings.NewReader(`{"diverge_seq":3,"content":"edited"}`))
	if err != nil {
		t.Fatalf("POST edit: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("edit on a busy thread status = %d, want 409: %s", resp.StatusCode, raw)
	}
	if n := store.forks.Load(); n != 0 {
		t.Fatalf("a busy thread was forked %d time(s), want none", n)
	}
}

// TestBranchEdit_LockAcquiredForksAndReRuns proves the edit takes the lock, forks, drives
// TurnBranch over the fork and streams the turn (the happy lock path).
func TestBranchEdit_LockAcquiredForksAndReRuns(t *testing.T) {
	const tid = "14141414-1414-1414-1414-141414141414"
	run := &guardedScriptedRunner{}
	run.events = textTurn("branch reply")
	store := &fakeConvStore{known: map[string]bool{tid: true}, forkLeaf: 5}
	srv := newTestServer(t, run, store)

	resp, err := http.Post(srv.URL+"/api/conversations/"+tid+"/edit", "application/json",
		strings.NewReader(`{"diverge_seq":3,"content":"edited"}`))
	if err != nil {
		t.Fatalf("POST edit: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("edit status = %d, want 200: %s", resp.StatusCode, raw)
	}
	if store.forks.Load() != 1 || run.gotBranchLeaf != 5 {
		t.Errorf("forks = %d, TurnBranch leaf = %d; want one fork re-run at 5", store.forks.Load(), run.gotBranchLeaf)
	}
	if !strings.Contains(string(raw), "branch reply") {
		t.Errorf("edit SSE body missing the re-run reply: %s", raw)
	}
}

// TestBranchEdit_UnknownThread404 proves the edit resolves the thread first: an unknown
// conversation → 404 before any lock, fork or run.
func TestBranchEdit_UnknownThread404(t *testing.T) {
	const tid = "15151515-1515-1515-1515-151515151515"
	store := &fakeConvStore{known: map[string]bool{}}
	srv := newTestServer(t, &guardedScriptedRunner{}, store)
	resp, err := http.Post(srv.URL+"/api/conversations/"+tid+"/edit", "application/json",
		strings.NewReader(`{"diverge_seq":3,"content":"edited"}`))
	if err != nil {
		t.Fatalf("POST edit: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || store.forks.Load() != 0 {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("edit unknown thread status = %d (forks %d), want 404 and none: %s", resp.StatusCode, store.forks.Load(), raw)
	}
}

// closingRunner records the forks the store had made when the edit closed the parked turn.
type closingRunner struct {
	guardedScriptedRunner
	store         *fakeConvStore
	closeErr      error
	closed        int
	divergeSeq    int
	forksAtClose  int32
	lockedAtClose bool
}

func (c *closingRunner) CloseParkedTurnForEdit(_ context.Context, _ string, divergeSeq int) error {
	c.closed++
	c.divergeSeq = divergeSeq
	c.forksAtClose, c.lockedAtClose = c.store.forks.Load(), c.busy
	return c.closeErr
}

func postEdit(t *testing.T, srvURL, tid string) (*http.Response, string) {
	t.Helper()
	resp, err := http.Post(srvURL+"/api/conversations/"+tid+"/edit", "application/json",
		strings.NewReader(`{"diverge_seq":3,"content":"edited"}`))
	if err != nil {
		t.Fatalf("POST edit: %v", err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	raw, _ := io.ReadAll(resp.Body)
	return resp, string(raw)
}

// An edit is a new message: under the thread lock it closes the parked turn before it forks, so
// the closing answers land on the parked turn's chain, not under the fork (2026-11-29).
func TestBranchEdit_ClosesTheParkedTurnBeforeTheFork(t *testing.T) {
	const tid = "16161616-1616-1616-1616-161616161616"
	store := &fakeConvStore{known: map[string]bool{tid: true}, forkLeaf: 5}
	run := &closingRunner{store: store}
	run.events = textTurn("branch reply")
	srv := newTestServer(t, run, store)

	if resp, raw := postEdit(t, srv.URL, tid); resp.StatusCode != http.StatusOK {
		t.Fatalf("edit status = %d, want 200: %s", resp.StatusCode, raw)
	}
	if run.closed != 1 || run.forksAtClose != 0 || !run.lockedAtClose || store.forks.Load() != 1 {
		t.Fatalf("closed %d (forks then %d, locked %v), forks %d; want one close under the lock before the one fork",
			run.closed, run.forksAtClose, run.lockedAtClose, store.forks.Load())
	}
	if run.divergeSeq != 3 {
		t.Fatalf("closed for diverge seq %d, want the edited turn 3, which the close checks first", run.divergeSeq)
	}
}

// A diverge turn the conversation does not have is a 404 from the close, before any fork: the
// runner checks the turn before it closes a card (T6-R1).
func TestBranchEdit_AnUnknownTurnIs404AndForksNothing(t *testing.T) {
	const tid = "18181818-1818-1818-1818-181818181818"
	store := &fakeConvStore{known: map[string]bool{tid: true}, forkLeaf: 5}
	run := &closingRunner{store: store, closeErr: fmt.Errorf("edit: %w", conversations.ErrTurnNotFound)}
	srv := newTestServer(t, run, store)

	if resp, raw := postEdit(t, srv.URL, tid); resp.StatusCode != http.StatusNotFound || store.forks.Load() != 0 {
		t.Fatalf("edit status = %d, forks %d; want 404 and no fork: %s", resp.StatusCode, store.forks.Load(), raw)
	}
}

func TestBranchEdit_AFailedCloseDoesNotFork(t *testing.T) {
	const tid = "17171717-1717-1717-1717-171717171717"
	store := &fakeConvStore{known: map[string]bool{tid: true}, forkLeaf: 5}
	run := &closingRunner{store: store, closeErr: errors.New("records unavailable")}
	srv := newTestServer(t, run, store)

	if resp, raw := postEdit(t, srv.URL, tid); resp.StatusCode != http.StatusInternalServerError || store.forks.Load() != 0 {
		t.Fatalf("edit status = %d, forks %d; want 500 and no fork: %s", resp.StatusCode, store.forks.Load(), raw)
	}
}
