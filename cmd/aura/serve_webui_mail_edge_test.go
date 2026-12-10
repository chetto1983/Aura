package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/webauth"
)

type mailEdgeIssuer struct {
	resource, identityID string
	calls                int
}

func (i *mailEdgeIssuer) IssueFirstPartyToken(_ context.Context, resource, identityID string) (webauth.IssuedMCPToken, error) {
	i.calls++
	i.resource, i.identityID = resource, identityID
	return webauth.IssuedMCPToken{AccessToken: "assertion-" + identityID, ExpiresAt: time.Unix(1_800_000_900, 0)}, nil
}

type mailEdgeIdentities map[string]agui.Identity

func (m mailEdgeIdentities) GetIdentityByID(_ context.Context, id string) (agui.Identity, error) {
	identity, ok := m[id]
	if !ok {
		return agui.Identity{}, errWiringNotFound
	}
	return identity, nil
}

func TestMailEdgeMintIssuesForTheEdgeAudience(t *testing.T) {
	const person, agent = "5c1f0e7a-0000-4000-8000-0000000000a1", "5c1f0e7a-0000-4000-8000-0000000000b1"
	issuer := &mailEdgeIssuer{}
	mint := newMailEdgeMint(issuer, mailEdgeIdentities{
		person: {ID: person, Kind: "user"},
		agent:  {ID: agent, Kind: "agent"},
	})
	token, expires, err := mint(t.Context(), person)
	if err != nil || token != "assertion-"+person || !expires.Equal(time.Unix(1_800_000_900, 0)) {
		t.Fatalf("mint = %q %v %v", token, expires, err)
	}
	if issuer.resource != mcp.MailEdgeAudience || issuer.identityID != person {
		t.Fatalf("issued for %q as %q", issuer.resource, issuer.identityID)
	}
	if _, _, err := mint(t.Context(), agent); !errors.Is(err, agui.ErrMailEdgeNotHuman) {
		t.Fatalf("agent identity = %v", err)
	}
	if _, _, err := mint(t.Context(), "5c1f0e7a-0000-4000-8000-0000000000c1"); err == nil || errors.Is(err, agui.ErrMailEdgeNotHuman) {
		t.Fatalf("unknown identity = %v", err)
	}
	if issuer.calls != 1 {
		t.Fatalf("issued %d times; only the person gets an assertion", issuer.calls)
	}
}

// The endpoint sits on the daemon's parent mux behind RequireAuth: without a session Aura's
// own 401 answers, which forward_auth passes back to the browser.
func TestServeHandlerMountsTheMailEdgeIdentity(t *testing.T) {
	const localID = "00000000-0000-0000-0000-000000000001"
	handler, err := newServeHandler(http.NotFoundHandler(), authulaTestDeps(localID, wiringIdentities{id: localID}),
		mcpOAuthAuthulaProvider{&fakeAuthulaProvider{}}, "")
	if err != nil {
		t.Fatal(err)
	}
	serve := func(session bool) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/api/mail/edge-identity", nil)
		if session {
			addAuthulaSession(request)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	if response := serve(false); response.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d", response.Code)
	}
	// The test's OAuth server has no token services: the handler is reached and fails closed.
	if response := serve(true); response.Code != http.StatusServiceUnavailable || response.Header().Get(agui.MailEdgeIdentityHeader) != "" {
		t.Fatalf("signed in, no token services = %d", response.Code)
	}
}
