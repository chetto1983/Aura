package agui

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/providerapp"
)

const goferAdminSecret = "gofer-admin-secret"

// goferInstance is Gofer's instance route: it records every app handed to it and answers status.
type goferInstance struct {
	*httptest.Server
	mu     sync.Mutex
	status int
	puts   []goferPut
}

type goferPut struct {
	path, secret string
	body         map[string]string
}

func newGoferInstance(t *testing.T) *goferInstance {
	t.Helper()
	g := &goferInstance{status: http.StatusNoContent}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		g.mu.Lock()
		defer g.mu.Unlock()
		if r.Method == http.MethodPut {
			g.puts = append(g.puts, goferPut{r.URL.Path, r.Header.Get("X-Gofer-Admin-Secret"), body})
		}
		w.WriteHeader(g.status)
	}))
	t.Cleanup(g.Close)
	return g
}

func (g *goferInstance) received() []goferPut {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]goferPut(nil), g.puts...)
}

func TestASavedAppIsPushedToGoferUnderItsNewRoute(t *testing.T) {
	gofer := newGoferInstance(t)
	apps := &fakeProviderApps{apps: googleApp()}
	srv := providerAppsServer(apps, adminOf(providerAppsCaller), func(s *Server) {
		s.SetGoferProviderApps(providerapp.NewGoferApps(gofer.URL+"/MailClient/", goferAdminSecret))
	})
	defer srv.Close()

	// The Google save keeps the stored secret, so it carries none: Gofer must still get it.
	for provider, body := range map[string]string{
		"google":       `{"clientId":"g-cid"}`,
		"microsoft365": `{"clientId":"m-cid","tenantId":"organizations"}`,
		"outlook.com":  `{"clientId":"o-cid"}`,
	} {
		if code, raw := putProvider(t, srv, provider, body); code != http.StatusOK {
			t.Fatalf("PUT %s = %d %s", provider, code, raw)
		}
	}
	if stored := apps.apps[providerapp.Google]; stored.ClientSecret != "g-secret" || !stored.SecretSet {
		t.Fatalf("the keep-secret save lost the stored secret: %+v", stored)
	}
	want := map[string]map[string]string{
		"/MailClient/instance/providers/google":       {"client_id": "g-cid", "client_secret": "g-secret", "tenant": ""},
		"/MailClient/instance/providers/microsoft365": {"client_id": "m-cid", "client_secret": "", "tenant": "organizations"},
		"/MailClient/instance/providers/outlook.com":  {"client_id": "o-cid", "client_secret": "", "tenant": "consumers"},
	}
	puts := gofer.received()
	if len(puts) != len(want) {
		t.Fatalf("Gofer got %d apps, want %d: %+v", len(puts), len(want), puts)
	}
	for _, put := range puts {
		if put.secret != goferAdminSecret || !maps.Equal(put.body, want[put.path]) {
			t.Fatalf("Gofer got %+v", put)
		}
	}

	// A refused save hands Gofer nothing.
	if code, _ := putProvider(t, srv, "google", `{"clientId":"other-cid"}`); code != http.StatusBadRequest {
		t.Fatalf("keep-secret save of a new client = %d, want 400", code)
	}
	// Gofer refusing the app does not undo the save, which already stands.
	gofer.mu.Lock()
	gofer.status = http.StatusServiceUnavailable
	gofer.mu.Unlock()
	if code, raw := putProvider(t, srv, "google", `{"clientId":"g2","clientSecret":"s2"}`); code != http.StatusOK || apps.apps["google"].ClientID != "g2" {
		t.Fatalf("save while Gofer refuses = %d %s", code, raw)
	}
	if got := len(gofer.received()); got != len(want)+1 {
		t.Fatalf("Gofer was asked %d times, want %d", got, len(want)+1)
	}
}
