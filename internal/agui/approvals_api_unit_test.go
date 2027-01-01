package agui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/google/uuid"
)

// errDSNLeak is a sentinel runner/store error embedding a fake DSN password
// ("supersecret"). The resolve (500) and list (500) error branches assert this
// substring never reaches the wire — proving sanitizeErr redacts internal errors
// (T-25-06 / T-25-09). Distinct from the question-sanitization tests, which exercise
// SanitizeString on surfaced content rather than error redaction.
var errDSNLeak = errors.New("dial tcp: failed to connect to postgres://aura_app:supersecret@db:5432/aura: connection refused")

// approvals_api_unit_test.go covers the APRV-02 resolve verb→action mapping + the
// edge-case branches DB-free, via the scriptedRunner double (which records the
// answers map it received) and a fakeApprovalStore. This keeps the resolve mapping
// (the three-verb bridge, the deny≠accept distinction, the 400/404 mappings) and the
// read error/503 branches covered in CI without the live stack; the real cross-thread
// aggregation round-trip is the db_integration suite's job.

// fakeApprovalStore is an in-memory ApprovalStore for the read-path branches.
type fakeApprovalStore struct {
	pendings []askuser.Pending
	err      error
	getErr   error
	// got is the pause the resolve's ownership gate reads.
	got askuser.Pending
	// declined are the parked calls that ended without completing; declinedFor records the
	// conversation the snapshot asked about. open are accepted records; calls are any others.
	declined    []askuser.ClosedCall
	declinedFor string
	open        []toolapprovals.CallKey
	calls       []toolapprovals.Call
	// titles are the records' headings by pause token, titlesErr fails their read, and titlesAsked
	// records the tokens it was asked for (approvals_titles_test.go).
	titles      map[string]toolapprovals.Heading
	titlesErr   error
	titlesAsked []string
	// message is the texts of any waiting message, and messageErr fails their read.
	message    []approvaltext.FieldValue
	messageErr error
	// records are the parked calls not yet settled, and recordsErr fails their read.
	records    []toolapprovals.Record
	recordsErr error
}

func (f *fakeApprovalStore) Open(context.Context, string, string) ([]toolapprovals.Record, error) {
	return f.records, f.recordsErr
}

func (f *fakeApprovalStore) ListPendingAll(_ context.Context, _ int) ([]askuser.Pending, error) {
	return f.pendings, f.err
}

// Phase 36 owner-scoped surface. ListPendingAllForIdentity mirrors ListPendingAll (the fake
// models no ownership) so the list-projection/error branches stay covered. GetByTokenForIdentity
// satisfies the resolve ownership-gate interface and answers with got; most resolve suites wire
// approvals=nil (the gate is skipped), and the real gate is db_integration.
func (f *fakeApprovalStore) ListPendingAllForIdentity(_ context.Context, _ string, _ int) ([]askuser.Pending, error) {
	return f.pendings, f.err
}

func (f *fakeApprovalStore) GetByTokenForIdentity(_ context.Context, _, _ string) (askuser.Pending, error) {
	return f.got, f.getErr
}

func (f *fakeApprovalStore) ListClosedToolApprovalCallsForIdentity(_ context.Context, conversationID, _ string) ([]askuser.ClosedCall, error) {
	f.declinedFor = conversationID
	return f.declined, f.err
}

func (f *fakeApprovalStore) Calls(context.Context, string, string) ([]toolapprovals.Call, error) {
	calls := slices.Clone(f.calls)
	for _, key := range f.open {
		calls = append(calls, toolapprovals.Call{CallKey: key, Status: toolapprovals.StatusAccepted})
	}
	return calls, f.err
}

// newResolveTestServer builds a server over the scripted runner (optionally also a
// fake approval store) and returns the httptest server.
func newResolveTestServer(t *testing.T, run Runner, approvals ApprovalStore) *httptest.Server {
	t.Helper()
	s := NewServer(run, &errConvStore{}, ServerConfig{})
	if approvals != nil {
		s.SetApprovalStore(approvals)
	}
	srv := httptest.NewServer(s.Mux())
	t.Cleanup(srv.Close)
	return srv
}

func postResolve(t *testing.T, srv *httptest.Server, token, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/approvals/"+token+"/resolve", strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST resolve: %v", err)
	}
	defer resp.Body.Close()
	raw := make([]byte, 0)
	buf := make([]byte, 512)
	for {
		n, e := resp.Body.Read(buf)
		raw = append(raw, buf[:n]...)
		if e != nil {
			break
		}
	}
	return resp.StatusCode, string(raw)
}

