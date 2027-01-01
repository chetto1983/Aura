//go:build db_integration

// A parked call end to end over HTTP: real Postgres stores, the real Runner with the record store
// wired (so its agents park, AD-M5) and a scripted model, through NewServer(...).Mux(). The cards
// are resolved from the approvals API and from the AG-UI resume, inline and detached. Run via:
//
//	go test -tags db_integration -race ./internal/agui -run 'TestResolveViaApprovalsAPI|TestAGUIResumeAccept|TestPartialAGUIResume|TestRunCancelDuringAnApprovedCall' -count=1
package agui

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/chetto1983/aura/internal/toolinvocations"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// parkedSkill is the Destructive skill_manage the gateway asks the operator about. Every Execute
// is logged; with hold set, the first one signals started and waits for its context to end. spec
// makes it another tool.
type parkedSkill struct {
	spec    *tools.Spec
	mu      sync.Mutex
	ran     []string
	hold    bool
	started chan struct{}
}

func (p *parkedSkill) Spec() tools.Spec {
	if p.spec != nil {
		return *p.spec
	}
	return tools.Spec{
		Name: "skill_manage", Summary: "skill_manage", Description: "skill_manage",
		Parameters: json.RawMessage(`{"type":"object"}`), Mutating: true,
		OperationScope: tools.OperationScopeAgent, OperationNormalizer: tools.OperationNormalizerCanonical,
		ReplayPolicy: tools.ReplayToolResult,
	}
}

func (p *parkedSkill) Execute(ctx context.Context, raw json.RawMessage) (tools.ToolResult, error) {
	p.mu.Lock()
	p.ran = append(p.ran, string(raw))
	first := len(p.ran) == 1
	p.mu.Unlock()
	if p.hold && first {
		close(p.started)
		<-ctx.Done()
		return tools.ToolResult{}, ctx.Err()
	}
	return tools.ToolResult{Preview: "deleted"}, nil
}

func (p *parkedSkill) runs() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.ran...)
}

// ranOnly reports whether the skill ran exactly once, on want. The record stores the arguments as
// jsonb, which normalizes their spacing and key order, so they compare as JSON.
func (p *parkedSkill) ranOnly(want string) bool {
	runs := p.runs()
	var got, wanted map[string]any
	return len(runs) == 1 && json.Unmarshal([]byte(runs[0]), &got) == nil &&
		json.Unmarshal([]byte(want), &wanted) == nil && reflect.DeepEqual(got, wanted)
}

// oldSend parks its call as an older version of Aura parked a WhatsApp send: a draft behind its
// review, which outlives the upgrade.
type oldSend struct {
	parkedSkill
	t    *testing.T
	pool *pgxpool.Pool
}

func (o *oldSend) Spec() tools.Spec {
	return tools.Spec{
		Name: "whatsapp__send_message", Summary: "send", Description: "send",
		Parameters: json.RawMessage(`{"type":"object"}`), Mutating: true,
	}
}

func (o *oldSend) HostReview(_ context.Context, conv, call string, _ json.RawMessage) (*tools.ErrAwaitingUserInput, bool) {
	id := pgtest.OldImmediateDraft(o.t, o.pool, localIdentityID, conv, call)
	return &tools.ErrAwaitingUserInput{
		Question: "Review this message before sending", Kind: tools.KindApproval, ToolCallID: call,
		ResumeContext: json.RawMessage(`{"type":"message_draft","draft_id":"` + id + `"}`),
	}, true
}

const (
	deleteFirst  = `{"action":"delete","name":"first-skill"}`
	deleteSecond = `{"action":"delete","name":"second-skill"}`
)

// parkedHTTP is a conversation on the cockpit's stack whose first model round calls skill_manage.
type parkedHTTP struct {
	t       *testing.T
	pool    *pgxpool.Pool
	records *toolapprovals.Store
	queue   *steer.PostgresStore
	client  *agenttest.FakeClient
	skill   *parkedSkill
	server  *Server
	srv     *httptest.Server
	convID  string
}

