package agui

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// idempotency_secret.go keeps sign-in passwords and provider-app client secrets out of the
// idempotency ledger (amendment A9): the ledger's fingerprint is a plain SHA-256 of the request, so
// a secret inside it could be recovered from Postgres by guessing. Each top-level secret field is
// replaced by its HMAC under the server-derived key before the intent is fingerprinted; the handler
// still reads the real body.

var errNoIdempotencySecretKey = errors.New("no key to hide a secret field")

// secretBodyFields are the request fields that carry a secret: the password change's two, the
// reset's one, and a provider app's client secret.
var secretBodyFields = []string{"current_password", "new_password", "password", "clientSecret"}

// secretMutationMeta is httpMutationMeta for a route whose body carries a secretBodyFields value.
func secretMutationMeta(normalizer string) mutationRouteMeta {
	meta := httpMutationMeta(normalizer)
	meta.HidesSecrets = true
	return meta
}

// normalizeSecretMutation is normalizeHTTPMutation with each secretBodyFields value replaced
// by base64(HMAC-SHA256(key, value)). Without a key it fails: an empty HMAC key is a plain hash.
func normalizeSecretMutation(key []byte) func(*http.Request, mutationRouteMeta) (httpMutationIntent, error) {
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
			if !isSecretBodyField(name) {
				continue
			}
			var secret string
			if err := json.Unmarshal(raw, &secret); err != nil {
				return httpMutationIntent{}, errors.New("a secret field is not a string")
			}
			if fields[name], err = json.Marshal(HashLookupToken(secret, key)); err != nil {
				return httpMutationIntent{}, err
			}
		}
		intent.Body, err = json.Marshal(fields)
		return intent, err
	}
}

// isSecretBodyField folds case because encoding/json does: the handler would decode
// {"NEW_PASSWORD": ...} into its new_password field.
func isSecretBodyField(name string) bool {
	for _, field := range secretBodyFields {
		if strings.EqualFold(name, field) {
			return true
		}
	}
	return false
}
