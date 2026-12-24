package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/mcpoauth"
)

// A probe only looks: at a 401 it reports that an authorization is wanted, and asks for none of
// the documents that lead to registering a client or opening a consent.
func TestProbeOfAServerAskingForAuthorizationOnlyLooks(t *testing.T) {
	stores := map[string]GrantStore{"no grant store": nil, "no grant": &fakeStore{loadErr: mcpoauth.ErrNoGrant}}
	for name, store := range stores {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			var others []string
			var base string
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/mcp" {
					mu.Lock()
					others = append(others, r.Method+" "+r.URL.Path)
					mu.Unlock()
					http.NotFound(w, r)
					return
				}
				w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base+`/.well-known/oauth-protected-resource/mcp"`)
				w.WriteHeader(http.StatusUnauthorized)
			}))
			t.Cleanup(ts.Close)
			base = ts.URL
			server := ManagedServer{Type: ServerTypeStreamableHTTP, URL: base + "/mcp"}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()

			res := ProbeServerWithOptions(ctx, "linear", server, RuntimeEgressPolicy(false, server),
				SessionOptions{OAuth: OAuthOptions{Store: store}})

			if res.OK || !res.AuthRequired {
				t.Errorf("OK %v, AuthRequired %v (%s); want an authorization wanted", res.OK, res.AuthRequired, res.Err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(others) != 0 {
				t.Errorf("a look also sent %v", others)
			}
		})
	}
}

func TestProbeOfADeadServerWantsNoAuthorization(t *testing.T) {
	ts := httptest.NewServer(http.NotFoundHandler())
	ts.Close()
	server := ManagedServer{Type: ServerTypeStreamableHTTP, URL: ts.URL + "/mcp"}
	if res := probeServer(context.Background(), "gone", server); res.OK || res.AuthRequired {
		t.Errorf("OK %v, AuthRequired %v; want a plain failure", res.OK, res.AuthRequired)
	}
}