func newParkedHTTP(t *testing.T, detach bool, skill *parkedSkill, rounds ...agenttest.FakeTurn) *parkedHTTP {
	t.Helper()
	return newParkedHTTPWith(t, detach, skill, nil, rounds...)
}

// newParkedHTTPWith is newParkedHTTP for an agent that has other tools too.
func newParkedHTTPWith(t *testing.T, detach bool, skill *parkedSkill, more []tools.Tool, rounds ...agenttest.FakeTurn) *parkedHTTP {
	t.Helper()
	pool := migratedPool(t)
	conv := conversations.New(pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
	pauses := askuser.New(pool)
	records := toolapprovals.NewStore(pool)
	committer := runner.NewPoolResumeCommitter(pool, conv, pauses)
	committer.SetToolApprovals(records)
	ledger := toolinvocations.New(pool)
	queue := steer.NewPostgresStore(pool, steer.Config{Max: 8, MaxBytes: 16384, SteerTTL: time.Hour})
	reg := tools.NewRegistry()
	reg.Register(tools.TextResponse{})
	reg.Register(tools.AskUser{})
	reg.Register(skill)
	reg.Register(&oldSend{t: t, pool: pool})
	for _, tool := range more {
		reg.Register(tool)
	}
	client := agenttest.NewFakeClient(rounds...)
	// As serve wires them: without the registry the gateway asks for no operation.
	operations := idempotency.New(pool, idempotency.Config{})
	gate := gateway.New(config.ProfileSingleUserHardened, ledger)
	gate.SetOperationRegistry(operations)
	run := runner.New(runner.Deps{
		Conv: conv, Pause: pauses, ApprovalExpiry: pauses,
		Identity: steerE2EIdentityStore{}, CacheMetrics: steerE2ECacheMetricStore{}, ToolInvocations: ledger,
		Gateway:         gate,
		MessageDrafts:   messagedrafts.NewStore(pool),
		ResumeCommitter: committer, ToolApprovals: records, Paths: conv,
		Steer: queue, SteerHold: runner.SteerHolderOrNil(queue),
		Client:       agenttest.TitleClient{Main: client, Title: agenttest.NewFakeClient(agenttest.TextChunks("stop", "Parked"))},
		Registry:     reg,
		LLM:          llm.Config{Model: "test-model", ContextWindow: 1000000, MaxOutputTokens: 32768},
		TitleTimeout: 2 * time.Second, StopTimeout: 2 * time.Second,
	})
	s := NewServer(run, conv, ServerConfig{})
	s.SetOperationRegistry(operations)
	s.SetApprovalStore(pauses)
	s.SetToolApprovalCalls(records)
	s.SetPolicyTools(reg)
	if detach {
		registry := NewRunRegistry(ServerConfig{})
		t.Cleanup(registry.Close)
		s.SetRunRegistry(registry)
		t.Cleanup(func() {
			s.BeginShutdown()
			s.WaitBackground()
		})
	}
	mux := s.Mux()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r.WithContext(identityctx.WithIdentityID(r.Context(), localIdentityID)))
	}))
	t.Cleanup(srv.Close)
	convID := seedConversation(t, conv, pool, nil)
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM aura.steer_queue WHERE conversation_id=$1`, convID); err != nil {
			t.Errorf("clean up steers: %v", err)
		}
	})
	return &parkedHTTP{t: t, pool: pool, records: records, queue: queue, client: client, skill: skill, server: s, srv: srv, convID: convID}
}

// send posts as the cockpit does, with a key of its own for each mutation.
func (h *parkedHTTP) send(path, body string) *http.Response {
	h.t.Helper()
	req, err := http.NewRequest(http.MethodPost, h.srv.URL+path, strings.NewReader(body))
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", uuid.NewString())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatalf("POST %s: %v", path, err)
	}
	return resp
}

func (h *parkedHTTP) post(path, body string) (int, string) {
	h.t.Helper()
	resp := h.send(path, body)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatalf("read %s: %v", path, err)
	}
	return resp.StatusCode, string(raw)
}

// run posts /agent/run and fails on anything but a stream that ended without a RUN_ERROR.
func (h *parkedHTTP) run(body string) string {
	h.t.Helper()
	code, raw := h.post("/agent/run", body)
	if code != http.StatusOK || strings.Contains(raw, "RUN_ERROR") {
		h.t.Fatalf("POST /agent/run = %d: %s", code, raw)
	}
	return raw
}

func (h *parkedHTTP) userRun(text string) string {
	return `{"threadId":"` + h.convID + `","messages":[{"id":"m","role":"user","content":"` + text + `"}]}`
}

func (h *parkedHTTP) continueRun() string { return `{"threadId":"` + h.convID + `","messages":[]}` }

func (h *parkedHTTP) resumeRun(callIDs ...string) string {
	cards := h.cards()
	entries := make([]string, len(callIDs))
	for i, id := range callIDs {
		entries[i] = `{"interruptId":"` + id + `","status":"resolved","payload":"` + h.firstOption(cards[id]) + `"}`
	}
	return `{"threadId":"` + h.convID + `","messages":[],"resume":[` + strings.Join(entries, ",") + `]}`
}

// cards is the approvals API's queue for this conversation, by parked call id.
func (h *parkedHTTP) cards() map[string]string {
	h.t.Helper()
	resp, err := http.Get(h.srv.URL + "/api/approvals")
	if err != nil {
		h.t.Fatalf("GET /api/approvals: %v", err)
	}
	defer resp.Body.Close()
	var items []struct {
		Token          string `json:"token"`
		ConversationID string `json:"conversation_id"`
		ToolCallID     string `json:"tool_call_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		h.t.Fatalf("decode approvals: %v", err)
	}
	out := map[string]string{}
	for _, item := range items {
		if item.ConversationID == h.convID {
			out[item.ToolCallID] = item.Token
		}
	}
	return out
}

