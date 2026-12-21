package agui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/google/uuid"
)

// Titles answers only the tokens it was asked for, as the store's query does, and records them.
func (f *fakeApprovalStore) Titles(_ context.Context, _ string, pauseTokens []string) (map[string]toolapprovals.Heading, error) {
	f.titlesAsked = append(f.titlesAsked, pauseTokens...)
	out := map[string]toolapprovals.Heading{}
	for _, token := range pauseTokens {
		if heading, ok := f.titles[token]; ok {
			out[token] = heading
		}
	}
	return out, f.titlesErr
}

func parkedPending(token string) askuser.Pending {
	return askuser.Pending{
		Token: token, Kind: "approval", ToolCallID: "call-" + token,
		Question:      "Approve mail__send_message (risk=destructive)?\nThis mutating action is WITHHELD until you accept.\nargs: to: dvdmarchetto@gmail.com",
		ResumeContext: json.RawMessage(`{"type":"tool_approval","tool":"mail__send_message"}`),
	}
}

// getTitledApprovals lists the approvals of a server whose record read is store too, as the daemon
// wires it, each item as its raw JSON fields.
func getTitledApprovals(t *testing.T, store *fakeApprovalStore) (int, string, map[string]map[string]any) {
	t.Helper()
	s := NewServer(&scriptedRunner{}, &errConvStore{}, ServerConfig{})
	s.SetApprovalStore(store)
	s.SetToolApprovalCalls(store)
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/approvals", nil))
	code, body := rec.Code, rec.Body.String()
	if code != http.StatusOK {
		return code, body, nil
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(body), &items); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	byToken := map[string]map[string]any{}
	for _, item := range items {
		token, _ := item["token"].(string)
		byToken[token] = item
	}
	return code, body, byToken
}

// A pending tool approval reads in its tool's own words, as its history row will: the title and the
// recipients its record keeps travel on the item, as written. An ask_user question has no record,
// is never looked up, and carries neither field: absent, not "".
func TestListApprovalsTitlesAParkedCallFromItsRecord(t *testing.T) {
	mail, long, question := uuid.NewString(), uuid.NewString(), uuid.NewString()
	longTitle := strings.Repeat("Invia il resoconto settimanale ", 4)[:toolapprovals.LineRunes]
	store := &fakeApprovalStore{
		pendings: []askuser.Pending{
			parkedPending(mail),
			parkedPending(long),
			{Token: question, Kind: "clarification", ToolCallID: "ask-1", Question: "Quale città?"},
		},
		titles: map[string]toolapprovals.Heading{
			mail:     {Title: "Send a message", Recipients: "dvdmarchetto@gmail.com"},
			long:     {Title: longTitle, Recipients: "anna@example.com, ••••"},
			question: {Title: "never asked"},
		},
	}
	code, body, items := getTitledApprovals(t, store)
	if code != http.StatusOK || len(items) != 3 {
		t.Fatalf("GET /api/approvals = %d %s; want the three pendings", code, body)
	}
	for token, want := range map[string]toolapprovals.Heading{mail: store.titles[mail], long: store.titles[long]} {
		if items[token]["title"] != want.Title || items[token]["recipients"] != want.Recipients {
			t.Errorf("%s: title %v, recipients %v; want %q, %q", token, items[token]["title"], items[token]["recipients"], want.Title, want.Recipients)
		}
	}
	for _, field := range []string{"title", "recipients"} {
		if value, present := items[question][field]; present {
			t.Errorf("the question carries %s = %v; want the field absent", field, value)
		}
	}
	if !slices.Equal(store.titlesAsked, []string{mail, long}) {
		t.Errorf("titles asked for %v; want only the parked calls %v", store.titlesAsked, []string{mail, long})
	}
}

// The heading is sanitized as the activity read sanitizes it, so the pending row and its history row
// read the same.
func TestListApprovalsSanitizesTheHeadingAsTheHistoryDoes(t *testing.T) {
	token := uuid.NewString()
	store := &fakeApprovalStore{
		pendings: []askuser.Pending{parkedPending(token)},
		titles:   map[string]toolapprovals.Heading{token: {Title: "use api_key=sk-supersecret", Recipients: "token=sk-supersecret"}},
	}
	code, body, items := getTitledApprovals(t, store)
	title, _ := items[token]["title"].(string)
	if code != http.StatusOK || strings.Contains(body, "sk-supersecret") || !strings.Contains(title, redact.Placeholder) {
		t.Fatalf("GET /api/approvals = %d %s; want the heading sanitized", code, body)
	}
}

// A parked call whose record is gone keeps its question, untitled.
func TestListApprovalsLeavesAParkedCallWithoutARecordUntitled(t *testing.T) {
	token := uuid.NewString()
	code, body, items := getTitledApprovals(t, &fakeApprovalStore{pendings: []askuser.Pending{parkedPending(token)}})
	if code != http.StatusOK {
		t.Fatalf("GET /api/approvals = %d %s", code, body)
	}
	if _, present := items[token]["title"]; present || items[token]["question"] == "" {
		t.Fatalf("item = %v; want its question and no title", items[token])
	}
}

// Nothing pending reads no titles and answers an empty list.
func TestListApprovalsWithNothingPendingReadsNoTitles(t *testing.T) {
	store := &fakeApprovalStore{}
	code, body, _ := getTitledApprovals(t, store)
	if code != http.StatusOK || strings.TrimSpace(body) != "[]" || store.titlesAsked != nil {
		t.Fatalf("GET /api/approvals = %d %q, titles asked %v; want [] and no read", code, body, store.titlesAsked)
	}
}

// A failed titles read fails the list, as a failed pending read does: never a list that looks
// complete with its titles missing. The error is redacted on the wire.
func TestListApprovalsFailsWhenTheTitlesCannotBeRead(t *testing.T) {
	store := &fakeApprovalStore{pendings: []askuser.Pending{parkedPending(uuid.NewString())}, titlesErr: errDSNLeak}
	code, body, _ := getTitledApprovals(t, store)
	if code != http.StatusInternalServerError || strings.Contains(body, "supersecret") {
		t.Fatalf("GET /api/approvals = %d %q; want a redacted 500", code, body)
	}
}
