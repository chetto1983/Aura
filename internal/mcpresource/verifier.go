// Package mcpresource is what every MCP server of Aura shares: it accepts the tokens of the
// authorization servers it trusts, and serves an mcp.Server behind that check.
package mcpresource

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lestrrat-go/jwx/v4/jwk"
	"github.com/lestrrat-go/jwx/v4/jws"
	"github.com/lestrrat-go/jwx/v4/jwt"
	"github.com/modelcontextprotocol/go-sdk/auth"
)

const (
	jwksCacheTTL  = 5 * time.Minute
	jwksBodyLimit = 1 << 20
	// ClientIDClaim is carried through into auth.TokenInfo.Extra because it
	// is the only stable name an external MCP client has once the session id is
	// gone, and the memory server writes it as fact provenance.
	ClientIDClaim = "client_id"
	// IssuerClaim is one half of the pair the identity was derived from, kept so an audit can
	// answer "which account is this" for a foreign subject whose derived UUID says nothing on
	// its own.
	IssuerClaim = "iss"
	// SubjectClaim is the other half.
	SubjectClaim = "sub"
)

// ErrKeysUnavailable means the token could not be judged, because its issuer's keys could not
// be fetched. Handler answers it with 503.
var ErrKeysUnavailable = errors.New("the authorization server's keys cannot be fetched, try again shortly")

// Config is what a resource server accepts: whose tokens, made out to which address, with
// which scope and claims.
type Config struct {
	// Issuers is every authorization server whose tokens are accepted, HOME FIRST.
	// A list rather than a scalar because an MCP server is a resource server and the
	// spec lets its authorization server be a separate entity -- see issuers.go,
	// which also owns the (issuer, subject) -> identity rule.
	Issuers []Issuer
	// Resource is the CANONICAL resource identifier: the one advertised in the
	// protected-resource metadata, which MCP clients also treat as the server's
	// address. It must therefore be the URL the CLIENT can reach.
	Resource string
	// Audiences is every resource identifier a token may legitimately carry,
	// canonical first. One server is reachable under two names: an MCP client on the
	// host dials http://127.0.0.1:8096/mcp while `aura` inside the Compose network
	// dials http://aura-arcadedb-mcp:8096/mcp/. Validating a single value breaks
	// whichever client is not the one the operator picked.
	//
	// Both halves are load-bearing, measured 2026-09-02:
	//   - advertising the CONTAINER name made Claude Code resolve it as the server
	//     address and fail with ENOTFOUND before authentication could even start;
	//   - advertising ONLY the loopback name would break the in-container agent,
	//     because cmd/aura/mcp_first_party_grants.go pins the self-issued grant's
	//     audience to the server's own dial URL (ResourceURL: server.URL), which in
	//     Compose must stay aura-arcadedb-mcp:8096.
	// Accepting both is what lets one server answer to both callers.
	Audiences []string
	Scope     string
	// JSONResponse answers a call with one JSON body and not with an event. A go-sdk client gives up an event
	// past 16 MiB (DefaultMaxEventSize), and reads a body whole: it is for a server whose answers may be long.
	JSONResponse bool
	// Large is the one tool that may be called with a longer body; nil when there is none.
	Large *LargeCall
	// RequiredClaims are text claims a token must carry, not blank. Each reaches the
	// handlers in auth.TokenInfo.Extra under its own name.
	RequiredClaims []string
}

// Verifier checks bearer tokens against the keys of the issuers it trusts. Build it with
// NewVerifier; it is safe for concurrent use.
type Verifier struct {
	config Config
	client *http.Client
	now    func() time.Time

	// One key set per trusted issuer. A single cache would serve whichever issuer
	// asked last, so a token from the home issuer could be validated against a
	// foreign issuer's keys -- and vice versa.
	mu   sync.Mutex
	keys map[string]cachedKeySet
	// lastJWKSFailure remembers what was last reported per issuer so an unreachable
	// authorization server is stated once, not once per request. See logJWKSFailure.
	lastJWKSFailure map[string]jwksFailure
}

// jwksFailure is the last reported JWKS problem for one issuer: what went wrong and when
// it was said out loud.
type jwksFailure struct {
	reason string
	at     time.Time
}

// jwksFailureRestateAfter is how long an UNCHANGED JWKS failure stays quiet before it is
// restated. It exists because the obvious fix — log every failure — is how a single
// misconfiguration becomes a log flood: this server is called on every agent turn.
const jwksFailureRestateAfter = time.Minute

