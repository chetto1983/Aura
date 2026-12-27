//go:build crm_oracle

// Package oracle records what Relaticle answers, for the Go service that takes its place
// (docs/superpowers/specs/2026-12-27-crm-go-design.md, section 9). scripts/crm_oracle.sh runs it.
package oracle

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v4/jwa"
	"github.com/lestrrat-go/jwx/v4/jwk"
	"github.com/lestrrat-go/jwx/v4/jwt"
)

const tokenScope = "mcp:tools"

// issuer signs the tokens `aura serve` would (internal/webauth/mcp_token_service.go), and publishes
// its one key where the container looks for Aura's.
type issuer struct {
	name, audience string
	private        jwk.Key
}

func startIssuer(t *testing.T, name, listen, audience string) *issuer {
	t.Helper()
	_, raw, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	private, err := jwk.Import[jwk.Key](raw)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]any{jwk.KeyIDKey: "crm-oracle", jwk.AlgorithmKey: jwa.EdDSA()} {
		if err := private.Set(key, value); err != nil {
			t.Fatal(err)
		}
	}
	public, err := private.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	set := jwk.NewSet()
	if err := set.AddKey(public); err != nil {
		t.Fatal(err)
	}
	keys, err := json.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", listen)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(keys)
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return &issuer{name: name, audience: audience, private: private}
}

func (i *issuer) token(t *testing.T, p person) string {
	t.Helper()
	token := jwt.New()
	now := time.Now()
	for name, value := range map[string]any{
		"iss": i.name, "aud": i.audience, "sub": p.Subject, "scope": tokenScope,
		"iat": now, "exp": now.Add(2 * time.Hour), "email": p.Email, "name": p.Name,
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