// resolve answers a card as the cockpit does: an accept sends its first stored option, which the
// resolve route requires of a parked call (T12-C4).
func (h *parkedHTTP) resolve(token, action string) (int, string) {
	content := "yes"
	if action == askuser.ActionAccept {
		content = h.firstOption(token)
	}
	return h.post("/api/approvals/"+token+"/resolve", `{"action":"`+action+`","content":"`+content+`"}`)
}

// firstOption is the value of the card's first option, "" once it left the queue.
func (h *parkedHTTP) firstOption(token string) string {
	h.t.Helper()
	resp, err := http.Get(h.srv.URL + "/api/approvals")
	if err != nil {
		h.t.Fatalf("GET /api/approvals: %v", err)
	}
	defer resp.Body.Close()
	var items []struct {
		Token   string `json:"token"`
		Options []struct {
			Value string `json:"value"`
		} `json:"options"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		h.t.Fatalf("decode approvals: %v", err)
	}
	for _, item := range items {
		if item.Token == token && len(item.Options) > 0 {
			return item.Options[0].Value
		}
	}
	return ""
}

// statuses maps each record of the conversation, open or closed, by call id.
func (h *parkedHTTP) statuses(seq int) map[string]toolapprovals.Status {
	h.t.Helper()
	records, err := h.records.Decided(ownerCtx(), localIdentityID, h.convID, seq)
	if err != nil {
		h.t.Fatalf("read records: %v", err)
	}
	out := map[string]toolapprovals.Status{}
	for _, rec := range records {
		out[rec.ToolCallID] = rec.Status
	}
	return out
}

// parkedSeq is the assistant turn the park round committed, read from its records.
func (h *parkedHTTP) parkedSeq() int {
	h.t.Helper()
	open, err := h.records.Open(ownerCtx(), localIdentityID, h.convID)
	if err != nil || len(open) == 0 {
		h.t.Fatalf("open records = %+v, %v; want the parked calls", open, err)
	}
	return open[0].AssistantSeq
}

// toolMessages counts the tool messages of req that answer id.
func toolMessages(req llm.Request, id string) []string {
	var out []string
	for _, m := range req.Messages {
		if m.Role == llm.RoleTool && m.ToolCallID == id {
			out = append(out, m.Content)
		}
	}
	return out
}

func gatedRound(calls ...llm.ToolCall) agenttest.FakeTurn { return agenttest.ToolCallTurn(calls...) }

func TestResolveViaApprovalsAPIThenContinue(t *testing.T) {
	h := newParkedHTTP(t, false, &parkedSkill{},
		gatedRound(agenttest.MakeToolCall("G", "skill_manage", deleteFirst)), answerWith("F", "Deleted."))
	h.run(h.userRun("remove the obsolete skill"))
	seq := h.parkedSeq()
	cards := h.cards()
	if len(cards) != 1 || cards["G"] == "" || len(h.skill.runs()) != 0 {
		t.Fatalf("cards = %v, runs %v; want G's card and nothing run", cards, h.skill.runs())
	}

	code, body := h.resolve(cards["G"], askuser.ActionAccept)
	if code != http.StatusOK || !strings.Contains(body, `"outcome":"continue"`) {
		t.Fatalf("resolve = %d %s, want continue", code, body)
	}
	if code, _ := h.resolve(cards["G"], askuser.ActionAccept); code != http.StatusNotFound {
		t.Fatalf("a second resolve = %d, want 404", code)
	}
	stream := h.run(h.continueRun())

	if !h.skill.ranOnly(deleteFirst) {
		t.Fatalf("runs = %v, want the approved delete once", h.skill.runs())
	}
	if got := h.statuses(seq)["G"]; got != toolapprovals.StatusDone {
		t.Fatalf("record = %s, want done", got)
	}
	if !strings.Contains(stream, `"toolCallId":"G"`) || !strings.Contains(stream, "Deleted.") {
		t.Fatalf("the continuation stream lacks G's frames or the answer: %s", stream)
	}
	reqs := h.client.RecordedRequests()
	if len(reqs) != 2 {
		t.Fatalf("model calls = %d, want the park round and one continuation", len(reqs))
	}
	if answers := toolMessages(reqs[1], "G"); len(answers) != 1 || !strings.Contains(answers[0], "deleted") {
		t.Fatalf("the continuation read G as %q, want its one result", answers)
	}
	if left := h.cards(); len(left) != 0 {
		t.Fatalf("cards after the accept = %v, want none", left)
	}
}

func TestAGUIResumeAcceptExecutesInTheDetachedRun(t *testing.T) {
	h := newParkedHTTP(t, true, &parkedSkill{},
		gatedRound(agenttest.MakeToolCall("G", "skill_manage", deleteFirst)), answerWith("F", "Deleted."))
	h.run(h.userRun("remove the obsolete skill"))
	seq := h.parkedSeq()

	stream := h.run(h.resumeRun("G"))

	if !h.skill.ranOnly(deleteFirst) {
		t.Fatalf("runs = %v, want the approved delete once, in the detached run", h.skill.runs())
	}
	if got := h.statuses(seq)["G"]; got != toolapprovals.StatusDone {
		t.Fatalf("record = %s, want done", got)
	}
	if !strings.Contains(stream, `"toolCallId":"G"`) || !strings.Contains(stream, "Deleted.") || !strings.Contains(stream, "RUN_FINISHED") {
		t.Fatalf("the detached stream lacks G's frames, the answer or its end: %s", stream)
	}
	if answers := toolMessages(h.client.RecordedRequests()[1], "G"); len(answers) != 1 {
		t.Fatalf("the continuation read %d tool messages for G, want one", len(answers))
	}
}

// N1: one card of two resumed is not a ready parked turn. The run calls no model, the other card
// stays pending, no card is closed, and the steer queued meanwhile waits held, not drained.
func TestPartialAGUIResumeRunsNothingAndKeepsTheQueuedSteer(t *testing.T) {
	h := newParkedHTTP(t, false, &parkedSkill{}, gatedRound(
		agenttest.MakeToolCall("G1", "skill_manage", deleteFirst),
		agenttest.MakeToolCall("G2", "skill_manage", deleteSecond),
	))
	h.run(h.userRun("remove both skills"))
	seq := h.parkedSeq()
	if err := h.queue.Push(h.convID, steer.SourceShell, "the build finished"); err != nil {
		t.Fatalf("push the steer: %v", err)
	}

	stream := h.run(h.resumeRun("G1"))

	if calls := len(h.client.RecordedRequests()); calls != 1 || strings.Contains(stream, "TEXT_MESSAGE_CONTENT") {
		t.Fatalf("model calls = %d, stream %s; want no model output after the park round", calls, stream)
	}
	statuses := h.statuses(seq)
	if statuses["G1"] != toolapprovals.StatusAccepted || statuses["G2"] != toolapprovals.StatusPending {
		t.Fatalf("records = %v, want G1 accepted and G2 pending, none closed", statuses)
	}
	if len(h.skill.runs()) != 0 {
		t.Fatalf("runs = %v, want nothing run", h.skill.runs())
	}
	var expires pgtype.Timestamptz
	var drained pgtype.Timestamptz
	if err := h.pool.QueryRow(ownerCtx(), `SELECT expires_at, drained_at FROM aura.steer_queue WHERE conversation_id=$1 AND body=$2`,
		h.convID, "the build finished").Scan(&expires, &drained); err != nil {
		t.Fatalf("read the steer: %v", err)
	}
	if expires.Valid || drained.Valid {
		t.Fatalf("steer expires %v, drained %v; want it queued and held", expires, drained)
	}
}

// AD-H3 scenario 4: a run cancel while the first approved call runs leaves no record accepted,
// and the next run executes nothing again.
func TestRunCancelDuringAnApprovedCallLeavesNothingAccepted(t *testing.T) {
	skill := &parkedSkill{hold: true, started: make(chan struct{})}
	h := newParkedHTTP(t, true, skill, gatedRound(
		agenttest.MakeToolCall("G1", "skill_manage", deleteFirst),
		agenttest.MakeToolCall("G2", "skill_manage", deleteSecond),
	), answerWith("F", "Stopped."), answerWith("F2", "Nothing left to run."))
	h.run(h.userRun("remove both skills"))
	seq := h.parkedSeq()
	cards := h.cards()
	for _, id := range []string{"G1", "G2"} {
		if code, body := h.resolve(cards[id], askuser.ActionAccept); code != http.StatusOK {
			t.Fatalf("resolve %s = %d %s", id, code, body)
		}
	}

	resp := h.send("/agent/run", h.continueRun())
	defer resp.Body.Close()
	runID := make(chan string, 1)
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
		for sc.Scan() {
			if m := runIDPattern.FindStringSubmatch(sc.Text()); m != nil {
				select {
				case runID <- m[1]:
				default:
				}
			}
		}
	}()
	select {
	case <-skill.started:
	case <-time.After(30 * time.Second):
		t.Fatal("the approved call never started")
	}
	id := <-runID
	if code, body := h.post("/agent/runs/"+id+"/cancel", `{}`); code >= 300 {
		t.Fatalf("cancel = %d %s", code, body)
	}
	select {
	case <-drained:
	case <-time.After(30 * time.Second):
		t.Fatal("the cancelled run's stream never ended")
	}

	for call, status := range h.statuses(seq) {
		if status == toolapprovals.StatusAccepted {
			t.Fatalf("%s is still accepted after the cancel: %v", call, h.statuses(seq))
		}
	}
	// A bare run finds that the cancelled one already went on from the answers: the next is a message's.
	if code, body := h.post("/agent/run", h.continueRun()); code != http.StatusNoContent {
		t.Fatalf("a second run from the same answers = %d %s, want none", code, body)
	}
	h.run(h.userRun("go on"))
	if !skill.ranOnly(deleteFirst) {
		t.Fatalf("runs = %v, want only the first call, once", skill.runs())
	}
	for call, status := range h.statuses(seq) {
		if status == toolapprovals.StatusAccepted || status == toolapprovals.StatusRunning {
			t.Fatalf("%s is still open after the next run: %v", call, h.statuses(seq))
		}
	}
}
