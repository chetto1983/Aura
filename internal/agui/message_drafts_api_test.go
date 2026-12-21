package agui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/runner"
)

type messageDraftAPIRunner struct {
	*scriptedRunner
	drafts       []messagedrafts.Draft
	listOwner    string
	resolveOwner string
	resolveID    string
	action       string
	overrides    json.RawMessage
}

func (f *messageDraftAPIRunner) ListMessageDrafts(ctx context.Context, _ string) ([]messagedrafts.Draft, error) {
	f.listOwner = identityctx.IdentityID(ctx)
	return f.drafts, nil
}

func (f *messageDraftAPIRunner) ResolveMessageDraft(ctx context.Context, id, action string, overrides json.RawMessage) (runner.MessageDraftResolution, error) {
	f.resolveOwner = identityctx.IdentityID(ctx)
	f.resolveID, f.action, f.overrides = id, action, overrides
	return runner.MessageDraftResolution{Status: messagedrafts.StatusSent, Directive: runner.ResolveDirective{Outcome: runner.OutcomeContinue}}, nil
}

func TestMessageDraftAPIReviewProjectionAndResolve(t *testing.T) {
	conversationID := "11111111-1111-4111-8111-111111111111"
	draftID := "22222222-2222-4222-8222-222222222222"
	fake := &messageDraftAPIRunner{scriptedRunner: &scriptedRunner{}, drafts: []messagedrafts.Draft{{
		ID: draftID, ConversationID: conversationID, Target: messagedrafts.Target{Recipe: "recipe:whatsapp", Tool: "send_message"},
		RegisteredToolName: "whatsapp__send_message",
		OriginalArgs:       json.RawMessage(`{"recipient":"10000000000","message":"Private body"}`),
		Status:             messagedrafts.StatusPending, ExpiresAt: time.Now().Add(time.Hour),
	}}}
	server := NewServer(fake, &fakeConvStore{known: map[string]bool{conversationID: true}}, ServerConfig{})
	handler := server.Mux()

	list := httptest.NewRecorder()
	handler.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/api/message-drafts?conversation_id="+conversationID, nil))
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), "Private body") || fake.listOwner != localIdentityID ||
		strings.Contains(list.Body.String(), "whatsapp__send_message") {
		t.Fatalf("review list projection failed: code=%d body=%s owner=%q", list.Code, list.Body.String(), fake.listOwner)
	}

	resolve := httptest.NewRecorder()
	handler.ServeHTTP(resolve, httptest.NewRequest(http.MethodPost, "/api/message-drafts/"+draftID+"/resolve",
		strings.NewReader(`{"action":"send","overrides":{"recipient":"20000000000","message":"Edited"}}`)))
	if resolve.Code != http.StatusOK || fake.resolveOwner != localIdentityID || fake.resolveID != draftID || fake.action != "send" ||
		!strings.Contains(string(fake.overrides), "20000000000") || !strings.Contains(resolve.Body.String(), `"status":"sent"`) {
		t.Fatalf("review resolution failed: code=%d body=%s", resolve.Code, resolve.Body.String())
	}
}

