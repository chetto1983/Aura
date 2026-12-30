package agui

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/proposals"
)

// fakeProposals keeps each identity's proposals apart, as RLS does.
type fakeProposals struct {
	items  map[string][]proposals.Item
	looked map[string]time.Time
	err    error
}

func (f *fakeProposals) Read(_ context.Context, identityID string) (proposals.Page, error) {
	return proposals.Page{Items: f.items[identityID], LookedAt: f.looked[identityID]}, f.err
}

func (f *fakeProposals) Leave(_ context.Context, identityID, id string) (bool, error) {
	before := len(f.items[identityID])
	f.items[identityID] = slices.DeleteFunc(f.items[identityID], func(i proposals.Item) bool { return i.ID == id })
	return len(f.items[identityID]) < before, f.err
}

func proposalsServer(service proposalsService) *Server {
	s := NewServer(nil, &fakeConvStore{}, ServerConfig{})
	if service != nil {
		s.SetProposals(service)
	}
	return s
}

func TestProposalsAreTheCallersAndLeaveThePage(t *testing.T) {
	until := time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC)
	// The page folds the offers by comparing this with the person's last message.
	looked := time.Date(2026, 12, 27, 6, 30, 0, 0, time.UTC)
	s := proposalsServer(&fakeProposals{looked: map[string]time.Time{"alice": looked}, items: map[string][]proposals.Item{"alice": {{
		ID: "a1", Icon: "mail", Title: "Posso rispondere", Reason: "Aspetta.", Button: "Prepara", Until: &until,
	}}}})
	get := func(identity string) string {
		rec := callFollows(s, http.MethodGet, "/api/proposals?identity=alice", identity, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET as %s: %d %s", identity, rec.Code, rec.Body.String())
		}
		return strings.TrimSpace(rec.Body.String())
	}
	leave := func(identity string) int {
		return callFollows(s, http.MethodPost, "/api/proposals/a1/leave", identity, "").Code
	}

	want := `{"items":[{"id":"a1","icon":"mail","title":"Posso rispondere","reason":"Aspetta.","button":"Prepara"}],` +
		`"lookedAt":"2026-12-27T06:30:00Z"}`
	if got := get("alice"); got != want {
		t.Fatalf("alice reads %s, want %s", got, want)
	}
	if got := get("bob"); got != `{"items":[]}` {
		t.Fatalf("bob reads %s", got)
	}
	if code := leave("bob"); code != http.StatusNotFound {
		t.Fatalf("bob leaves alice's: %d", code)
	}
	if first, second := leave("alice"), leave("alice"); first != http.StatusNoContent || second != http.StatusNotFound {
		t.Fatalf("alice leaves it: %d, then %d", first, second)
	}
	if got := get("alice"); got != `{"items":[],"lookedAt":"2026-12-27T06:30:00Z"}` {
		t.Fatalf("alice reads %s after it", got)
	}
}

func TestProposalsWithoutAServiceOrAReadableOne(t *testing.T) {
	broken := &fakeProposals{items: map[string][]proposals.Item{}, err: errors.New("dial tcp: secret@example.com refused")}
	for _, c := range []struct {
		service proposalsService
		want    int
	}{{nil, http.StatusServiceUnavailable}, {broken, http.StatusInternalServerError}} {
		for method, target := range map[string]string{http.MethodGet: "/api/proposals", http.MethodPost: "/api/proposals/a1/leave"} {
			rec := callFollows(proposalsServer(c.service), method, target, "alice", "")
			if rec.Code != c.want || strings.Contains(rec.Body.String(), "example.com") {
				t.Errorf("%s %s: %d %s, want %d", method, target, rec.Code, rec.Body.String(), c.want)
			}
		}
	}
}
