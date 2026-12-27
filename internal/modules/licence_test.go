package modules

import (
	"crypto/ed25519"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	thisInstallation  = "3f0c8a52-6a0e-4d61-9d8e-0d6a4f1f7b11"
	otherInstallation = "91b1f0a4-5f7e-4b0c-8a53-1c2d3e4f5a6b"
	day               = 24 * time.Hour
)

var now = time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)

func keyPair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return public, private
}

func encode(t *testing.T, key ed25519.PrivateKey, l Licence) string {
	t.Helper()
	msg, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "AURA LICENCE", Bytes: append(ed25519.Sign(key, msg), msg...)}))
}

func sign(t *testing.T, key ed25519.PrivateKey, installation string, expires *time.Time, modules ...string) string {
	t.Helper()
	return encode(t, key, Licence{
		Customer: "Officina Prova", Installation: installation, Modules: modules, Issued: now, Expires: expires,
	})
}

func in(d time.Duration) *time.Time { t := now.Add(d); return &t }

func TestLicenceRoundTrip(t *testing.T) {
	public, private := keyPair(t)
	got, err := Parse(sign(t, private, thisInstallation, in(day), CRM, "cmms"), public)
	if err != nil {
		t.Fatal(err)
	}
	if got.Customer != "Officina Prova" || got.Installation != thisInstallation ||
		!slices.Equal(got.Modules, []string{CRM, "cmms"}) || !got.Expires.Equal(now.Add(day)) {
		t.Fatalf("Parse = %+v", got)
	}
}

