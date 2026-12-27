package agui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

// decoratedChat is a chat whose snapshot carries every kind of decoration.
func decoratedChat(t *testing.T) (*Server, *fakeConvStore) {
	t.Helper()
	call := llm.ToolCall{ID: "c1", Type: "function"}
	call.Function.Name, call.Function.Arguments = "web_fetch", `{"url":"https://example.com"}`
	written := time.Date(2026, 12, 26, 7, 56, 3, 9, time.UTC)
	turns := []conversations.DisplayTurn{
		{Seq: 1, Message: llm.Message{Role: llm.RoleUser, Content: "read it"}},
		{Seq: 2, ParentSeq: 1, Message: llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}}},
		{Seq: 3, ParentSeq: 2, Message: llm.Message{Role: llm.RoleTool, ToolCallID: "c1", Content: "no such page"}},
		{Seq: 4, ParentSeq: 3, Message: llm.Message{Role: llm.RoleAssistant, Content: "The page is gone."}},
		{Seq: 5, ParentSeq: 1, Message: llm.Message{Role: llm.RoleAssistant, Content: "another branch"}},
	}
	for i := range turns {
		turns[i].CreatedAt = written.Add(time.Duration(i) * time.Minute)
	}
	store := &fakeConvStore{
		known:       map[string]bool{goodID: true},
		turns:       map[string][]conversations.DisplayTurn{goodID: turns},
		reasonings:  map[string][]conversations.TurnReasoning{goodID: {{Seq: 4, Reasoning: "it is a 404", DurationMS: 900}}},
		attachments: map[string][]conversations.TurnAttachments{goodID: {{Seq: 1, IDs: []string{"asset-1"}}}},
	}
	s := NewServer(&scriptedRunner{}, store, ServerConfig{})
	s.SetToolInvocationReader(ledgerRows{{ConversationID: goodID, ToolCallID: "c1", ToolName: "web_fetch",
		Event: toolinvocations.EventEnd, Status: toolinvocations.StatusError, ResultPreview: "no such page"}})
	return s, store
}

func getHistory(t *testing.T, s *Server, query string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/threads/"+goodID+"/messages"+query, nil))
	return rec
}

// The answer without parameters as it was before the parts, to the byte: a page opened before the
// update goes on reading it.
const wholeHistory = `{"type":"MESSAGES_SNAPSHOT","messages":[{"id":"msg-1","parentId":null,"role":"user","content":"read it","attachmentIds":["asset-1"]},{"id":"msg-2","parentId":"msg-1","role":"assistant","toolCalls":[{"id":"c1","type":"function","function":{"name":"web_fetch","arguments":"{\"url\":\"https://example.com\"}"}}]},{"id":"msg-3","parentId":"msg-2","role":"tool","content":"no such page","toolCallId":"c1","isError":true},{"id":"msg-4","parentId":"msg-3","role":"assistant","content":"The page is gone.","reasoning":"it is a 404","reasoningDurationMs":900},{"id":"msg-5","parentId":"msg-1","role":"assistant","content":"another branch"}]}`

func TestHistoryWithoutParametersKeepsItsBytes(t *testing.T) {
	s, _ := decoratedChat(t)
	if rec := getHistory(t, s, ""); rec.Code != http.StatusOK || rec.Body.String() != wholeHistory+"\n" {
		t.Fatalf("GET messages = %d:\n%s\nwant:\n%s", rec.Code, rec.Body.String(), wholeHistory)
	}
	if rec := getHistory(t, s, "?theme=dark"); rec.Body.String() != wholeHistory+"\n" {
		t.Fatalf("a parameter of another page changed the answer:\n%s", rec.Body.String())
	}
}

