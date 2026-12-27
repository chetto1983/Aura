//go:build arcadedb_integration

package main

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/mcpresource/issuertest"
)

const liveTokenIssuerName = "https://issuer.example"

// liveTokenIssuer signs tokens for the live tests and serves the key that verifies them, so
// each identity reaches its database through the production verifier.
type liveTokenIssuer struct {
	signer *issuertest.Issuer
	keys   *httptest.Server
}

func newLiveTokenIssuer(t *testing.T) *liveTokenIssuer {
	t.Helper()
	signer := issuertest.New(t)
	keys := httptest.NewServer(signer)
	t.Cleanup(keys.Close)
	return &liveTokenIssuer{signer: signer, keys: keys}
}

func (i *liveTokenIssuer) token(t *testing.T, audience, identity string) string {
	t.Helper()
	return i.signer.Sign(t, map[string]any{
		"iss": liveTokenIssuerName, "aud": audience, "sub": identity,
		"scope": defaultOAuthScope, "exp": time.Now().Add(time.Hour),
	})
}
