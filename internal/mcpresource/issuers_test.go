package mcpresource

// What changes when more than one authorization server is trusted. These tests exist
// in both directions on purpose: a trusted issuer must get in, and everything that
// merely LOOKS like one must not.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/arcadedb"
)

const testResource = "http://memory.example/mcp/"

// twoIssuerConfig trusts `home` first and `foreign` second — the order the
// protected-resource metadata and the identity rule both read.
func twoIssuerConfig(home, foreign *authFixture) Config {
	return Config{
		Issuers: []Issuer{
			{Name: home.issuer, JWKSURL: home.server.URL},
			{Name: foreign.issuer, JWKSURL: foreign.server.URL},
		},
		Resource: testResource,
		Scope:    testScope,
	}
}

func verifyToken(t *testing.T, config Config, raw string) (string, error) {
	t.Helper()
	verifier := NewVerifier(config, http.DefaultClient)
	info, err := verifier.Verify(context.Background(), raw,
		httptest.NewRequest(http.MethodPost, testResource, nil))
	if err != nil {
		return "", err
	}
	return info.UserID, nil
}

// The whole point of the change, stated as the attack it prevents: a trusted foreign
// issuer asserts a `sub` equal to somebody's Aura identity. RFC 7519 §4.1.2 promises
// `sub` is unique only within ONE issuer's namespace, so nothing stops a foreign
// account from being named after an Aura one — and keying the tenant on `sub` alone
// would hand it that person's memory.
func TestTwoIssuersSharingASubjectReachDifferentMemories(t *testing.T) {
	home := newAuthFixtureFor(t, "https://home.example")
	foreign := newAuthFixtureFor(t, "https://foreign.example")
	config := twoIssuerConfig(home, foreign)
	const subject = "38d43554-e7d7-4ac5-868a-d1efa9299e24"

	expiry := time.Now().Add(time.Hour)
	fromHome, err := verifyToken(t, config, home.token(t, testResource, subject, testScope, expiry))
	if err != nil {
		t.Fatalf("home issuer was refused: %v", err)
	}
	fromForeign, err := verifyToken(t, config, foreign.token(t, testResource, subject, testScope, expiry))
	if err != nil {
		t.Fatalf("trusted foreign issuer was refused: %v", err)
	}
	if fromHome == fromForeign {
		t.Fatalf("a foreign account named %q reached the Aura identity of the same name", subject)
	}
	// And both must be usable as tenants, or "different" would just mean "broken".
	for name, identity := range map[string]string{"home": fromHome, "foreign": fromForeign} {
		if _, err := arcadedb.DatabaseFor(identity); err != nil {
			t.Fatalf("%s identity %q is not a usable tenant: %v", name, identity, err)
		}
	}
}

// The home issuer's subjects are Aura identity UUIDs and every existing mem_<uuid>
// database is named after one. If this ever stops passing through verbatim, widening
// the trusted set silently orphans every memory already written.
func TestHomeSubjectsKeepTheDatabaseTheyAlreadyHave(t *testing.T) {
	home := newAuthFixtureFor(t, "https://home.example")
	foreign := newAuthFixtureFor(t, "https://foreign.example")
	config := twoIssuerConfig(home, foreign)
	const identity = "38d43554-e7d7-4ac5-868a-d1efa9299e24"

	got, err := verifyToken(t, config,
		home.token(t, testResource, identity, testScope, time.Now().Add(time.Hour)))
	if err != nil {
		t.Fatalf("home issuer was refused: %v", err)
	}
	if got != identity {
		t.Fatalf("home identity = %q, want the subject unchanged (%q)", got, identity)
	}
	database, err := arcadedb.DatabaseFor(got)
	if err != nil {
		t.Fatal(err)
	}
	if database != "mem_38d43554_e7d7_4ac5_868a_d1efa9299e24" {
		t.Fatalf("database = %q — an existing tenant would be orphaned", database)
	}
}

// A correctly signed token from an issuer nobody trusts is still a refusal. Its keys
// are fetchable and its signature is valid; being unlisted is the whole objection.
func TestAnUnlistedIssuerIsRefusedEvenWhenItsSignatureIsGood(t *testing.T) {
	home := newAuthFixtureFor(t, "https://home.example")
	stranger := newAuthFixtureFor(t, "https://stranger.example")
	config := Config{
		Issuers:  []Issuer{{Name: home.issuer, JWKSURL: home.server.URL}},
		Resource: testResource,
		Scope:    testScope,
	}

	_, err := verifyToken(t, config,
		stranger.token(t, testResource, "someone", testScope, time.Now().Add(time.Hour)))
	if err == nil {
		t.Fatal("a token from an unlisted issuer was accepted")
	}
	if !strings.Contains(err.Error(), "https://stranger.example") {
		t.Fatalf("the refusal does not name the rejected issuer: %v", err)
	}
	if stranger.calls.Load() != 0 {
		t.Fatalf("the stranger's JWKS was fetched %d times — an unlisted issuer must never be dialled",
			stranger.calls.Load())
	}
}

