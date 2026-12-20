package providerapp

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const goferTestIdentity = "551a918c-0000-4000-8000-0000000000aa"

// removingGofer answers each DELETE with the next status, recording what it was sent.
type removingGofer struct {
	mu       sync.Mutex
	statuses []int
	seen     []string
	secrets  []string
}

func (g *removingGofer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seen = append(g.seen, r.Method+" "+r.URL.Path)
	g.secrets = append(g.secrets, r.Header.Get(goferSecretHeader))
	status := g.statuses[0]
	g.statuses = g.statuses[1:]
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"status":"whatever"}`))
}

func removingClient(t *testing.T, gofer *removingGofer) *GoferApps {
	t.Helper()
	srv := httptest.NewServer(gofer)
	t.Cleanup(srv.Close)
	return NewGoferApps(srv.URL+"/MailClient", "admin-secret")
}

func TestGoferPurgeMailboxesSendsSecretAndSubject(t *testing.T) {
	gofer := &removingGofer{statuses: []int{http.StatusAccepted, http.StatusOK}}
	client := removingClient(t, gofer)

	for range 2 {
		if err := client.PurgeMailboxes(t.Context(), goferTestIdentity); err != nil {
			t.Fatalf("PurgeMailboxes: %v", err)
		}
	}
	want := "DELETE /MailClient/instance/users/" + goferTestIdentity
	for i, seen := range gofer.seen {
		if seen != want || gofer.secrets[i] != "admin-secret" {
			t.Fatalf("Gofer saw %q with secret %q, want %q with the admin secret", seen, gofer.secrets[i], want)
		}
	}
	if len(gofer.seen) != 2 {
		t.Fatalf("Gofer was asked %d times, want 2", len(gofer.seen))
	}
}

func TestGoferPurgeMailboxesRefusalIsError(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusConflict, http.StatusInternalServerError} {
		client := removingClient(t, &removingGofer{statuses: []int{status}})
		err := client.PurgeMailboxes(t.Context(), goferTestIdentity)
		if err == nil {
			t.Fatalf("status %d: want an error", status)
		}
		if !strings.Contains(err.Error(), strconv.Itoa(status)) || strings.Contains(err.Error(), "admin-secret") {
			t.Fatalf("status %d: error %q must name the status and never the secret", status, err)
		}
	}
}
