package crm

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// What a signed link lets do. Each purpose has a key of its own, so that a link to read never uploads.
const (
	PurposeRead   = "read"
	PurposeUpload = "upload"
)

// How long a link is good for.
const (
	readLife   = 30 * time.Minute
	uploadLife = 5 * time.Minute
)

// keyLength is that of the installation's key and of each made of it.
const keyLength = 32

// errNotSigned is all that is said of a link that is not good: which part of it is wrong would help to
// make one.
var errNotSigned = errors.New("the link is not signed, or is over")

// Signer signs the links to the CRM's files, which are the only permission to read one.
type Signer struct{ keys map[string][]byte }

// NewSigner makes the keys of the links from the installation's own, `base64:` and 32 bytes, as Laravel
// writes it. No error says the key.
func NewSigner(appKey string) (*Signer, error) {
	encoded, marked := strings.CutPrefix(appKey, "base64:")
	secret, err := base64.StdEncoding.DecodeString(encoded)
	if !marked || err != nil || len(secret) != keyLength {
		return nil, errors.New("it is not base64: and 32 bytes")
	}
	made := &Signer{keys: map[string][]byte{}}
	for _, purpose := range []string{PurposeRead, PurposeUpload} {
		if made.keys[purpose], err = hkdf.Key(sha256.New, secret, nil, "aura-crm link to "+purpose, keyLength); err != nil {
			return nil, err
		}
	}
	return made, nil
}

// Sign is the address of a path under base, good until then. The signature is the path's, whatever the base.
func (s *Signer) Sign(purpose, base, path string, until time.Time) string {
	expires := strconv.FormatInt(until.Unix(), 10)
	return base + path + "?expires=" + expires + "&signature=" + hex.EncodeToString(s.sum(purpose, path, expires))
}

// Check says whether the query of a request on path is what Sign wrote for it, and is still good.
func (s *Signer) Check(purpose, path string, query url.Values, now time.Time) error {
	if len(query) != 2 || len(query["expires"]) != 1 || len(query["signature"]) != 1 || s.keys[purpose] == nil {
		return errNotSigned
	}
	expires := query.Get("expires")
	// The text is compared, not the bytes it stands for: capitals are another signature.
	signed := hex.EncodeToString(s.sum(purpose, path, expires))
	if !hmac.Equal([]byte(signed), []byte(query.Get("signature"))) {
		return errNotSigned
	}
	until, err := strconv.ParseInt(expires, 10, 64)
	if err != nil || now.Unix() > until {
		return errNotSigned
	}
	return nil
}

func (s *Signer) sum(purpose, path, expires string) []byte {
	mac := hmac.New(sha256.New, s.keys[purpose])
	_, _ = mac.Write([]byte(path + "?expires=" + expires))
	return mac.Sum(nil)
}
