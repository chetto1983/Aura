//go:build db_integration

// Acceptance 8 of spec 2026-10-27: conversation branches end to end over HTTP. Real Postgres,
// the real Runner and a scripted model, through NewServer(...).Mux(): a run, an edit, and a run
// that names the first answer as aura.parent_seq. Every request the model receives holds its
// own path, each stream reports the seqs it started from and ended on, and the history
// snapshot returns the tree. Run via:
//
//	go test -tags db_integration -race ./internal/agui -run TestBranchHTTP -count=1
package agui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func answerWith(id, text string) agenttest.FakeTurn {
	return agenttest.ToolCallTurn(agenttest.MakeToolCall(id, "text_response", `{"text":"`+text+`"}`))
}

// branchTurns is the user and assistant text of one model request, without the system head
// and the per-round envelope the agent appends after the user message.
func branchTurns(req llm.Request) string {
	var out []string
	for _, m := range req.Messages {
		if m.Role != llm.RoleUser && m.Role != llm.RoleAssistant {
			continue
		}
		if m.Role == llm.RoleUser && strings.HasPrefix(m.Content, "<") {
			continue
		}
		out = append(out, m.Content)
	}
	return strings.Join(out, " | ")
}

// streamSeqs posts body to path and returns the seqs the stream reported.
func streamSeqs(t *testing.T, srv *httptest.Server, path, body string) string {
	t.Helper()
	resp, err := http.Post(srv.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST %s = %d (%v): %s", path, resp.StatusCode, err, raw)
	}
	_, data := sseFrames(t, string(raw))
	if strings.Contains(data, "RUN_ERROR") {
		t.Fatalf("POST %s failed: %s", path, data)
	}
	var seqs []string
	for _, key := range []string{"head_seq", "leaf_seq"} {
		for seq := 1; seq < 20; seq++ {
			if strings.Contains(data, fmt.Sprintf(`"path":"/%s","value":%d}`, key, seq)) {
				seqs = append(seqs, fmt.Sprintf("%s=%d", key, seq))
			}
		}
	}
	return strings.Join(seqs, " ")
}

// branchStack is a conversation of the owner's behind the real routes, and the model they reach.
type branchStack struct {
	t      *testing.T
	store  *conversations.Store
	srv    *httptest.Server
	client *agenttest.FakeClient
	tid    string
	owner  string
}

func newBranchStack(t *testing.T, answers ...agenttest.FakeTurn) *branchStack {
	t.Helper()
	pool := migratedPool(t)
	store := conversations.New(pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
	return branchStackOn(t, pool, store, seedConversation(t, store, pool, nil), localIdentityID, answers...)
}

// newMainStack is a branchStack on the main chat of a person of its own.
func newMainStack(t *testing.T, answers ...agenttest.FakeTurn) *branchStack {
	t.Helper()
	pool := migratedPool(t)
	owner := uuid.NewString()
	if _, err := pool.Exec(ownerCtx(), "INSERT INTO aura.identities (id, name, kind) VALUES ($1, $2, 'user')", owner, "main-"+owner); err != nil {
		t.Fatal(err)
	}
	store := conversations.New(pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
	main, err := store.EnsureMain(identityctx.WithIdentityID(t.Context(), owner), owner)
	if err != nil {
		t.Fatal(err)
	}
	return branchStackOn(t, pool, store, main.ID, owner, answers...)
}

func branchStackOn(t *testing.T, pool *pgxpool.Pool, store *conversations.Store, tid, owner string, answers ...agenttest.FakeTurn) *branchStack {
	t.Helper()
	client := agenttest.NewFakeClient(answers...)
	reg := tools.NewRegistry()
	reg.Register(tools.TextResponse{})
	pauses := askuser.New(pool)
	run := runner.New(runner.Deps{
		Conv:            store,
		Pause:           pauses,
		ApprovalExpiry:  pauses,
		Identity:        steerE2EIdentityStore{},
		CacheMetrics:    steerE2ECacheMetricStore{},
		ToolInvocations: steerE2EToolInvocationStore{},
		Client:          agenttest.TitleClient{Main: client, Title: agenttest.NewFakeClient(agenttest.TextChunks("stop", "Branches"))},
		Registry:        reg,
		LLM:             llm.Config{Model: "test-model", ContextWindow: 1000000, MaxOutputTokens: 32768},
		TitleTimeout:    2 * time.Second,
		StopTimeout:     2 * time.Second,
	})
	// RequireAuth puts the owner on every request in production; the runner's own store
	// reads are scoped by it.
	server := NewServer(run, store, ServerConfig{})
	server.SetApprovalStore(pauses)
	mux := server.Mux()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r.WithContext(identityctx.WithIdentityID(r.Context(), owner)))
	}))
	t.Cleanup(srv.Close)
	return &branchStack{t: t, store: store, srv: srv, client: client, tid: tid, owner: owner}
}