type cachedKeySet struct {
	set       jwk.Set
	fetchedAt time.Time
}

// NewVerifier returns a Verifier that fetches keys with client; nil means one that gives up
// after 5 seconds and follows no redirect.
func NewVerifier(config Config, client *http.Client) *Verifier {
	if client == nil {
		client = &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	return &Verifier{config: config, client: client, now: time.Now, keys: map[string]cachedKeySet{}}
}

// Verify is an auth.TokenVerifier.
func (v *Verifier) Verify(ctx context.Context, raw string, _ *http.Request) (*auth.TokenInfo, error) {
	issuer, err := v.issuerOf(raw)
	if err != nil {
		return nil, err
	}
	keys, err := v.keySet(ctx, issuer, false)
	if err != nil {
		return nil, err
	}
	token, err := v.parse(raw, issuer, keys)
	if err != nil {
		keys, refreshErr := v.keySet(ctx, issuer, true)
		if refreshErr != nil {
			return nil, refreshErr
		}
		token, err = v.parse(raw, issuer, keys)
		if err != nil {
			return nil, fmt.Errorf("%w: bearer token validation failed", auth.ErrInvalidToken)
		}
	}
	subject, ok := stringClaim(token, "sub")
	if !ok || strings.TrimSpace(subject) == "" {
		return nil, fmt.Errorf("%w: bearer token has no subject", auth.ErrInvalidToken)
	}
	scope, _ := stringClaim(token, "scope")
	expiration, ok := token.Expiration()
	if !ok {
		return nil, fmt.Errorf("%w: bearer token has no expiration", auth.ErrInvalidToken)
	}
	info := &auth.TokenInfo{
		Scopes:     strings.Fields(scope),
		Expiration: expiration,
		// The IDENTITY, not the raw subject. Which memory a caller reaches is a
		// property of (issuer, subject) together, and resolving it here — where the
		// trusted-issuer set lives — is what keeps every handler downstream reading
		// one unambiguous field. The raw subject stays in Extra for provenance.
		UserID: v.config.tenantIdentity(issuer.Name, subject),
		Extra: map[string]any{
			IssuerClaim:  issuer.Name,
			SubjectClaim: strings.TrimSpace(subject),
		},
	}
	if clientID, ok := stringClaim(token, ClientIDClaim); ok && strings.TrimSpace(clientID) != "" {
		info.Extra[ClientIDClaim] = strings.TrimSpace(clientID)
	}
	for _, name := range v.config.RequiredClaims {
		value, _ := stringClaim(token, name)
		value = strings.TrimSpace(value)
		if value == "" {
			return nil, fmt.Errorf("%w: bearer token has no %s", auth.ErrInvalidToken, name)
		}
		info.Extra[name] = value
	}
	return info, nil
}

// issuerOf reads the token's `iss` WITHOUT verifying it, purely to decide which
// key set to verify it against — there is no way to pick a JWKS before knowing who
// claims to have signed the token. Nothing is trusted on the strength of this read:
// parse() below pins jwt.WithIssuer to the matched issuer, so a token naming one
// issuer and signed by another fails there.
func (v *Verifier) issuerOf(raw string) (Issuer, error) {
	token, err := jwt.Parse([]byte(raw), jwt.WithVerify(false), jwt.WithValidate(false))
	if err != nil {
		return Issuer{}, fmt.Errorf("%w: bearer token is not a JWT", auth.ErrInvalidToken)
	}
	claimed, _ := token.Issuer()
	issuer, ok := v.config.issuerNamed(claimed)
	if !ok {
		return Issuer{}, fmt.Errorf("%w: bearer token issuer %q is not one of %v",
			auth.ErrInvalidToken, claimed, v.config.issuerNames())
	}
	return issuer, nil
}

func (v *Verifier) parse(raw string, issuer Issuer, keys jwk.Set) (jwt.Token, error) {
	// Audience is checked separately: repeated jwt.WithAudience options are ANDed by
	// the library, so a token would have to carry EVERY accepted name at once --
	// the opposite of what a server with several names needs.
	token, err := jwt.Parse([]byte(raw),
		jwt.WithKeySet(keys, jws.WithInferAlgorithmFromKey(true)),
		jwt.WithValidate(true),
		jwt.WithIssuer(issuer.Name),
		jwt.WithRequiredClaim("scope"),
		jwt.WithRequiredClaim("sub"),
	)
	if err != nil {
		return nil, err
	}
	audience, _ := token.Audience()
	accepted := v.config.acceptedAudiences()
	if !audienceAccepted(audience, accepted) {
		return nil, fmt.Errorf("%w: bearer token audience %v is not one of %v",
			auth.ErrInvalidToken, audience, accepted)
	}
	return token, nil
}

// acceptedAudiences is the audience allow-list, falling back to the canonical
// Resource when Audiences was never populated. A config built literally (tests, and
// any future caller that sets only Resource) then keeps the single-audience
// behaviour instead of silently accepting nothing.
func (c Config) acceptedAudiences() []string {
	if len(c.Audiences) > 0 {
		return c.Audiences
	}
	if strings.TrimSpace(c.Resource) == "" {
		return nil
	}
	return []string{c.Resource}
}

// audienceAccepted reports whether the token names ANY accepted resource. A token
// with no audience is rejected: a bearer bound to nothing is replayable against
// every resource that trusts this issuer.
func audienceAccepted(tokenAudience, accepted []string) bool {
	for _, candidate := range tokenAudience {
		if slices.Contains(accepted, candidate) {
			return true
		}
	}
	return false
}

func (v *Verifier) keySet(ctx context.Context, issuer Issuer, force bool) (jwk.Set, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if cached, ok := v.keys[issuer.Name]; ok && !force && v.now().Sub(cached.fetchedAt) < jwksCacheTTL {
		return cached.set, nil
	}
	keys, err := v.fetchKeySet(ctx, issuer)
	if err != nil {
		// A JWKS this server cannot reach is an OPERATIONAL failure, not a bad token, so it
		// is deliberately NOT wrapped in auth.ErrInvalidToken: telling the client its token
		// is invalid would send it to re-authenticate forever against a server that cannot
		// verify anything.
		//
		// Logged because the client only learns that it must retry. Measured 2026-09-06 on a
		// live stack: with Aura running as a NATIVE process rather than inside compose, the
		// default MCP_OAUTH_JWKS_URL (http://aura:9080/oauth/jwks, a compose service name)
		// does not resolve, so every `initialize` failed and the sidecar log stayed empty.
		// The operator had no way to learn that a DNS name was the whole problem.
		v.logJWKSFailure(issuer, err)
		return nil, fmt.Errorf("%w: %w", ErrKeysUnavailable, err)
	}
	if v.keys == nil {
		v.keys = map[string]cachedKeySet{}
	}
	v.keys[issuer.Name] = cachedKeySet{set: keys, fetchedAt: v.now()}
	delete(v.lastJWKSFailure, issuer.Name)
	return keys, nil
}

// fetchKeySet performs the JWKS round trip. Split from keySet so there is exactly one
// place that decides an attempt failed, and therefore exactly one place that reports it.
func (v *Verifier) fetchKeySet(ctx context.Context, issuer Issuer) (jwk.Set, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer.JWKSURL, nil)
	if err != nil {
		return nil, fmt.Errorf("MCP OAuth JWKS request: %w", err)
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("MCP OAuth JWKS fetch: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("MCP OAuth JWKS fetch: HTTP %d", resp.StatusCode)
	}
	keys, err := jwk.ParseReader(io.LimitReader(resp.Body, jwksBodyLimit))
	if err != nil {
		return nil, fmt.Errorf("MCP OAuth JWKS decode: %w", err)
	}
	return keys, nil
}

// logJWKSFailure states the problem once per issuer and then keeps quiet until the reason
// CHANGES or jwksFailureRestateAfter has passed. Callers hold v.mu.
//
// The restatement matters as much as the suppression: an outage that has lasted an hour
// should still be visible in the last minute of logs, not only in the first.
func (v *Verifier) logJWKSFailure(issuer Issuer, err error) {
	reason := err.Error()
	now := v.now()
	if last, ok := v.lastJWKSFailure[issuer.Name]; ok &&
		last.reason == reason && now.Sub(last.at) < jwksFailureRestateAfter {
		return
	}
	if v.lastJWKSFailure == nil {
		v.lastJWKSFailure = map[string]jwksFailure{}
	}
	v.lastJWKSFailure[issuer.Name] = jwksFailure{reason: reason, at: now}
	slog.Error("MCP OAuth: the issuer's JWKS is unreachable, so every bearer token is refused",
		"issuer", issuer.Name, "jwks_url", issuer.JWKSURL, "err", reason)
}

func stringClaim(token jwt.Token, name string) (string, bool) {
	value, err := jwt.Get[string](token, name)
	if err != nil {
		return "", false
	}
	return value, true
}