// TestApprovalsAPI_ResolveReturnsDirective pins the Phase A wire contract: resolve answers 200
// with the runner's verdict projected as {outcome, remaining}, so the cockpit renders the SAME
// decision Telegram does instead of inferring a re-drive client-side.
func TestApprovalsAPI_ResolveReturnsDirective(t *testing.T) {
	for _, tc := range []struct {
		name      string
		directive runner.ResolveDirective
		want      string
	}{
		{"scheduled approval accepted", runner.ResolveDirective{Outcome: runner.OutcomeApproved}, "approved"},
		{"scheduled approval rejected", runner.ResolveDirective{Outcome: runner.OutcomeRejected}, "rejected"},
		{"ordinary pause continues", runner.ResolveDirective{Outcome: runner.OutcomeContinue}, "continue"},
		{"more pauses pending", runner.ResolveDirective{Outcome: runner.OutcomePending, Remaining: 2}, "pending"},
		{"cancel terminates", runner.ResolveDirective{Outcome: runner.OutcomeTerminated}, "terminated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := &scriptedRunner{directive: tc.directive}
			srv := newResolveTestServer(t, run, nil)
			token := uuid.Must(uuid.NewV7()).String()

			code, body := postResolve(t, srv, token, `{"action":"accept","content":"ok"}`)
			if code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", code, body)
			}
			var got struct {
				Outcome   string `json:"outcome"`
				Remaining int    `json:"remaining"`
			}
			if err := json.Unmarshal([]byte(body), &got); err != nil {
				t.Fatalf("decode %q: %v", body, err)
			}
			if got.Outcome != tc.want {
				t.Errorf("outcome = %q, want %q", got.Outcome, tc.want)
			}
			if got.Remaining != tc.directive.Remaining {
				t.Errorf("remaining = %d, want %d", got.Remaining, tc.directive.Remaining)
			}
		})
	}
}

// TestApprovalsAPI_ResolveVerbMapping asserts each verb maps to the correct
// askuser.Action* in the single-entry map handed to SubmitAnswer. accept carries the
// operator content; decline/cancel pass the action through (the Runner overrides the
// content for those — proven in internal/runner/runner_resume_test.go).
func TestApprovalsAPI_ResolveVerbMapping(t *testing.T) {
	cases := []struct {
		name, body, wantAction, wantContent string
	}{
		{"accept", `{"action":"accept","content":"yes please"}`, askuser.ActionAccept, "yes please"},
		{"decline", `{"action":"decline","content":"ignored-by-runner"}`, askuser.ActionDecline, "ignored-by-runner"},
		{"cancel", `{"action":"cancel"}`, askuser.ActionCancel, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			run := &scriptedRunner{}
			srv := newResolveTestServer(t, run, nil)
			token := uuid.Must(uuid.NewV7()).String()

			code, body := postResolve(t, srv, token, c.body)
			if code != http.StatusOK {
				t.Fatalf("%s: status = %d, want 200: %s", c.name, code, body)
			}
			if run.gotAnswers == nil {
				t.Fatalf("%s: SubmitAnswer was not called", c.name)
			}
			got, ok := run.gotAnswers[token]
			if !ok {
				t.Fatalf("%s: answers map keyed by %q missing; got %v", c.name, token, run.gotAnswers)
			}
			if got.Action != c.wantAction {
				t.Errorf("%s: action = %q, want %q", c.name, got.Action, c.wantAction)
			}
			if got.Content != c.wantContent {
				t.Errorf("%s: content = %q, want %q", c.name, got.Content, c.wantContent)
			}
		})
	}
}

// TestApprovalsAPI_ResolveNonUUIDToken asserts a malformed (non-UUID) token is a clean
// 404 BEFORE the runner round-trip (T-25-09 — never a 500 from a parse leak).
func TestApprovalsAPI_ResolveNonUUIDToken(t *testing.T) {
	run := &scriptedRunner{}
	srv := newResolveTestServer(t, run, nil)

	code, body := postResolve(t, srv, "not-a-uuid", `{"action":"accept"}`)
	if code != http.StatusNotFound {
		t.Errorf("non-UUID token status = %d, want 404: %s", code, body)
	}
	if run.gotAnswers != nil {
		t.Errorf("a malformed token must not reach SubmitAnswers; got %v", run.gotAnswers)
	}
}