// send posts a message from the turn parentSeq, or from none when it is 0, and wants its seqs back.
func (b *branchStack) send(text string, parentSeq int, want string) {
	b.t.Helper()
	aura := ""
	if parentSeq > 0 {
		aura = fmt.Sprintf(`,"aura":{"parent_seq":%d}`, parentSeq)
	}
	body := `{"threadId":"` + b.tid + `","messages":[{"id":"m","role":"user","content":"` + text + `"}]` + aura + `}`
	if got := streamSeqs(b.t, b.srv, "/agent/run", body); got != want {
		b.t.Errorf("the run of %s from turn %d reported %q, want %q", text, parentSeq, got, want)
	}
}

// edit posts a user turn's rewrite, or with no text the regenerate of an answer.
func (b *branchStack) edit(seq int, text, want string) {
	b.t.Helper()
	role := "user"
	if text == "" {
		role = "assistant"
	}
	body := fmt.Sprintf(`{"diverge_seq":%d,"role":%q,"content":%q}`, seq, role, text)
	if got := streamSeqs(b.t, b.srv, "/api/conversations/"+b.tid+"/edit", body); got != want {
		b.t.Errorf("the edit of turn %d reported %q, want %q", seq, got, want)
	}
}

// record writes a scheduled run's result, as the scheduler does (cmd/aura's conversationRecorder).
func (b *branchStack) record(text string) {
	b.t.Helper()
	ctx := identityctx.WithIdentityID(b.t.Context(), b.owner)
	if err := b.store.AppendTurn(ctx, conversations.AppendTurnParams{
		ConversationID: b.tid, Role: llm.RoleAssistant, Content: text, DeliveryKey: "run:" + text,
	}); err != nil {
		b.t.Fatal(err)
	}
}

func (b *branchStack) wantRequests(want ...string) {
	b.t.Helper()
	if len(b.client.Requests) != len(want) {
		b.t.Fatalf("the model received %d requests, want %d", len(b.client.Requests), len(want))
	}
	for i, w := range want {
		if got := branchTurns(b.client.Requests[i]); got != w {
			b.t.Errorf("request %d = %q, want %q", i, got, w)
		}
	}
}