func TestHistoryInPartsSaysWhereItStandsAndWhen(t *testing.T) {
	for query, want := range map[string]conversations.DisplayCut{
		"?turns=60":            {Turns: 60},
		"?turns=500":           {Turns: 500},
		"?before=90&turns=30":  {Before: 90, Turns: 30},
		"?before=2147483647":   {Before: 2147483647, Turns: 60},
		"?from=1":              {From: 1},
		"?from=1941&turns=120": {From: 1941, Turns: 120},
	} {
		s, store := decoratedChat(t)
		store.parts = map[string]conversations.DisplayPart{goodID: {Turns: store.turns[goodID][:4], FirstSeq: 1, Earlier: true}}
		rec := getHistory(t, s, query)
		if rec.Code != http.StatusOK || !slices.Equal(store.cuts, []conversations.DisplayCut{want}) {
			t.Fatalf("%s = %d, asked the store for %+v, want %+v", query, rec.Code, store.cuts, want)
		}
		var got struct {
			FirstSeq *int  `json:"firstSeq"`
			Earlier  *bool `json:"earlier"`
			Messages []struct {
				CreatedAt string `json:"createdAt"`
				Reasoning string `json:"reasoning"`
				IsError   bool   `json:"isError"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.FirstSeq == nil || *got.FirstSeq != 1 || got.Earlier == nil || !*got.Earlier {
			t.Fatalf("%s says nothing of its place: %s", query, rec.Body.String())
		}
		if len(got.Messages) != 4 || got.Messages[0].CreatedAt != "2026-12-26T07:56:03Z" || got.Messages[3].CreatedAt != "2026-12-26T07:59:03Z" {
			t.Fatalf("%s: the times are not the turns': %s", query, rec.Body.String())
		}
		if !got.Messages[2].IsError || got.Messages[3].Reasoning != "it is a 404" {
			t.Fatalf("%s lost a decoration: %s", query, rec.Body.String())
		}
	}
}

// Only a stretch with more after it says so: every other answer keeps its bytes.
func TestHistoryStretchSaysThatMoreFollows(t *testing.T) {
	for _, more := range []bool{true, false} {
		s, store := decoratedChat(t)
		store.parts = map[string]conversations.DisplayPart{goodID: {Turns: store.turns[goodID][:1], FirstSeq: 1, Later: more}}
		body := getHistory(t, s, "?from=1&turns=60").Body.String()
		if said := strings.Contains(body, `"earlier":false,"later":true}`); said != more || strings.Contains(body, `"later"`) != more {
			t.Errorf("more follows: %t, and the answer is %s", more, body)
		}
	}
}

// A chat with no turn is a part too, and says that nothing stands before it.
func TestHistoryOfAnEmptyChatInParts(t *testing.T) {
	s, _ := decoratedChat(t)
	want := `{"type":"MESSAGES_SNAPSHOT","messages":[],"firstSeq":0,"earlier":false}` + "\n"
	if rec := getHistory(t, s, "?turns=60"); rec.Body.String() != want {
		t.Fatalf("an empty chat = %s, want %s", rec.Body.String(), want)
	}
}

func TestHistoryRefusesACutThatNamesNone(t *testing.T) {
	for _, query := range []string{
		"?before=5&from=3", "?before=-1", "?from=-1", "?turns=-60", "?turns=501", "?before=0", "?from=0", "?turns=0",
		"?turns=many", "?before=", "?from=2147483648", "?from=1.5",
	} {
		s, store := decoratedChat(t)
		if rec := getHistory(t, s, query); rec.Code != http.StatusBadRequest || len(store.cuts) != 0 {
			t.Errorf("%s = %d, the store asked %d times, want 400 and no read", query, rec.Code, len(store.cuts))
		}
	}
}

// A call that waits for the person waits in the end of a long chat too: its card needs the mark.
func TestHistoryInPartsKeepsACallWaitingForThePerson(t *testing.T) {
	s, store := decoratedChat(t)
	call := llm.ToolCall{ID: "send", Type: "function"}
	call.Function.Name = "mail_send"
	store.parts = map[string]conversations.DisplayPart{goodID: {FirstSeq: 1941, Earlier: true, Turns: []conversations.DisplayTurn{
		{Seq: 1941, ParentSeq: 1940, Message: llm.Message{Role: llm.RoleUser, Content: "send it"}},
		{Seq: 1942, ParentSeq: 1941, Message: llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}}},
		{ParentSeq: 1942, Message: llm.Message{Role: llm.RoleTool, ToolCallID: "send", Content: conversations.RecoveryToolResultContent(call)}},
	}}}
	s.SetApprovalStore(&fakeApprovalStore{pendings: []askuser.Pending{{ConversationID: goodID, ToolCallID: "send"}}})
	messages := decodeSnapshot(t, getHistory(t, s, "?turns=60"))
	if len(messages) != 2 || len(messages[1].ToolCalls) != 1 || !messages[1].ToolCalls[0].AwaitingInput {
		t.Fatalf("the waiting call = %+v, want it marked and with no result", messages)
	}
}

func decodeSnapshot(t *testing.T, rec *httptest.ResponseRecorder) []displaySnapshotMessage {
	t.Helper()
	var snap displaySnapshotEvent
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	return snap.Messages
}
