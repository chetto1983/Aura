// Package issuertest signs tokens as Aura's authorization server would, for the tests of the servers
// that accept them (internal/mcpresource).
package issuertest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/lestrrat-go/jwx/v4/jwa"
	"github.com/lestrrat-go/jwx/v4/jwk"
	"github.com/lestrrat-go/jwx/v4/jwt"
)

// Issuer holds one signing key of its own. As an http.Handler it answers with the public half, where
// a verifier fetches its issuer's keys.
type Issuer struct {
	private jwk.Key
	keys    []byte
}

// New makes an Issuer with a fresh key.
func New(t testing.TB) *Issuer {
	t.Helper()
	_, raw, err := ed25519.GenerateKey(rand.Reader)
	must(t, err)
	private, err := jwk.Import[jwk.Key](raw)
	must(t, err)
	must(t, private.Set(jwk.KeyIDKey, "test-key"))
	must(t, private.Set(jwk.AlgorithmKey, jwa.EdDSA()))
	public, err := private.PublicKey()
	must(t, err)
	set := jwk.NewSet()
	must(t, set.AddKey(public))
	keys, err := json.Marshal(set)
	must(t, err)
	return &Issuer{private: private, keys: keys}
}

// ServeHTTP answers with the key set.
func (i *Issuer) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(i.keys)
}

// Sign is a token that says exactly these claims.
func (i *Issuer) Sign(t testing.TB, claims map[string]any) string {
	t.Helper()
	token := jwt.New()
	for name, value := range claims {
		must(t, token.Set(name, value))
	}
	signed, err := jwt.Sign(token, jwt.WithKey(jwa.EdDSA(), i.private))
	must(t, err)
	return string(signed)
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
