package agui

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// idempotency_password.go keeps sign-in passwords out of the idempotency ledger (amendment A9):
// the ledger's fingerprint is a plain SHA-256 of the request, so a password inside it could be
// recovered from Postgres by guessing. Each top-level password field is replaced by its HMAC under
// the server-derived key before the intent is fingerprinted; the handler still reads the real body.

var errNoIdempotencySecretKey = errors.New("no key to hide a secret field")

// passwordBodyFields are the request fields that carry a sign-in password: the change's two and
// the reset's one.
var passwordBodyFields = []string{"current_password", "new_password", "password"}

// passwordMutationMeta is httpMutationMeta for a route whose body carries a sign-in password.
func passwordMutationMeta(normalizer string) mutationRouteMeta {
	meta := httpMutationMeta(normalizer)
	meta.HidesPasswords = true
	return meta
}

// normalizePasswordMutation is normalizeHTTPMutation with each passwordBodyFields value replaced
// by base64(HMAC-SHA256(key, value)). Without a key it fails: an empty HMAC key is a plain hash.
func normalizePasswordMutation(key []byte) func(*http.Request, mutationRouteMeta) (httpMutationIntent, error) {
	return func(r *http.Request, meta mutationRouteMeta) (httpMutationIntent, error) {
		if len(key) == 0 {
			return httpMutationIntent{}, errNoIdempotencySecretKey
		}
		intent, err := normalizeHTTPMutation(r, meta)
		if err != nil || len(intent.Body) == 0 {
			return intent, err
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(intent.Body, &fields); err != nil {
			return httpMutationIntent{}, errors.New("mutation body is not a JSON object")
		}
		for name, raw := range fields {
			if !isPasswordBodyField(name) {
				continue
			}
			var password string
			if err := json.Unmarshal(raw, &password); err != nil {
				return httpMutationIntent{}, errors.New("a password field is not a string")
			}
			if fields[name], err = json.Marshal(HashLookupToken(password, key)); err != nil {
				return httpMutationIntent{}, err
			}
		}
		intent.Body, err = json.Marshal(fields)
		return intent, err
	}
}

// isPasswordBodyField folds case because encoding/json does: the handler would decode
// {"NEW_PASSWORD": ...} into its new_password field.
func isPasswordBodyField(name string) bool {
	for _, field := range passwordBodyFields {
		if strings.EqualFold(name, field) {
			return true
		}
	}
	return false
}