// What a person pastes is rarely the bare file.
func TestLicenceIsReadOutOfAMail(t *testing.T) {
	public, private := keyPair(t)
	text := sign(t, private, thisInstallation, nil, CRM)
	quoted := ""
	for line := range strings.SplitSeq(strings.TrimSpace(text), "\n") {
		quoted += "> " + line + "\r\n"
	}
	for name, pasted := range map[string]string{
		"windows line ends": strings.ReplaceAll(text, "\n", "\r\n"),
		"indented":          "   " + strings.ReplaceAll(text, "\n", "  \n   "),
		"quoted in a reply": "Buongiorno,\r\necco la licenza:\r\n" + quoted + "\r\nSaluti",
		"no last line end":  strings.TrimSpace(text),
		"after a word":      "Licenza: " + text,
		"on one line":       strings.ReplaceAll(text, "\n", " "),
		"zero-width spaces": strings.ReplaceAll(text, "\n", "\u200b\n\ufeff"),
		"a signed mail":     strings.ReplaceAll(text, "-----BEGIN", "- -----BEGIN"),
		"after a key":       string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: []byte("x")})) + text,
	} {
		if _, err := Parse(pasted, public); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLicenceRefusals(t *testing.T) {
	public, private := keyPair(t)
	_, stranger := keyPair(t)
	text := sign(t, private, thisInstallation, nil, CRM)
	block, _ := pem.Decode([]byte(text))
	changed := slices.Clone(block.Bytes)
	changed[len(changed)-3] ^= 1
	other := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: block.Bytes})
	for name, tc := range map[string]struct {
		text string
		want error
	}{
		"empty":              {"", ErrMalformed},
		"cut in half":        {text[:len(text)/2], ErrMalformed},
		"another PEM file":   {string(other), ErrMalformed},
		"signature alone":    {string(pem.EncodeToMemory(&pem.Block{Type: "AURA LICENCE", Bytes: block.Bytes[:64]})), ErrMalformed},
		"two of them":        {text + "\n> " + strings.ReplaceAll(text, "\n", "\n> "), ErrSeveral},
		"one byte changed":   {string(pem.EncodeToMemory(&pem.Block{Type: "AURA LICENCE", Bytes: changed})), ErrSignature},
		"signed by a friend": {sign(t, stranger, thisInstallation, nil, CRM), ErrSignature},
		"no customer":        {encode(t, private, Licence{Installation: thisInstallation}), ErrMalformed},
	} {
		if _, err := Parse(tc.text, public); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

func TestAllowed(t *testing.T) {
	public, private := keyPair(t)
	_, stranger := keyPair(t)
	licence := func(expires *time.Time, modules ...string) string {
		return sign(t, private, thisInstallation, expires, modules...)
	}
	for name, tc := range map[string]struct {
		age     time.Duration
		licence string
		want    Reason
		until   time.Time
	}{
		"trial, day 29":                      {29 * day, "", ReasonTrial, now.Add(day)},
		"trial over, day 31":                 {31 * day, "", ReasonNone, time.Time{}},
		"bought for good":                    {400 * day, licence(nil, CRM), ReasonLicensed, time.Time{}},
		"bought, a day left":                 {400 * day, licence(in(day), CRM), ReasonLicensed, now.Add(day)},
		"expired this instant":               {400 * day, licence(in(0), CRM), ReasonGrace, now.Add(30 * day)},
		"expired 29 days ago":                {400 * day, licence(in(-29*day), CRM), ReasonGrace, now.Add(day)},
		"expired 31 days ago":                {400 * day, licence(in(-31*day), CRM), ReasonExpired, time.Time{}},
		"another module, in the trial":       {day, licence(nil, "cmms"), ReasonTrial, now.Add(29 * day)},
		"another module, after it":           {31 * day, licence(nil, "cmms"), ReasonNotIncluded, time.Time{}},
		"another installation's":             {31 * day, sign(t, private, otherInstallation, nil, CRM), ReasonOtherInstallation, time.Time{}},
		"signed with a key no longer Aura's": {31 * day, sign(t, stranger, thisInstallation, nil, CRM), ReasonInvalid, time.Time{}},
	} {
		row := Row{InstallationID: thisInstallation, CreatedAt: now.Add(-tc.age), Licence: tc.licence}
		ok, reason, until := Allowed(row, public, CRM, now)
		wantOK := tc.want == ReasonTrial || tc.want == ReasonLicensed || tc.want == ReasonGrace
		if ok != wantOK || reason != tc.want || !until.Equal(tc.until) {
			t.Errorf("%s: %v %s until %v, want %v %s until %v", name, ok, reason, until, wantOK, tc.want, tc.until)
		}
	}
}

func TestAccept(t *testing.T) {
	public, private := keyPair(t)
	issued := func(at time.Time) string {
		return encode(t, private, Licence{Customer: "Officina Prova", Installation: thisInstallation, Modules: []string{CRM}, Issued: at})
	}
	row := Row{InstallationID: thisInstallation, Licence: issued(now.Add(-day))}
	for name, tc := range map[string]struct {
		text string
		want error
	}{
		"this installation's": {sign(t, private, strings.ToUpper(thisInstallation), nil, CRM), nil},
		"in its grace":        {sign(t, private, thisInstallation, in(-day), CRM), nil},
		"another's":           {sign(t, private, otherInstallation, nil, CRM), ErrOtherInstallation},
		"expired for good":    {sign(t, private, thisInstallation, in(-31*day), CRM), ErrExpired},
		"not a licence":       {"ciao", ErrMalformed},
		"the one in place":    {row.Licence, nil},
		"an older one":        {issued(now.Add(-2 * day)), ErrOlder},
	} {
		if err := Accept(tc.text, public, row, now); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

// The page that signs makes testdata/licence.golden, byte for byte, in its own test: a change of
// the format on either side turns one of the two red. Its key is a throwaway made for this file.
func TestLicenceFromTheSigningPage(t *testing.T) {
	read := func(name string) string {
		raw, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	got, err := Parse(read("licence.golden"), mustPublicKey(read("licence.golden.pub")))
	if err != nil {
		t.Fatal(err)
	}
	expires := time.Date(2027, 12, 31, 22, 59, 59, 0, time.UTC)
	if got.Customer != "Officina Però & Figli" || got.Installation != thisInstallation ||
		!slices.Equal(got.Modules, []string{CRM}) || got.Expires == nil || !got.Expires.Equal(expires) ||
		!got.Issued.Equal(time.Date(2027, 1, 15, 8, 30, 0, 0, time.UTC)) {
		t.Fatalf("the page's licence reads as %+v", got)
	}
}

// The key in the repository is a whole one, or no licence would ever be accepted.
func TestLicenceKeyIsEmbedded(t *testing.T) {
	if len(LicenceKey) != ed25519.PublicKeySize {
		t.Fatalf("the embedded key has %d bytes", len(LicenceKey))
	}
}