// TestApprovalsAPI_ResolveUnknownAction asserts an unrecognized action verb is a 400
// and never reaches the runner (Tampering guard: deny≠accept, only the three known
// verbs are admitted).
func TestApprovalsAPI_ResolveUnknownAction(t *testing.T) {
	for _, action := range []string{"approve", askuser.ActionExpired} {
		t.Run(action, func(t *testing.T) {
			run := &scriptedRunner{}
			srv := newResolveTestServer(t, run, nil)
			token := uuid.Must(uuid.NewV7()).String()

			code, body := postResolve(t, srv, token, `{"action":"`+action+`"}`)
			if code != http.StatusBadRequest {
				t.Errorf("unknown action %q status = %d, want 400: %s", action, code, body)
			}
			if run.gotAnswers != nil {
				t.Errorf("unknown action %q must not reach SubmitAnswers; got %v", action, run.gotAnswers)
			}
		})
	}
}

// TestApprovalsAPI_ResolveInvalidBody asserts a malformed JSON body is a 400.
func TestApprovalsAPI_ResolveInvalidBody(t *testing.T) {
	srv := newResolveTestServer(t, &scriptedRunner{}, nil)
	token := uuid.Must(uuid.NewV7()).String()
	code, body := postResolve(t, srv, token, `{not json`)
	if code != http.StatusBadRequest {
		t.Errorf("invalid body status = %d, want 400: %s", code, body)
	}
}

// TestApprovalsAPI_ResolvePauseNotFound asserts ErrPauseNotFound from the runner maps
// to 404 (APRV-03 — an already-resolved / auto-terminated pending surfaces a clear
// "gone", never a false success).
func TestApprovalsAPI_ResolvePauseNotFound(t *testing.T) {
	run := &scriptedRunner{answersErr: askuser.ErrPauseNotFound}
	srv := newResolveTestServer(t, run, nil)
	token := uuid.Must(uuid.NewV7()).String()

	code, body := postResolve(t, srv, token, `{"action":"accept"}`)
	if code != http.StatusNotFound {
		t.Errorf("ErrPauseNotFound status = %d, want 404: %s", code, body)
	}
}

func TestApprovalsAPI_ResolveExpiredReturnsGone(t *testing.T) {
	token := uuid.Must(uuid.NewV7()).String()
	t.Run("runner detects expiry", func(t *testing.T) {
		run := &scriptedRunner{answersErr: askuser.ErrPauseExpired}
		srv := newResolveTestServer(t, run, nil)
		code, body := postResolve(t, srv, token, `{"action":"accept","content":"yes"}`)
		if code != http.StatusGone {
			t.Fatalf("expired runner status = %d, want 410: %s", code, body)
		}
	})
	t.Run("owner gate detects expiry", func(t *testing.T) {
		run := &scriptedRunner{}
		srv := newResolveTestServer(t, run, &fakeApprovalStore{getErr: askuser.ErrPauseExpired})
		code, body := postResolve(t, srv, token, `{"action":"accept","content":"yes"}`)
		if code != http.StatusGone {
			t.Fatalf("expired owner-gate status = %d, want 410: %s", code, body)
		}
		if run.gotAnswers != nil {
			t.Fatalf("expired owner gate reached SubmitAnswer: %v", run.gotAnswers)
		}
	})
}

func TestApprovalsAPI_ResolveDecisionNotAllowed(t *testing.T) {
	run := &scriptedRunner{answersErr: runner.ErrResumeDecisionNotAllowed}
	srv := newResolveTestServer(t, run, nil)
	token := uuid.Must(uuid.NewV7()).String()

	code, body := postResolve(t, srv, token, `{"action":"accept","content":"yes"}`)
	if code != http.StatusForbidden {
		t.Errorf("ErrResumeDecisionNotAllowed status = %d, want 403: %s", code, body)
	}
}

// D2: a resolve of a park round's card waits for the thread lock, and a live turn holds it. The
// route answers 409 "conversation busy" as the draft resolve does, so the card stays and the
// operator tries again.
func TestResolveOfABusyConversationIs409(t *testing.T) {
	run := &scriptedRunner{answersErr: fmt.Errorf("resolve: %w", runner.ErrThreadBusy)}
	srv := newResolveTestServer(t, run, nil)

	code, body := postResolve(t, srv, uuid.Must(uuid.NewV7()).String(), `{"action":"accept","content":"yes"}`)
	if code != http.StatusConflict || strings.TrimSpace(body) != "conversation busy" {
		t.Fatalf("busy resolve = %d %q, want 409 conversation busy", code, body)
	}
	if got := resumeErrorStatus(fmt.Errorf("submit: %w", runner.ErrThreadBusy)); got != http.StatusConflict {
		t.Fatalf("the AG-UI resume maps a busy conversation to %d, want 409", got)
	}
}

