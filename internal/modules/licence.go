package modules

import (
	"crypto/ed25519"
	"crypto/x509"
	_ "embed" // licence.pub
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// licence.go reads the file that says which modules a customer bought. The format is
// drone/go-license's: a PEM block around an Ed25519 signature and the JSON it signs. It is checked
// offline, against the public key below. The page that signs is in the operator's private
// repository aura-licence, and the private key in neither: testdata/licence.golden is the file
// both agree on. A licence deters and it proves a contract: Aura is MIT, and a build without the
// check is allowed.

const (
	licenceBegin = "-----BEGIN AURA LICENCE-----"
	licenceEnd   = "-----END AURA LICENCE-----"
	// trialPeriod is how long every module works with no licence, from the installation's first
	// day, which for one that already had the CRM is the day of the update.
	trialPeriod = 30 * 24 * time.Hour
	// gracePeriod is how long a module works after its licence expired.
	gracePeriod = 30 * 24 * time.Hour
)

var (
	// ErrMalformed reports a text that holds no whole licence.
	ErrMalformed = errors.New("modules: not a licence")
	// ErrSeveral reports a text that holds more than one licence, as a reply that quotes the last
	// one does: which of them is meant is the person's to say.
	ErrSeveral = errors.New("modules: more than one licence")
	// ErrSignature reports a licence the operator's key did not sign, or one changed afterwards.
	ErrSignature = errors.New("modules: the licence's signature does not match")
	// ErrOtherInstallation reports a licence made out to another installation.
	ErrOtherInstallation = errors.New("modules: the licence is for another installation")
	// ErrOlder reports a licence issued before the one in place, which would take back what the
	// later one gave.
	ErrOlder = errors.New("modules: the licence is older than the one in place")
	// ErrExpired reports a licence past its grace, which would allow nothing.
	ErrExpired = errors.New("modules: the licence has expired")
)

//go:embed licence.pub
var licencePublicPEM string

// LicenceKey is the public key Aura checks licences with.
var LicenceKey = mustPublicKey(licencePublicPEM)

func mustPublicKey(text string) ed25519.PublicKey {
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		panic("modules: licence.pub is not PEM")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		panic("modules: licence.pub: " + err.Error())
	}
	key, ok := parsed.(ed25519.PublicKey)
	if !ok {
		panic(fmt.Sprintf("modules: licence.pub holds a %T, not an Ed25519 key", parsed))
	}
	return key
}

// Licence is what the operator signs.
type Licence struct {
	Customer     string    `json:"customer"`
	Installation string    `json:"installation"`
	Modules      []string  `json:"modules"`
	Issued       time.Time `json:"issued"`
	// Expires is nil for a licence that never does.
	Expires *time.Time `json:"expires,omitempty"`
}

// Parse reads a licence out of text, which may be a mail around it, quoted, indented or rewrapped:
// of what stands between the two marks only the base64 counts. The signature is checked before
// anything it covers is read.
func Parse(text string, key ed25519.PublicKey) (Licence, error) {
	_, rest, found := strings.Cut(text, licenceBegin)
	if strings.Contains(rest, licenceBegin) {
		return Licence{}, ErrSeveral
	}
	body, _, ended := strings.Cut(rest, licenceEnd)
	signed, err := base64.StdEncoding.DecodeString(strings.Map(onlyBase64, body))
	if !found || !ended || err != nil || len(signed) <= ed25519.SignatureSize {
		return Licence{}, ErrMalformed
	}
	sig, msg := signed[:ed25519.SignatureSize], signed[ed25519.SignatureSize:]
	if !ed25519.Verify(key, msg, sig) {
		return Licence{}, ErrSignature
	}
	var l Licence
	if err := json.Unmarshal(msg, &l); err != nil || l.Customer == "" || l.Installation == "" {
		return Licence{}, ErrMalformed
	}
	return l, nil
}

// onlyBase64 drops what a mail client or a chat puts between the lines.
func onlyBase64(r rune) rune {
	switch {
	case 'A' <= r && r <= 'Z', 'a' <= r && r <= 'z', '0' <= r && r <= '9', r == '+', r == '/', r == '=':
		return r
	}
	return -1
}

// Reason says why a module may or may not be on.
type Reason string

// The reasons, in the words GET /api/admin/modules answers.
const (
	ReasonLicensed          Reason = "licensed"
	ReasonGrace             Reason = "grace"
	ReasonTrial             Reason = "trial"
	ReasonNone              Reason = "none"
	ReasonInvalid           Reason = "invalid"
	ReasonOtherInstallation Reason = "other_installation"
	ReasonNotIncluded       Reason = "not_included"
	ReasonExpired           Reason = "expired"
)

// Allowed says whether module may be on at now, why, and until when: zero for a licence that does
// not expire and for a module that is not allowed.
func Allowed(row Row, key ed25519.PublicKey, module string, now time.Time) (bool, Reason, time.Time) {
	reason, until := licensed(row, key, module, now)
	if reason == ReasonLicensed || reason == ReasonGrace {
		return true, reason, until
	}
	if end := row.CreatedAt.Add(trialPeriod); now.Before(end) {
		return true, ReasonTrial, end
	}
	return false, reason, time.Time{}
}

func licensed(row Row, key ed25519.PublicKey, module string, now time.Time) (Reason, time.Time) {
	if row.Licence == "" {
		return ReasonNone, time.Time{}
	}
	l, err := Parse(row.Licence, key)
	switch {
	case err != nil:
		return ReasonInvalid, time.Time{}
	case !strings.EqualFold(l.Installation, row.InstallationID):
		return ReasonOtherInstallation, time.Time{}
	case !slices.Contains(l.Modules, module):
		return ReasonNotIncluded, time.Time{}
	case l.Expires == nil:
		return ReasonLicensed, time.Time{}
	case now.Before(*l.Expires):
		return ReasonLicensed, *l.Expires
	case now.Before(l.Expires.Add(gracePeriod)):
		return ReasonGrace, l.Expires.Add(gracePeriod)
	}
	return ReasonExpired, time.Time{}
}

// Accept checks a licence before it replaces the one in row.
func Accept(text string, key ed25519.PublicKey, row Row, now time.Time) error {
	l, err := Parse(text, key)
	switch {
	case err != nil:
		return err
	case !strings.EqualFold(l.Installation, row.InstallationID):
		return ErrOtherInstallation
	case l.Expires != nil && !now.Before(l.Expires.Add(gracePeriod)):
		return ErrExpired
	}
	if stored, err := Parse(row.Licence, key); err == nil && l.Issued.Before(stored.Issued) {
		return ErrOlder
	}
	return nil
}
