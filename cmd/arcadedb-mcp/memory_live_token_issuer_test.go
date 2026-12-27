//go:build arcadedb_integration

package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v4/jwa"
	"github.com/lestrrat-go/jwx/v4/jwk"
	"github.com/lestrrat-go/jwx/v4/jwt"
)

const liveTokenIssuerName = "https://issuer.example"

// liveTokenIssuer signs tokens for the live tests and serves the key that verifies them, so
// each identity reaches its database through the production verifier.
type liveTokenIssuer struct {
	private jwk.Key
	keys    *httptest.Server
}

func newLiveTokenIssuer(t *testing.T) *liveTokenIssuer {
	t.Helper()
	_, privateRaw, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	private, err := jwk.Import[jwk.Key](privateRaw)
	if err != nil {
		t.Fatal(err)
	}
	if err := private.Set(jwk.KeyIDKey, "test-key"); err != nil {
		t.Fatal(err)
	}
	if err := private.Set(jwk.AlgorithmKey, jwa.EdDSA()); err != nil {
		t.Fatal(err)
	}
	public, err := private.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	set := jwk.NewSet()
	if err := set.AddKey(public); err != nil {
		t.Fatal(err)
	}
	keys := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(set)
	}))
	t.Cleanup(keys.Close)
	return &liveTokenIssuer{private: private, keys: keys}
}

func (i *liveTokenIssuer) token(t *testing.T, audience, identity string) string {
	t.Helper()
	token := jwt.New()
	for name, value := range map[string]any{
		"iss": liveTokenIssuerName, "aud": audience, "sub": identity,
		"scope": defaultOAuthScope, "exp": time.Now().Add(time.Hour),
	} {
		if err := token.Set(name, value); err != nil {
			t.Fatal(err)
		}
	}
	signed, err := jwt.Sign(token, jwt.WithKey(jwa.EdDSA(), i.private))
	if err != nil {
		t.Fatal(err)
	}
	return string(signed)
}