// wantTree reads the history snapshot: each message, the one it hangs from, and its text.
func (b *branchStack) wantTree(want ...string) {
	t := b.t
	t.Helper()
	resp, err := http.Get(b.srv.URL + "/threads/" + b.tid + "/messages")
	if err != nil {
		t.Fatalf("GET messages: %v", err)
	}
	defer resp.Body.Close()
	var snapshot struct {
		Messages []struct {
			ID       string  `json:"id"`
			ParentID *string `json:"parentId"`
			Content  string  `json:"content"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&snapshot); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	var tree []string
	for _, m := range snapshot.Messages {
		parent := "root"
		if m.ParentID != nil {
			parent = *m.ParentID
		}
		tree = append(tree, m.ID+"<"+parent+":"+m.Content)
	}
	if strings.Join(tree, "\n") != strings.Join(want, "\n") {
		t.Fatalf("snapshot tree:\n%s\nwant:\n%s", strings.Join(tree, "\n"), strings.Join(want, "\n"))
	}
}

func TestBranchHTTP_EveryRunHoldsItsOwnPathAndTheSnapshotIsTheTree(t *testing.T) {
	b := newBranchStack(t, answerWith("c1", "A1"), answerWith("c2", "A1 edited"), answerWith("c3", "A3"))
	b.send("U1", 0, "head_seq=1 leaf_seq=2")
	b.edit(1, "U1 edited", "head_seq=3 leaf_seq=4")
	b.send("U3", 2, "head_seq=5 leaf_seq=6")

	b.wantRequests("U1", "U1 edited", "U1 | A1 | U3")
	b.wantTree(
		"msg-1<root:U1", "msg-2<msg-1:A1",
		"msg-3<root:U1 edited", "msg-4<msg-3:A1 edited",
		"msg-5<msg-2:U3", "msg-6<msg-5:A3",
	)
}

// A scheduled run writes its result while the person types: their screen still ends at the answer
// before it. The message goes on from the result, which the model reads and no branch hides.
func TestBranchHTTP_AMessageContinuesTheResultItsScreenDidNotShow(t *testing.T) {
	b := newBranchStack(t, answerWith("c1", "A1"), answerWith("c2", "A2"), answerWith("c3", "A3"))
	b.send("U1", 0, "head_seq=1 leaf_seq=2")
	b.record("R3")
	b.send("U2", 2, "head_seq=4 leaf_seq=5")
	b.record("R6")
	b.record("R7")
	b.send("U3", 5, "head_seq=8 leaf_seq=9")

	b.wantRequests("U1", "U1 | A1 | R3 | U2", "U1 | A1 | R3 | U2 | A2 | R6 | R7 | U3")
	b.wantTree(
		"msg-1<root:U1", "msg-2<msg-1:A1", "msg-3<msg-2:R3", "msg-4<msg-3:U2", "msg-5<msg-4:A2",
		"msg-6<msg-5:R6", "msg-7<msg-6:R7", "msg-8<msg-7:U3", "msg-9<msg-8:A3",
	)
}

// A branch is still a branch: only a result ahead of the message, on the message's own line, is
// stepped over.
func TestBranchHTTP_AResultMovesNoOtherBranch(t *testing.T) {
	b := newBranchStack(t, answerWith("c1", "A1"), answerWith("c2", "A1 again"), answerWith("c3", "A1 edited"),
		answerWith("c4", "A4"), answerWith("c5", "A5"), answerWith("c6", "A6"))
	b.send("U1", 0, "head_seq=1 leaf_seq=2")
	b.record("R3")
	// Written while the person was regenerating the answer, then while they were editing the question.
	b.edit(2, "", "head_seq=4 leaf_seq=5")
	b.record("R6")
	b.edit(1, "U1 edited", "head_seq=7 leaf_seq=8")
	b.record("R9")
	// Back to the regenerated answer, whose own result has not shown; the last one is on another branch.
	b.send("U4", 5, "head_seq=10 leaf_seq=11")
	// A message from the person's own turn is beside its answers, and one from a turn already
	// continued is beside what continued it.
	b.send("U5", 1, "head_seq=12 leaf_seq=13")
	b.send("U6", 5, "head_seq=14 leaf_seq=15")

	b.wantRequests("U1", "U1", "U1 edited", "U1 | A1 again | R6 | U4",
		"U1 | [no answer was produced for the message above] | U5", "U1 | A1 again | R6 | U6")
	b.wantTree(
		"msg-1<root:U1", "msg-2<msg-1:A1", "msg-3<msg-2:R3",
		"msg-5<msg-1:A1 again", "msg-6<msg-5:R6",
		"msg-7<root:U1 edited", "msg-8<msg-7:A1 edited", "msg-9<msg-8:R9",
		"msg-10<msg-6:U4", "msg-11<msg-10:A4",
		"msg-12<msg-1:U5", "msg-13<msg-12:A5",
		"msg-14<msg-6:U6", "msg-15<msg-14:A6",
	)
}