func TestMessageDraftAPIRejectsInvalidOrForeignRequests(t *testing.T) {
	known := "11111111-1111-4111-8111-111111111111"
	server := NewServer(&messageDraftAPIRunner{scriptedRunner: &scriptedRunner{}}, &fakeConvStore{known: map[string]bool{known: true}}, ServerConfig{})
	handler := server.Mux()
	cases := []struct {
		method, path, body string
		want               int
	}{
		{http.MethodGet, "/api/message-drafts?conversation_id=invalid", "", http.StatusNotFound},
		{http.MethodGet, "/api/message-drafts?conversation_id=22222222-2222-4222-8222-222222222222", "", http.StatusNotFound},
		{http.MethodPost, "/api/message-drafts/invalid/resolve", `{"action":"send"}`, http.StatusNotFound},
		{http.MethodPost, "/api/message-drafts/22222222-2222-4222-8222-222222222222/resolve", `{"action":"cancel"}`, http.StatusBadRequest},
		{http.MethodPost, "/api/message-drafts/22222222-2222-4222-8222-222222222222/resolve", `{"action":"decline","overrides":{}}`, http.StatusBadRequest},
		{http.MethodPost, "/api/message-drafts/22222222-2222-4222-8222-222222222222/resolve", `{"action":"send","unexpected":true}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if response.Code != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, response.Code, tc.want)
		}
	}
}

// The card says when a scheduled message goes out; an immediate one has no time to show.
func TestAScheduledDraftCarriesItsSendTime(t *testing.T) {
	sendAt := time.Date(2030, 1, 2, 9, 30, 0, 0, time.UTC)
	draft := messagedrafts.Draft{
		ID: "d", Target: messagedrafts.Target{Recipe: "recipe:whatsapp", Tool: "send_message"},
		Status: messagedrafts.StatusPending, ExpiresAt: sendAt.Add(15 * time.Minute), SendAt: sendAt,
		OriginalArgs: json.RawMessage(`{"recipient":"10000000000","message":"hi"}`),
	}
	raw, err := json.Marshal(projectMessageDraft(draft))
	if err != nil || !strings.Contains(string(raw), `"send_at":"2030-01-02T09:30:00Z"`) {
		t.Fatalf("scheduled projection = %s, %v", raw, err)
	}
	draft.SendAt = time.Time{}
	raw, _ = json.Marshal(projectMessageDraft(draft))
	if strings.Contains(string(raw), "send_at") {
		t.Fatalf("immediate projection = %s, want no send_at", raw)
	}
}

// The retired PIM's email drafts stay in aura.message_drafts as history. One that reaches the list
// projects as any draft does, with no channel or sender, and the WhatsApp one projects the same way.
func TestADraftProjectsWithNoChannelOrSender(t *testing.T) {
	for _, draft := range []messagedrafts.Draft{{
		ID: "d", Target: messagedrafts.Target{Recipe: "recipe:calendar", Tool: "send_email"},
		Status: messagedrafts.StatusPending, ExpiresAt: time.Now().Add(time.Hour),
		OriginalArgs: json.RawMessage(`{"accountId":"448ddbe1__personale","to":["a@example.com"]}`),
	}, {
		ID: "w", Target: messagedrafts.Target{Recipe: "recipe:whatsapp", Tool: "send_message"},
		Status: messagedrafts.StatusPending, ExpiresAt: time.Now().Add(time.Hour),
		OriginalArgs: json.RawMessage(`{"recipient":"10000000000","message":"hi"}`),
	}} {
		raw, err := json.Marshal(projectMessageDraft(draft))
		if err != nil || strings.Contains(string(raw), "channel") || strings.Contains(string(raw), "sender") ||
			!strings.Contains(string(raw), `"status":"pending"`) {
			t.Fatalf("%s projection = %s, %v", draft.Target.Recipe, raw, err)
		}
	}
}

type pendingDraftAPIRunner struct {
	*messageDraftAPIRunner
	pending      []messagedrafts.Draft
	pendingErr   error
	pendingOwner string
	limit        int
}

func (f *pendingDraftAPIRunner) ListPendingMessageDraftsForIdentity(ctx context.Context, limit int) ([]messagedrafts.Draft, error) {
	f.pendingOwner, f.limit = identityctx.IdentityID(ctx), limit
	return f.pending, f.pendingErr
}

func TestHandleListPendingMessageDrafts(t *testing.T) {
	get := func(run Runner, path string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		NewServer(run, &fakeConvStore{}, ServerConfig{}).Mux().ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		return response
	}
	whatsApp := messagedrafts.Target{Recipe: "recipe:whatsapp", Tool: "send_message"}
	fake := &pendingDraftAPIRunner{messageDraftAPIRunner: &messageDraftAPIRunner{scriptedRunner: &scriptedRunner{}}, pending: []messagedrafts.Draft{{
		ID: "d-live", ConversationID: "conv-a", Target: whatsApp, RegisteredToolName: "whatsapp__send_message",
		OriginalArgs: json.RawMessage(`{"recipient":"10000000000","message":"Private body"}`),
		Status:       messagedrafts.StatusPending, ExpiresAt: time.Now().Add(time.Hour),
	}, {
		ID: "d-late", ConversationID: "conv-b", Target: whatsApp,
		OriginalArgs: json.RawMessage(`{"recipient":"20000000000","message":"Late"}`),
		Status:       messagedrafts.StatusPending, ExpiresAt: time.Now().Add(-time.Second),
	}}}

	response := get(fake, "/api/message-drafts/pending")
	var items []messageDraftItem
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil || response.Code != http.StatusOK {
		t.Fatalf("pending list = %d %s, %v", response.Code, response.Body.String(), err)
	}
	if len(items) != 2 || items[0].ID != "d-live" || items[0].ConversationID != "conv-a" || items[0].Status != messagedrafts.StatusPending ||
		string(items[0].Arguments) != `{"message":"Private body","recipient":"10000000000"}` || items[1].Status != messagedrafts.StatusExpired ||
		strings.Contains(response.Body.String(), "whatsapp__send_message") || fake.pendingOwner != localIdentityID || fake.limit != defaultApprovalsLimit {
		t.Fatalf("pending projection = %s, owner %q, limit %d", response.Body.String(), fake.pendingOwner, fake.limit)
	}

	fake.pending = nil
	if response := get(fake, "/api/message-drafts/pending?limit=-3"); response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != "[]" ||
		fake.limit != defaultApprovalsLimit {
		t.Fatalf("empty list = %d %q with limit %d", response.Code, response.Body.String(), fake.limit)
	}
	if get(fake, "/api/message-drafts/pending?limit=7"); fake.limit != 7 {
		t.Fatalf("limit = %d, want 7", fake.limit)
	}
	fake.pendingErr = messagedrafts.ErrUnavailable
	if response := get(fake, "/api/message-drafts/pending"); response.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable review = %d, want 503", response.Code)
	}
	fake.pendingErr = errors.New("store down")
	if response := get(fake, "/api/message-drafts/pending"); response.Code != http.StatusInternalServerError || strings.Contains(response.Body.String(), "[") {
		t.Fatalf("store failure = %d %q, want 500 and no list", response.Code, response.Body.String())
	}
	if response := get(fake.messageDraftAPIRunner, "/api/message-drafts/pending"); response.Code != http.StatusServiceUnavailable {
		t.Fatalf("runner without the read = %d, want 503", response.Code)
	}
}