// TestApprovalsAPI_ResolveInvalidAnswerReturns400 asserts a malformed answer (the
// runner/askuser ErrInvalidAnswer sentinel — e.g. an accept carrying no content) is a
// 400 caller-input error, not the generic 500 (RESUME-01, 52-08: this fell through to
// the catch-all 500 branch until this test/fix, discovered live against the running
// stack — the AG-UI-native POST /agent/run resume path already mapped the SAME
// sentinel to 400 via resumeErrorStatus).
func TestApprovalsAPI_ResolveInvalidAnswerReturns400(t *testing.T) {
	run := &scriptedRunner{answersErr: fmt.Errorf("submit answer: %w: accepted content must not be empty", askuser.ErrInvalidAnswer)}
	srv := newResolveTestServer(t, run, nil)
	token := uuid.Must(uuid.NewV7()).String()

	code, body := postResolve(t, srv, token, `{"action":"accept","content":""}`)
	if code != http.StatusBadRequest {
		t.Errorf("ErrInvalidAnswer status = %d, want 400: %s", code, body)
	}
}

// TestApprovalsAPI_ResolveRunnerError asserts a generic runner error is a 500 with the
// message redacted (sanitizeErr) — a runner error embedding a DSN must not leak.
func TestApprovalsAPI_ResolveRunnerError(t *testing.T) {
	run := &scriptedRunner{answersErr: errDSNLeak}
	srv := newResolveTestServer(t, run, nil)
	token := uuid.Must(uuid.NewV7()).String()

	code, body := postResolve(t, srv, token, `{"action":"accept"}`)
	if code != http.StatusInternalServerError {
		t.Fatalf("runner error status = %d, want 500: %s", code, body)
	}
	if strings.Contains(body, "supersecret") {
		t.Errorf("runner error leaked a DSN password on the wire: %s", body)
	}
}

