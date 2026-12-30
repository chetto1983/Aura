package agui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/mailfollow"
)

// fakeMailFollows keeps each identity's rows apart, as RLS does.
type fakeMailFollows struct {
	rows     map[string][]mailfollow.Follow
	listErr  error
	err      error
	answered []mailfollow.Action
}

func (f *fakeMailFollows) List(_ context.Context, identityID string, closedSince time.Time) ([]mailfollow.Follow, error) {
	var out []mailfollow.Follow
	for _, row := range f.rows[identityID] {
		if row.State == mailfollow.StateOpen || row.ChangedAt.After(closedSince) {
			out = append(out, row)
		}
	}
	return out, f.listErr
}

func (f *fakeMailFollows) Answer(_ context.Context, identityID string, id int64, a mailfollow.Action) (mailfollow.Follow, error) {
	if f.err != nil {
		return mailfollow.Follow{}, f.err
	}
	i := slices.IndexFunc(f.rows[identityID], func(r mailfollow.Follow) bool { return r.ID == id })
	if i < 0 {
		return mailfollow.Follow{}, mailfollow.ErrUnknown
	}
	f.answered = append(f.answered, a)
	return f.rows[identityID][i], nil
}

type failingConvStore struct{ *fakeConvStore }

func (failingConvStore) GetForIdentity(context.Context, string, string) (conversations.Conversation, error) {
	return conversations.Conversation{}, errors.New("database down: secret@example.com")
}

func followRow(id int64, state mailfollow.State, changed time.Time) mailfollow.Follow {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		panic(err)
	}
	return mailfollow.Follow{
		ID: id, State: state, Counterpart: "Marco", Subject: "Offerta", ChangedAt: changed.In(rome),
		AnchorAt: time.Date(2026, 12, 21, 0, 30, 0, 0, rome), Deadline: time.Date(2026, 12, 25, 20, 30, 0, 123456000, rome),
	}
}

const followConv = "11111111-1111-4111-8111-111111111111"

func followServer(follows mailFollows, conv ConversationStore) *Server {
	s := NewServer(nil, conv, ServerConfig{})
	if follows != nil {
		s.SetMailFollows(follows)
	}
	return s
}

func callFollows(s *Server, method, target, identity, body string) *httptest.ResponseRecorder {
	req := withPrincipal(httptest.NewRequest(method, target, strings.NewReader(body)), identity)
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, req)
	return rec
}

func listedFollows(t *testing.T, rec *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	var out []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out == nil {
		t.Fatalf("body %s: %v", rec.Body.String(), err)
	}
	return out
}

func TestListFollowsIsTheCallersOnly(t *testing.T) {
	row := followRow(7, mailfollow.StateOpen, time.Now())
	row.Origin = followConv
	follows := &fakeMailFollows{rows: map[string][]mailfollow.Follow{"alice": {row}}}
	s := followServer(follows, &fakeConvStore{known: map[string]bool{followConv: true}})

	rec := callFollows(s, http.MethodGet, "/api/mail-follows?identity=alice", "bob", "")
	if rec.Code != http.StatusOK || len(listedFollows(t, rec)) != 0 {
		t.Fatalf("bob sees %d %s", rec.Code, rec.Body.String())
	}
	got := listedFollows(t, callFollows(s, http.MethodGet, "/api/mail-follows", "alice", ""))
	want := map[string]any{
		"id": float64(7), "state": "open", "counterpart": "Marco", "subject": "Offerta",
		"deadline": "2026-12-25T19:30:00Z", "changed_at": row.ChangedAt.UTC().Format(time.RFC3339),
		"conversation_id": followConv,
		// The days are those of the person's zone, and the reminder comes in working hours.
		"sent_on": "2026-12-21", "remind_on": "2026-12-28",
	}
	if len(got) != 1 || len(got[0]) != len(want) {
		t.Fatalf("rows %v", got)
	}
	for key, value := range want {
		if got[0][key] != value {
			t.Errorf("%s = %v, want %v", key, got[0][key], value)
		}
	}
	// Bob pressing Alice's number is answered as an unknown number is, and nothing is applied.
	foreign := callFollows(s, http.MethodPost, "/api/mail-follows/7/answer", "bob", `{"action":"drop"}`)
	unknown := callFollows(s, http.MethodPost, "/api/mail-follows/99/answer", "bob", `{"action":"drop"}`)
	if foreign.Code != http.StatusConflict || foreign.Code != unknown.Code || foreign.Body.String() != unknown.Body.String() ||
		len(follows.answered) != 0 {
		t.Fatalf("foreign %d %s, unknown %d %s", foreign.Code, foreign.Body.String(), unknown.Code, unknown.Body.String())
	}
}