// The issuer is read unverified to pick a key set. That read must buy nothing else:
// a token that CLAIMS the home issuer but was signed by the foreign one has to fail,
// or the trusted-issuer list is decoration.
func TestClaimingAnIssuerIsNotBeingOne(t *testing.T) {
	home := newAuthFixtureFor(t, "https://home.example")
	foreign := newAuthFixtureFor(t, "https://foreign.example")
	config := twoIssuerConfig(home, foreign)

	// Signed with the foreign key, but its `iss` names the home issuer.
	forged := foreign.tokenIssuedAs(t, home.issuer, testResource, "someone",
		testScope, time.Now().Add(time.Hour))
	if _, err := verifyToken(t, config, forged); err == nil {
		t.Fatal("a token signed by the wrong issuer's key was accepted")
	}
}

// A foreign identity is a UUID (the tenant machinery is specified over UUIDs) and it
// is stable: the same person coming back must find the same memory, not a new one.
func TestForeignIdentitiesAreStableUUIDs(t *testing.T) {
	config := Config{Issuers: []Issuer{{Name: "https://home.example"}}}
	first := config.tenantIdentity("https://foreign.example", "1043")
	second := config.tenantIdentity("https://foreign.example", "1043")
	if first != second {
		t.Fatalf("the same caller derived two identities: %q then %q", first, second)
	}
	if _, err := uuid.Parse(first); err != nil {
		t.Fatalf("foreign identity %q is not a UUID: %v", first, err)
	}
	// Pinned against an independent RFC 4122 implementation over the same namespace and
	// name. This also keeps the memory-bearing MCPs byte-identical -- arcadedb-mcp and
	// whatsapp-mcp derive the SAME identity for one person, so mounting a second one does not
	// silently create a second account.
	if foreignIdentityNamespace.String() != "7fdae2c4-8f46-59ec-8eaf-efba7f4a1dd5" {
		t.Fatalf("namespace = %s, want the pinned value", foreignIdentityNamespace)
	}
	if first != "a0e112d3-507b-5b3a-aac4-b779786abce4" {
		t.Fatalf("derived identity = %s, want the pinned RFC 4122 value", first)
	}
	// The separator must not be forgeable: (a, b) and (a+sep, b) are different people.
	if config.tenantIdentity("https://foreign.example\n1043", "") != "" {
		t.Fatal("an empty subject produced an identity")
	}
	if config.tenantIdentity("https://foreign.example", "1043") ==
		config.tenantIdentity("https://foreign.example", "10430") {
		t.Fatal("two subjects collided")
	}
}

// Clients discover where to authenticate from this document. Advertising only the home
// issuer would leave every other trusted account unreachable in practice.
func TestProtectedResourceMetadataAdvertisesEveryTrustedIssuer(t *testing.T) {
	config := Config{
		Issuers: []Issuer{
			{Name: "https://home.example"},
			{Name: "https://accounts.google.com"},
		},
		Resource: testResource,
		Scope:    testScope,
	}
	rec := httptest.NewRecorder()
	protectedResourceMetadata(config).ServeHTTP(rec,
		httptest.NewRequest(http.MethodGet, "http://memory.example/.well-known/oauth-protected-resource/mcp/", nil))
	body := rec.Body.String()
	for _, want := range config.issuerNames() {
		if !strings.Contains(body, want) {
			t.Fatalf("metadata does not advertise %q: %s", want, body)
		}
	}
}

func TestParseIssuersDropsBlankEntriesAndDefaultsTheKeysAddress(t *testing.T) {
	got := ParseIssuers(" https://a.example/ , =https://keys.example ,, https://b.example=https://keys.example/b ")
	want := []Issuer{
		{Name: "https://a.example", JWKSURL: "https://a.example/oauth/jwks"},
		{Name: "https://b.example", JWKSURL: "https://keys.example/b"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ParseIssuers = %#v, want %#v", got, want)
	}
	if got := ParseIssuers(""); len(got) != 0 {
		t.Fatalf("ParseIssuers of nothing = %#v, want none", got)
	}
}