// TestApprovalsAPI_ListNoStore asserts GET /api/approvals answers 503 when no
// ApprovalStore is wired (optional wiring — the daemon sets it via SetApprovalStore).
func TestApprovalsAPI_ListNoStore(t *testing.T) {
	srv := newResolveTestServer(t, &scriptedRunner{}, nil) // no approval store
	resp, err := http.Get(srv.URL + "/api/approvals")
	if err != nil {
		t.Fatalf("GET /api/approvals: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("no-store GET status = %d, want 503", resp.StatusCode)
	}
}

// TestApprovalsAPI_ListStoreError asserts a store read failure is a 500 with the error
// redacted on the wire.
func TestApprovalsAPI_ListStoreError(t *testing.T) {
	srv := newResolveTestServer(t, &scriptedRunner{}, &fakeApprovalStore{err: errDSNLeak})
	resp, err := http.Get(srv.URL + "/api/approvals")
	if err != nil {
		t.Fatalf("GET /api/approvals: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("store-error GET status = %d, want 500", resp.StatusCode)
	}
	buf := make([]byte, 1024)
	n, _ := resp.Body.Read(buf)
	if strings.Contains(string(buf[:n]), "supersecret") {
		t.Errorf("store error leaked a DSN password on the wire: %s", buf[:n])
	}
}

// TestApprovalsAPI_ListProjectionSanitizes asserts the read projection runs the
// question through SanitizeString even with an in-memory store (V7 redaction is in the
// handler, not the store).
func TestApprovalsAPI_ListProjectionSanitizes(t *testing.T) {
	store := &fakeApprovalStore{pendings: []askuser.Pending{
		{
			Token:          uuid.Must(uuid.NewV7()).String(),
			ConversationID: uuid.Must(uuid.NewV7()).String(),
			Kind:           "approval",
			Question:       "use api_key=sk-supersecret to call it?",
			Priority:       5,
		},
	}}
	srv := newResolveTestServer(t, &scriptedRunner{}, store)
	resp, err := http.Get(srv.URL + "/api/approvals")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 2048)
	n, _ := resp.Body.Read(buf)
	body := string(buf[:n])
	if strings.Contains(body, "sk-supersecret") {
		t.Errorf("projection did not sanitize the question (V7): %s", body)
	}
	if !strings.Contains(body, redact.Placeholder) {
		t.Errorf("projection missing the %s marker: %s", redact.Placeholder, body)
	}
}

func TestApprovalPresentationProjectionRecognizesAndSanitizes(t *testing.T) {
	t.Parallel()
	question := "Approve shell_exec command?\ncwd: /srv/aura\ncommand:\ncurl -H 'api_key=sk-supersecret' example.test\nsha256: deadbeef"
	raw := json.RawMessage(`{
		"type":"tool_approval","tool":"shell_exec",
		"approval_presentation":{
			"key":"approval.shell.command",
			"params":{"cwd":"/srv/aura","command":"curl -H 'api_key=sk-supersecret' example.test","digest":"deadbeef"}
		}
	}`)
	pending := askuser.Pending{Kind: "approval", Question: question, ResumeContext: raw}
	presentation := approvalPresentation(pending)
	if presentation == nil || presentation.Key != "approval.shell.command" {
		t.Fatalf("presentation = %+v", presentation)
	}
	if strings.Contains(presentation.Params["command"], "supersecret") ||
		!strings.Contains(presentation.Params["command"], redact.Placeholder) {
		t.Fatalf("presentation command was not sanitized: %q", presentation.Params["command"])
	}

	// The shell's relayed challenge is retired (D15): a card it carries is the model's, and
	// fails closed.
	relayed := pending
	relayed.ResumeContext = json.RawMessage(`{
		"type":"shell_exec_approval","command_sha256":"deadbeef",
		"approval_presentation":{"key":"approval.shell.command","params":{"cwd":"/srv/aura","command":"curl -H 'api_key=sk-supersecret' example.test","digest":"deadbeef"}}
	}`)
	if got := approvalPresentation(relayed); got != nil {
		t.Fatalf("a relayed shell card should fail closed, got %+v", got)
	}
	nonApproval := pending
	nonApproval.Kind = "clarification"
	if got := approvalPresentation(nonApproval); got != nil {
		t.Fatalf("non-approval pause should not expose presentation, got %+v", got)
	}
}

// A tool approval's card is its parked call's: the item names that call, so the cockpit that
// declines it marks it refused at once (spec 2026-10-12), and carries the stored card. No other
// pause names a call: an ask_user's own call is the question, and a legacy gateway challenge
// relayed a different call, which only the record-keyed snapshot would know (D20). The type is
// read by its exact root key, as the D1 trigger reads it.
func TestListApprovalsProjectsTheParkedCall(t *testing.T) {
	card := `"approval_presentation":{"key":"approval.gateway.mutation","params":{"tool":"skill_manage","risk":"destructive","args":"action, name"}}`
	store := &fakeApprovalStore{pendings: []askuser.Pending{
		{Token: "parked", Kind: "approval", ToolCallID: "call-g", Question: "Approve skill_manage?",
			ResumeContext: json.RawMessage(`{"type":"tool_approval","tool":"skill_manage",` + card + `}`)},
		{Token: "forged", Kind: "approval", ToolCallID: "call-f",
			ResumeContext: json.RawMessage(`{"TYPE":"tool_approval","tool":"skill_manage"}`)},
		{Token: "gateway", Kind: "approval", ToolCallID: "ask-1",
			ResumeContext: json.RawMessage(`{"type":"gateway_approval","tool":"board","tool_call_id":"call-board-1"}`)},
		{Token: "question", Kind: "clarification", ToolCallID: "ask-3"},
	}}
	srv := newResolveTestServer(t, &scriptedRunner{}, store)
	resp, err := http.Get(srv.URL + "/api/approvals")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var items []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil || len(items) != 4 {
		t.Fatalf("decode %v, items %v", err, items)
	}
	want := map[string]any{"parked": "call-g", "forged": nil, "gateway": nil, "question": nil}
	for _, item := range items {
		token, _ := item["token"].(string)
		if got := item["tool_call_id"]; got != want[token] {
			t.Errorf("%s: tool_call_id = %v, want %v", token, got, want[token])
		}
		if _, old := item["withheld_tool_call_id"]; old {
			t.Errorf("%s still carries withheld_tool_call_id", token)
		}
		presentation, _ := item["presentation"].(map[string]any)
		if (token == "parked") != (presentation["key"] == "approval.gateway.mutation") {
			t.Errorf("%s: presentation = %v, want the stored card on the parked call only", token, item["presentation"])
		}
	}
}