// Every one Aura still keeps, the stopped ones too: a message in the chat shows what became of the
// mail it is about, however long ago. The panel shows fewer (web/src/activity/WaitingSection.tsx).
func TestListFollowsHoldsEveryStateAMessageCanAskAbout(t *testing.T) {
	old := time.Now().Add(-10 * 24 * time.Hour)
	rows := []mailfollow.Follow{
		followRow(1, mailfollow.StateOpen, old), followRow(2, mailfollow.StateExpired, old),
		followRow(3, mailfollow.StateAnswered, old), followRow(4, mailfollow.StateUndelivered, old),
		followRow(5, mailfollow.StateDropped, old),
	}
	s := followServer(&fakeMailFollows{rows: map[string][]mailfollow.Follow{"alice": rows}}, &fakeConvStore{})
	var ids []float64
	for _, row := range listedFollows(t, callFollows(s, http.MethodGet, "/api/mail-follows", "alice", "")) {
		ids = append(ids, row["id"].(float64))
		if value, ok := row["conversation_id"]; !ok || value != nil {
			t.Errorf("a row without an origin: conversation_id %v, present %v", value, ok)
		}
	}
	if !slices.Equal(ids, []float64{1, 2, 3, 4, 5}) {
		t.Fatalf("listed %v", ids)
	}
}

// The panel and the message name a mail with the same words, cut alike.
func TestAFollowIsNamedAsItsMessageNamesIt(t *testing.T) {
	row := followRow(7, mailfollow.StateExpired, time.Now())
	row.Counterpart, row.Subject = strings.Repeat("è", 200), strings.Repeat("x", 200)
	s := followServer(&fakeMailFollows{rows: map[string][]mailfollow.Follow{"alice": {row}}}, &fakeConvStore{})
	got := listedFollows(t, callFollows(s, http.MethodGet, "/api/mail-follows", "alice", ""))[0]
	if got["counterpart"] != mailfollow.Name(row.Counterpart) || got["subject"] != mailfollow.Title(row.Subject) {
		t.Fatalf("row %v", got)
	}
}

func TestFollowsOfAGoneConversationHaveNoLink(t *testing.T) {
	row := followRow(7, mailfollow.StateOpen, time.Now())
	row.Origin = followConv
	follows := &fakeMailFollows{rows: map[string][]mailfollow.Follow{"alice": {row}}}
	s := followServer(follows, &fakeConvStore{})
	if got := listedFollows(t, callFollows(s, http.MethodGet, "/api/mail-follows", "alice", "")); got[0]["conversation_id"] != nil {
		t.Fatalf("rows %v", got)
	}
	rec := callFollows(s, http.MethodPost, "/api/mail-follows/7/answer", "alice", `{"action":"later"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"conversation_id":null`) {
		t.Fatalf("answer %d %s", rec.Code, rec.Body.String())
	}
}

// A conversation that cannot be looked up costs its row the link, and nothing else: the list is read,
// and a choice already saved is not reported as failed.
func TestAFailedConversationLookupCostsAFollowOnlyItsLink(t *testing.T) {
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	row := followRow(7, mailfollow.StateOpen, time.Now())
	row.Origin = followConv
	follows := &fakeMailFollows{rows: map[string][]mailfollow.Follow{"alice": {row}}}
	s := followServer(follows, failingConvStore{&fakeConvStore{}})

	rec := callFollows(s, http.MethodGet, "/api/mail-follows", "alice", "")
	if got := listedFollows(t, rec); rec.Code != http.StatusOK || len(got) != 1 || got[0]["conversation_id"] != nil {
		t.Fatalf("list %d %s", rec.Code, rec.Body.String())
	}
	rec = callFollows(s, http.MethodPost, "/api/mail-follows/7/answer", "alice", `{"action":"drop"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"conversation_id":null`) || len(follows.answered) != 1 {
		t.Fatalf("answer %d %s", rec.Code, rec.Body.String())
	}
	log := logged.String()
	if !strings.Contains(log, "follow_id=7") || strings.Contains(log, "example.com") || strings.Contains(log, "Offerta") {
		t.Fatalf("log %q", log)
	}
}

