package main

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/mcp"
)

// mailEdgeIdentityRoute is Caddy's forward_auth target for /MailClient/* (caddy/Caddyfile).
const mailEdgeIdentityRoute = "GET " + agui.MailEdgeIdentityPath

type mailEdgeIdentityLookup interface {
	GetIdentityByID(ctx context.Context, id string) (agui.Identity, error)
}

// registerMailEdgeRoute mounts the endpoint only where Aura is an authorization server: without
// one there is no key to sign the assertion with, and the route falls to the API 404.
func registerMailEdgeRoute(mux *http.ServeMux, auth agui.AuthDeps, provider credentialProvider) {
	configured, ok := provider.(mcpOAuthProvider)
	if !ok || configured.MCPOAuth() == nil || auth.Identities == nil {
		return
	}
	mux.Handle(mailEdgeIdentityRoute, agui.NewMailEdgeIdentityHandler(newMailEdgeMint(configured.MCPOAuth(), auth.Identities)))
}

func newMailEdgeMint(issuer firstPartyTokenIssuer, identities mailEdgeIdentityLookup) func(context.Context, string) (string, time.Time, error) {
	return func(ctx context.Context, identityID string) (string, time.Time, error) {
		identity, err := identities.GetIdentityByID(ctx, identityID)
		if err != nil {
			return "", time.Time{}, fmt.Errorf("mail edge: identity %s: %w", identityID, err)
		}
		if identity.Kind != "user" {
			return "", time.Time{}, agui.ErrMailEdgeNotHuman
		}
		issued, err := issuer.IssueFirstPartyToken(ctx, mcp.MailEdgeAudience, identityID)
		if err != nil {
			return "", time.Time{}, err
		}
		return issued.AccessToken, issued.ExpiresAt, nil
	}
}
