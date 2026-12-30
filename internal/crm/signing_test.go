package crm

import (
	"bytes"
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
	"time"
)

func appKey(fill byte) string {
	return "base64:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, 32))
}

func signer(t *testing.T, key string) *Signer {
	t.Helper()
	made, err := NewSigner(key)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func TestSignature(t *testing.T) {
	t.Parallel()
	const path = "/media/919e933e-0000-4000-8000-000000000001"
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	ours := signer(t, appKey(1))
	link := ours.Sign(PurposeRead, "http://aura-crm:8080", path, now.Add(30*time.Minute))
	base, query, _ := strings.Cut(link, "?")
	if base != "http://aura-crm:8080"+path {
		t.Fatalf("the link is %s", link)
	}
	if again := ours.Sign(PurposeRead, "http://127.0.0.1:8098", path, now.Add(30*time.Minute)); !strings.HasSuffix(again, query) {
		t.Errorf("the same file has another signature at another address: %s", again)
	}
	signature := strings.TrimPrefix(query, "expires=1798626600&signature=")
	if len(signature) != 64 {
		t.Fatalf("the query is %s", query)
	}
	changed := map[bool]string{true: "1", false: "0"}[signature[0] == '0'] + signature[1:]
	for name, test := range map[string]struct {
		signer        *Signer
		purpose, path string
		query         string
		at            time.Time
		good          bool
	}{
		"as signed":              {good: true},
		"in the other order":     {query: "signature=" + signature + "&expires=1798626600", good: true},
		"at its last moment":     {at: now.Add(30 * time.Minute), good: true},
		"a second later":         {at: now.Add(30*time.Minute + time.Second)},
		"another path":           {path: path[:len(path)-1] + "2"},
		"another purpose":        {purpose: PurposeUpload},
		"a purpose nobody has":   {purpose: "altro"},
		"another key":            {signer: signer(t, appKey(2))},
		"another time":           {query: "expires=1798626601&signature=" + signature},
		"the time, spelt longer": {query: "expires=01798626600&signature=" + signature},
		"the time with a sign":   {query: "expires=%2B1798626600&signature=" + signature},
		"a character changed":    {query: "expires=1798626600&signature=" + changed},
		"in capitals":            {query: "expires=1798626600&signature=" + strings.ToUpper(signature)},
		"a character more":       {query: query + "0"},
		"cut":                    {query: query[:len(query)-1]},
		"no signature":           {query: "expires=1798626600"},
		"an empty one":           {query: "expires=1798626600&signature="},
		"no time":                {query: "signature=" + signature},
		"nothing":                {query: "&"},
		"a parameter more":       {query: query + "&a=1"},
		"an empty one more":      {query: query + "&a"},
		"the time twice":         {query: query + "&expires=1798626600"},
		"the signature twice":    {query: query + "&signature=" + signature},
	} {
		t.Run(name, func(t *testing.T) {
			if test.signer == nil {
				test.signer = ours
			}
			if test.purpose == "" {
				test.purpose = PurposeRead
			}
			if test.path == "" {
				test.path = path
			}
			if test.query == "" {
				test.query = query
			}
			if test.at.IsZero() {
				test.at = now
			}
			asked, err := url.ParseQuery(test.query)
			if err != nil {
				t.Fatal(err)
			}
			if err := test.signer.Check(test.purpose, test.path, asked, test.at); (err == nil) != test.good {
				t.Errorf("Check: %v, want good %t", err, test.good)
			}
		})
	}
}

func TestSignerRefusesAKeyThatIsNone(t *testing.T) {
	t.Parallel()
	short := "base64:" + base64.StdEncoding.EncodeToString([]byte("sedici caratteri"))
	for _, key := range []string{"", "base64:", "segreto", short, "base64:%%%", strings.TrimPrefix(appKey(1), "base64:")} {
		made, err := NewSigner(key)
		if err == nil || made != nil {
			t.Errorf("%q is taken for a key", key)
			continue
		}
		if key != "" && key != "base64:" && strings.Contains(err.Error(), strings.TrimPrefix(key, "base64:")) {
			t.Errorf("the error says the key: %v", err)
		}
	}
}