func TestAnswerFollowAppliesTheThreeChoices(t *testing.T) {
	follows := &fakeMailFollows{rows: map[string][]mailfollow.Follow{"alice": {followRow(7, mailfollow.StateOpen, time.Now())}}}
	s := followServer(follows, &fakeConvStore{})
	for _, action := range []string{"drop", "later", "continue"} {
		rec := callFollows(s, http.MethodPost, "/api/mail-follows/7/answer", "alice", `{"action":"`+action+`"}`)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":7`) {
			t.Errorf("%s: %d %s", action, rec.Code, rec.Body.String())
		}
	}
	want := []mailfollow.Action{mailfollow.ActionDrop, mailfollow.ActionLater, mailfollow.ActionContinue}
	if !slices.Equal(follows.answered, want) {
		t.Fatalf("applied %q", follows.answered)
	}
}

func TestAnswerFollowConflictIsNotAvailable(t *testing.T) {
	s := followServer(&fakeMailFollows{err: mailfollow.ErrUnknown}, &fakeConvStore{})
	rec := callFollows(s, http.MethodPost, "/api/mail-follows/7/answer", "alice", `{"action":"drop"}`)
	if rec.Code != http.StatusConflict || strings.TrimSpace(rec.Body.String()) != `{"error":"Non più disponibile"}` {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestAnswerFollowRefusesAForgedRequest(t *testing.T) {
	follows := &fakeMailFollows{rows: map[string][]mailfollow.Follow{"alice": {followRow(7, mailfollow.StateOpen, time.Now())}}}
	s := followServer(follows, &fakeConvStore{})
	for _, c := range []struct{ id, body string }{
		{"0", `{"action":"drop"}`}, {"-1", `{"action":"drop"}`}, {"x", `{"action":"drop"}`},
		{"+7", `{"action":"drop"}`}, {"07", `{"action":"drop"}`}, {"9223372036854775808", `{"action":"drop"}`},
		{"7", ``}, {"7", `{}`}, {"7", `{"action":"prepare"}`}, {"7", `{"action":"DROP"}`}, {"7", `not json`},
		{"7", `{"action":"drop","also":1}`}, {"7", `{"action":"drop"}{"action":"drop"}`},
		{"7", `{"action":"drop"}` + strings.Repeat(" ", 1024)},
	} {
		rec := callFollows(s, http.MethodPost, "/api/mail-follows/"+c.id+"/answer", "alice", c.body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("id %q body %.60q: %d", c.id, c.body, rec.Code)
		}
	}
	if len(follows.answered) != 0 {
		t.Fatalf("applied %q", follows.answered)
	}
}

func TestMailFollowsWithoutAStoreOrAReadableOne(t *testing.T) {
	off := followServer(nil, &fakeConvStore{})
	down := errors.New("dial tcp: secret@example.com refused")
	broken := followServer(&fakeMailFollows{listErr: down, err: down}, &fakeConvStore{})
	for _, c := range []struct {
		s      *Server
		method string
		target string
		want   int
	}{
		{off, http.MethodGet, "/api/mail-follows", http.StatusServiceUnavailable},
		{off, http.MethodPost, "/api/mail-follows/7/answer", http.StatusServiceUnavailable},
		{broken, http.MethodGet, "/api/mail-follows", http.StatusInternalServerError},
		{broken, http.MethodPost, "/api/mail-follows/7/answer", http.StatusInternalServerError},
	} {
		rec := callFollows(c.s, c.method, c.target, "alice", `{"action":"drop"}`)
		if rec.Code != c.want || strings.Contains(rec.Body.String(), "example.com") {
			t.Errorf("%s %s: %d %s", c.method, c.target, rec.Code, rec.Body.String())
		}
	}
}
