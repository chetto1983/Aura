package agui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/chetto1983/aura/internal/activity"
	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/google/uuid"
)

func (f *fakeApprovalStore) PendingMessage(context.Context, string, string) ([]approvaltext.FieldValue, error) {
	return f.message, f.messageErr
}

func getApprovalMessage(store *fakeApprovalStore, token string) *httptest.ResponseRecorder {
	s := NewServer(&scriptedRunner{}, &errConvStore{}, ServerConfig{})
	if store != nil {
		s.SetApprovalStore(store)
		s.SetToolApprovalCalls(store)
	}
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/approvals/"+token+"/message", nil))
	return rec
}

// The editor starts from the text as it will be sent, whole and unredacted, with what the card does
// not show.
func TestApprovalMessageGivesTheWholeTexts(t *testing.T) {
	body := strings.Repeat("riga <b>\u200bè</b> password=hunter2\n", 1_000)
	rec := getApprovalMessage(&fakeApprovalStore{message: []approvaltext.FieldValue{{Name: "subject", Value: "Offerta"}, {Name: "body", Value: body}}}, uuid.NewString())
	var got struct {
		Fields []approvaltext.FieldValue `json:"fields"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("GET message = %d %v, %v", rec.Code, rec.Header(), err)
	}
	if len(got.Fields) != 2 || got.Fields[0].Name != "subject" || got.Fields[1].Value != body {
		t.Fatalf("fields = %.200v, want both whole and in order", got.Fields)
	}
	if rec := getApprovalMessage(&fakeApprovalStore{message: []approvaltext.FieldValue{}}, uuid.NewString()); strings.TrimSpace(rec.Body.String()) != `{"fields":[]}` {
		t.Fatalf("nothing to edit = %s, want an empty list", rec.Body)
	}
}

func TestApprovalMessageRefusals(t *testing.T) {
	const secret = "hunter2"
	for name, c := range map[string]struct {
		store *fakeApprovalStore
		token string
		want  int
	}{
		"a malformed token":            {&fakeApprovalStore{}, "x", http.StatusNotFound},
		"a foreign or answered one":    {&fakeApprovalStore{getErr: askuser.ErrPauseNotFound}, uuid.NewString(), http.StatusNotFound},
		"an expired one":               {&fakeApprovalStore{getErr: askuser.ErrPauseExpired}, uuid.NewString(), http.StatusGone},
		"no message, or decided since": {&fakeApprovalStore{messageErr: toolapprovals.ErrUnavailable}, uuid.NewString(), http.StatusNotFound},
		"a failed read of the pause":   {&fakeApprovalStore{getErr: errDSNLeak}, uuid.NewString(), http.StatusInternalServerError},
		"a failed read of the record":  {&fakeApprovalStore{messageErr: errDSNLeak}, uuid.NewString(), http.StatusInternalServerError},
		"a server without the stores":  {nil, uuid.NewString(), http.StatusServiceUnavailable},
	} {
		if c.store != nil {
			c.store.message = []approvaltext.FieldValue{{Name: "body", Value: secret}}
		}
		if rec := getApprovalMessage(c.store, c.token); rec.Code != c.want || strings.Contains(rec.Body.String(), "supersecret") || strings.Contains(rec.Body.String(), `"body"`) {
			t.Errorf("%s: %d %s, want %d", name, rec.Code, rec.Body, c.want)
		}
	}
}

// The accept's edits reach the runner as text; none, null and an empty object are a plain accept.
func TestResolveHandsTheEditsOver(t *testing.T) {
	for body, want := range map[string]map[string]string{
		`{"action":"accept","content":"v","edits":{"subject":"A \"b\"","body":"Ciao\n\u200b🙂"}}`: {"subject": `A "b"`, "body": "Ciao\n\u200b🙂"},
		`{"action":"accept","content":"v"}`:              nil,
		`{"action":"accept","content":"v","edits":null}`: nil,
		`{"action":"accept","content":"v","edits":{}}`:   {},
	} {
		run, token := &scriptedRunner{}, uuid.NewString()
		if code, got := postResolve(t, newResolveTestServer(t, run, nil), token, body); code != http.StatusOK || !reflect.DeepEqual(run.gotAnswers[token].Edits, want) {
			t.Errorf("%s: %d %s, edits %v; want %v", body, code, got, run.gotAnswers[token].Edits, want)
		}
	}
}

// Every refused edit is a 400 that names the field and why, and never the text. What the body alone
// shows is refused before the runner; the rest is the runner's, under any wrapping.
func TestResolveNamesTheFieldOfARefusedEdit(t *testing.T) {
	const secret = "testo-riservato"
	for name, c := range map[string]struct {
		edits   string
		refusal error
		want    editRefusal
	}{
		"not an object":    {edits: `["` + secret + `"]`, want: editRefusal{Reason: "not_text"}},
		"not a text":       {edits: `{"body":{"x":"` + secret + `"}}`, want: editRefusal{Reason: "not_text", Field: "body"}},
		"null":             {edits: `{"body":null}`, want: editRefusal{Reason: "not_text", Field: "body"}},
		"a NUL":            {edits: `{"body":"` + secret + `\u0000"}`, want: editRefusal{Reason: "not_text", Field: "body"}},
		"not UTF-8":        {edits: "{\"body\":\"" + secret + "\xff\"}", want: editRefusal{Reason: "not_text", Field: "body"}},
		"a name twice":     {edits: `{"body":"a","body":"` + secret + `"}`, want: editRefusal{Reason: "repeated", Field: "body"}},
		"the record's no":  {edits: `{"to":"` + secret + `"}`, refusal: &toolapprovals.EditError{Field: "to", Reason: toolapprovals.EditNotEditable}, want: editRefusal{Reason: "not_editable", Field: "to"}},
		"an empty one":     {edits: `{"body":" "}`, refusal: &toolapprovals.EditError{Field: "body", Reason: toolapprovals.EditEmpty}, want: editRefusal{Reason: "empty", Field: "body"}},
		"a text too long":  {edits: `{"body":"` + secret + `"}`, refusal: &toolapprovals.EditError{Field: "body", Reason: toolapprovals.EditTooLong}, want: editRefusal{Reason: "too_long", Field: "body"}},
		"a name too long":  {edits: `{"x":"` + secret + `"}`, refusal: &toolapprovals.EditError{Field: strings.Repeat("x", 500), Reason: toolapprovals.EditNotEditable}, want: editRefusal{Reason: "not_editable", Field: strings.Repeat("x", 127) + "…"}},
		"edits on decline": {edits: `{"body":"` + secret + `"}`, refusal: &toolapprovals.EditError{Field: "body", Reason: toolapprovals.EditNotEditable}, want: editRefusal{Reason: "not_editable", Field: "body"}},
	} {
		run := &scriptedRunner{}
		if c.refusal != nil {
			run.answersErr = fmt.Errorf("submit answer: %w", c.refusal)
		}
		code, body := postResolve(t, newResolveTestServer(t, run, nil), uuid.NewString(), `{"action":"accept","content":"v","edits":`+c.edits+`}`)
		c.want.Error = "the edit was refused"
		var got editRefusal
		if err := json.Unmarshal([]byte(body), &got); err != nil || code != http.StatusBadRequest || got != c.want || strings.Contains(body, secret) {
			t.Errorf("%s: %d %s, want 400 %+v", name, code, body, c.want)
		}
		if c.refusal == nil && len(run.gotAnswers) != 0 {
			t.Errorf("%s: the runner got %v", name, run.gotAnswers)
		}
	}
}

// A token that is not the caller's is 404 whatever edits it comes with.
func TestResolveOfAForeignTokenSaysNothingOfItsEdits(t *testing.T) {
	run := &scriptedRunner{}
	srv := newResolveTestServer(t, run, &fakeApprovalStore{getErr: askuser.ErrPauseNotFound})
	if code, body := postResolve(t, srv, uuid.NewString(), `{"action":"accept","content":"v","edits":{"body":7}}`); code != http.StatusNotFound || len(run.gotAnswers) != 0 {
		t.Fatalf("resolve = %d %s, answers %v; want 404 and none", code, body, run.gotAnswers)
	}
}

// One key is one request: the same edit again answers the stored result, another text is a
// conflict, and a refusal is stored like a success, so the text corrected after it needs a key of
// its own.
func TestResolveReplaysOneKeyForOneText(t *testing.T) {
	for name, refusal := range map[string]error{"accepted": nil, "refused": &toolapprovals.EditError{Field: "body", Reason: toolapprovals.EditEmpty}} {
		t.Run(name, func(t *testing.T) {
			run := &scriptedRunner{answersErr: refusal}
			s, registry, token := NewServer(run, &errConvStore{}, ServerConfig{}), &memoryHTTPRegistry{}, uuid.NewString()
			s.SetOperationRegistry(registry)
			post := func(text string) *httptest.ResponseRecorder {
				run.gotAnswers = nil
				req := httptest.NewRequest(http.MethodPost, "/api/approvals/"+token+"/resolve", strings.NewReader(`{"action":"accept","content":"v","edits":{"body":"`+text+`"}}`))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Idempotency-Key", "k-1")
				rec := httptest.NewRecorder()
				s.Mux().ServeHTTP(rec, req)
				return rec
			}
			first, again := post("Ciao"), post("Ciao")
			if len(run.gotAnswers) != 0 || again.Code != first.Code || again.Body.String() != first.Body.String() || again.Header().Get("Idempotency-Replayed") != "true" || registry.marked != 0 {
				t.Fatalf("again = %d %s, first %d %s, marked %d; want the stored answer", again.Code, again.Body, first.Code, first.Body, registry.marked)
			}
			if other := post("Buongiorno"); other.Code != http.StatusConflict || len(run.gotAnswers) != 0 {
				t.Fatalf("another text under the key = %d %s, answers %v; want a conflict", other.Code, other.Body, run.gotAnswers)
			}
		})
	}
}

var editedFields = []approvaltext.FieldValue{{Name: "subject", Value: "Offerta \u202e2"}, {Name: "body", Value: strings.Repeat("è", 9_000)}}

var editedWire = []any{
	map[string]any{"name": "subject", "value": "Offerta 2"},
	map[string]any{"name": "body", "value": strings.Repeat("è", 8_192), "omittedChars": float64(808)},
}

// The live row says what was edited as soon as the send starts, right behind its arguments; an
// approved call nobody edited carries no such frame.
func TestTranslateNamesTheEditsOfAnApprovedCall(t *testing.T) {
	frames := func(edits []approvaltext.FieldValue) []map[string]any {
		var out []map[string]any
		emitToolInvocation(func(ev events.Event, _ error) bool {
			raw, err := json.Marshal(ev)
			if err != nil {
				t.Fatal(err)
			}
			var frame map[string]any
			_ = json.Unmarshal(raw, &frame)
			out = append(out, frame)
			return true
		}, nil, &agent.ToolInvocation{Event: agent.ToolInvocationStart, ToolCallID: "M", ToolName: "mail__send_message", Arguments: `{}`, OperatorEdits: edits})
		return out
	}
	got := frames(editedFields)
	if len(got) != 3 || got[1]["type"] != "TOOL_CALL_ARGS" || got[2]["type"] != "CUSTOM" || got[2]["name"] != "aura.tool_edits" ||
		!reflect.DeepEqual(got[2]["value"], map[string]any{"tool_call_id": "M", "edits": editedWire}) {
		t.Fatalf("frames = %.600v", got)
	}
	if got := frames(nil); len(got) != 2 {
		t.Fatalf("frames of an unedited call = %v, want no edits", got)
	}
}

// The thread and the Activity panel carry the same field; a call nobody edited has none.
func TestTheEditsOnTheReadsOfACall(t *testing.T) {
	key := toolapprovals.CallKey{AssistantSeq: 9, ToolCallID: "M"}
	snap := displaySnapshotEvent{Messages: []displaySnapshotMessage{
		{seq: 3, ToolCalls: []displaySnapshotToolCall{{ID: "M"}}}, // the same id in an older round
		{seq: 9, ToolCalls: []displaySnapshotToolCall{{ID: "M"}, {ID: "N"}}},
	}}
	markParkedCalls(&snap, map[toolapprovals.CallKey]toolapprovals.Call{
		key:                                {CallKey: key, Edits: editedFields},
		{AssistantSeq: 9, ToolCallID: "N"}: {},
	})
	rows := activityRowsWire([]activity.Row{{Kind: "approval", Edits: editedFields}, {Kind: "approval"}})
	for name, c := range map[string]struct {
		read any
		want any
	}{
		"the edited call":      {snap.Messages[1].ToolCalls[0], editedWire},
		"its older namesake":   {snap.Messages[0].ToolCalls[0], nil},
		"a call nobody edited": {snap.Messages[1].ToolCalls[1], nil},
		"the edited card":      {rows[0], editedWire},
		"a card nobody edited": {rows[1], nil},
	} {
		raw, err := json.Marshal(c.read)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		_ = json.Unmarshal(raw, &got)
		if !reflect.DeepEqual(got["edits"], c.want) {
			t.Errorf("%s: edits = %.200v, want %.200v", name, got["edits"], c.want)
		}
	}
}
