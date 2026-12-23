// auth.go is the WEB-03 in-binary web-auth boundary (D-01..D-04): a constant-time
// Auth middleware gates the whole origin except the public paths (login + assets +
// GET /healthz), clears sessions on logout, and applies capability gates to mutating
// routes. `aura serve` mounts Authula as the only credential issuer.
//
// The boundary is stdlib-only (crypto/hmac + crypto/sha256 + crypto/subtle +
// net/http + time) — no gorilla/* or other 3rd-party session library (RESEARCH
// §Alternatives Considered). It reads ONLY the session cookie, never a client-supplied
// auth/identity header (T-24-13: trusting X-Forwarded-User / Authorization from the
// client is the golang-security client-header anti-pattern; the trust-proxy posture
// means "Aura stays hands-off", not "Aura reads a proxy-injected identity header").
//
// The daemon host also wraps browser writes in http.CrossOriginProtection: a login
// desktop on another port remains same-site and receives this Strict host cookie.
package agui

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
)

// identityChecker is the narrow consumer-side seam the auth boundary needs from the
// identity store (D-A2-02 "accept interfaces" — internal/identity declares no
// interface, the consumer does, mirroring the Runner seam in server.go). Declaring
// only the two methods used here lets auth_test.go inject a fake while *identity.Store
// satisfies it implicitly at the composition root.
type identityChecker interface {
	GetIdentityByID(ctx context.Context, id string) (Identity, error)
	HasCapability(ctx context.Context, id, capability string) (bool, error)
}

// capabilityDenialRecorder is the consumer-side seam RequireCapability uses to persist a
// refusal (RBAC-10, T-02-20). Declared here next to its only caller, matching this
// package's own convention (deprovision.go's SessionTerminator, audit_api.go's
// auditReader) — capability_denial_store.go's PgCapabilityDenialStore satisfies it
// implicitly.
type capabilityDenialRecorder interface {
	RecordDenial(ctx context.Context, identityID, capability, route, cause string) error
}

// Identity is the minimal projection the auth boundary observes — it mirrors the
// public field set of identity.Identity so *identity.Store satisfies identityChecker
// structurally without agui importing the concrete return type's full surface.
type Identity struct {
	ID   string
	Name string
	Kind string
	// Deactivated is the D-27 soft-delete marker (deactivated_at IS NOT NULL). A
	// deactivated principal is denied at RequireAuth (HI-02) even with a valid session.
	Deactivated bool
}

// AuthDeps carries everything RequireAuth + the capability gate need, threaded from
// bootServe. SecretConfigured is the master switch: when false (loopback dev, which
// the boot guard confines to loopback) RequireAuth is a no-op pass-through.
type AuthDeps struct {
	// SecretConfigured reports whether in-binary auth is active. When false the whole
	// gate is bypassed (loopback dev) — safe because GuardWebBind only permits an
	// unconfigured secret on a loopback bind.
	SecretConfigured bool
	// LocalIdentityID is the seeded `local` identity a successful login binds the
	// session to (the capability_grants principal, D-02/CORE-03).
	LocalIdentityID string
	// Identities is the capability/identity store seam (a *identity.Store at runtime).
	Identities identityChecker
	// LoginPath is the public login page route an unauthenticated browser GET is
	// redirected to (default "/login").
	LoginPath string
	// AuthBasePath is the credential-flow route prefix served by the
	// embedded Authula provider (its BasePath, "/auth"). Every path under it is public
	// (reachable WITHOUT a session) because login / TOTP-verify happen before a session
	// exists; Authula's own per-route metadata + CSRF middleware gate those routes.
	AuthBasePath string
	// PublicAsset reports whether a path is a real embedded static asset the login page
	// needs before a session exists (the shared SPA bundle/styles, the PWA service
	// worker/manifest, icons). It is wired from webui.IsPublicAsset at the composition
	// root (cmd/aura/serve_webui.go); a nil predicate means no static asset is public
	// (the gate still serves the login route + GET /healthz).
	PublicAsset func(path string) bool
	// PublicRoute reports whether a non-asset route is intentionally reachable before
	// a session. The composition root uses this for tiny bootstrap contracts such as
	// the auth-provider config; credential subtrees should still use AuthBasePath.
	PublicRoute func(r *http.Request) bool
	// SessionValidator resolves a request's session to the bound Aura identity UUID + ok.
	// Production wires Authula's (cmd/aura/serve_auth.go). It is the only validator: nil
	// means no session validates, so an AuthDeps built without one fails closed rather than
	// falling back to anything. The result feeds the existence re-check + withPrincipal +
	// RequireCapability contract.
	SessionValidator func(r *http.Request) (identityID string, ok bool)
	// SessionRenewer, when non-nil, slides the session behind an authenticated request
	// forward. RequireAuth calls it only after the identity re-check, so the session of a
	// deleted or deactivated identity is never extended.
	SessionRenewer func(w http.ResponseWriter, r *http.Request)
	// SessionCookieName is the cookie SessionValidator reads (Authula's). It only tells a
	// refused session from one the browser never sent, for the log.
	SessionCookieName string
	// DenialRecorder persists a capability refusal (RBAC-10): RequireCapability calls it
	// on each of its three refusal branches before writing the 403. nil is a no-op — the
	// gate must work before the composition root wires the store, matching
	// SetAuditStore's 503-until-wired precedent.
	DenialRecorder capabilityDenialRecorder
	// AccountState reads the session's own account facts: RequireAuth refuses every route
	// but the change screen's while PasswordChangeRequired holds, and /api/me reports them.
	// nil turns the password-change gate off; the daemon always wires it (cmd/aura).
	AccountState func(*http.Request) (AccountState, error)
	// ShellRoute reports whether the request is served by the SPA shell's static catch-all
	// (index.html and its assets, the same files the login page loads). A session that must
	// change its password still needs the shell to render the change screen, and only a page of
	// the shell is asked again when the browser held the cookie back (auth_refusal.go).
	ShellRoute func(*http.Request) bool
}

// loginPath resolves the public login route, defaulting to "/login".
func (d AuthDeps) loginPath() string {
	if d.LoginPath == "" {
		return "/login"
	}
	return d.LoginPath
}

// isPublicPath reports whether a request path is reachable WITHOUT a session (D-03):
// the login page route and its static assets (the shared SPA bundle/styles + PWA +
// icons, via the PublicAsset predicate wired from webui). GET /healthz is handled
// separately in RequireAuth (only GET is public). GET /readyz is also handled there,
// but only for same-process loopback health probes; unauthenticated host/browser
// requests stay gated. The SPA shell at "/", /metrics and /debug/vars stay gated.
// The static bundle is the SAME code for everyone, so gating it would only break the
// login render without protecting anything — the session protects the API + rendering
// an authenticated shell, not the static assets.
func (d AuthDeps) isPublicPath(p string) bool {
	if p == d.loginPath() {
		return true
	}
	// The Authula credential-flow subtree (login / totp / logout) must be reachable
	// before a session exists; Authula's own metadata + CSRF middleware gate it.
	if d.AuthBasePath != "" && (p == d.AuthBasePath || strings.HasPrefix(p, d.AuthBasePath+"/")) {
		return true
	}
	return d.PublicAsset != nil && d.PublicAsset(p)
}

// RequireAuth gates the WHOLE origin (D-03) except the public paths. When auth is not
// configured (SecretConfigured==false, loopback dev) it returns `next` unchanged — a
// no-op pass-through, safe because the Plan-01 boot guard
// only permits an unconfigured secret on a loopback bind. When active it:
//  1. lets isPublicPath requests + GET /healthz through (login + assets + liveness);
//     GET /readyz is allowed only for same-process loopback orchestrator probes;
//  2. reads the session ONLY through SessionValidator, which reads a cookie — never a
//     client auth/identity header (T-24-13, golang-security client-header anti-pattern);
//  3. redirects a browser GET to the login page (302) / 401s an API request on a
//     missing or invalid session;
//  4. validates the session (SessionValidator; none wired means none validates);
//  5. confirms the bound identity still exists (a deleted identity invalidates the
//     session);
//  6. refuses a session whose admin-set password must be changed first (passwordChangeAllows);
//  7. slides the session forward (SessionRenewer, when wired);
//  8. stashes the principal on the request context and calls next.
func RequireAuth(next http.Handler, deps AuthDeps) http.Handler {
	if !deps.SecretConfigured {
		return next // loopback dev — auth disabled, pass-through (boot guard confines this to loopback)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// GET /healthz stays public for proxy/orchestrator liveness (D-03, Pitfall 4);
		// GET /readyz is public only to same-process loopback probes so Docker can query
		// dependency readiness without minting a user session; host/proxy requests stay gated.
		if r.URL.Path == "/healthz" && r.Method == http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/readyz" && r.Method == http.MethodGet && isLoopbackRemoteAddr(r.RemoteAddr) {
			next.ServeHTTP(w, r)
			return
		}
		if deps.isPublicPath(r.URL.Path) || (deps.PublicRoute != nil && deps.PublicRoute(r)) {
			next.ServeHTTP(w, r)
			return
		}
		identityID, ok := deps.validateSession(r)
		if !ok {
			deps.refuseSession(w, r, deps.missingOrRefused(r))
			return
		}
		// The bound identity must still exist AND not be soft-deleted — a deleted OR
		// deactivated identity invalidates the session even with a valid Authula token
		// (D-02 principal binding, HI-02). So a deleted operator identity always 401s
		// the next request (AC-11), and a soft-deleted principal cannot
		// re-authenticate during the D-27 de-provisioning grace window even though its
		// row still exists for the deprovision saga + admin roster.
		if id, err := deps.Identities.GetIdentityByID(r.Context(), identityID); err != nil || id.Deactivated {
			deps.refuseSession(w, r, refusedIdentityGone)
			return
		}
		if !deps.passwordChangeAllows(w, r, identityID) {
			return
		}
		if deps.SessionRenewer != nil {
			deps.SessionRenewer(w, r)
		}
		next.ServeHTTP(w, withPrincipal(r, identityID))
	})
}

// passwordChangeAllows lets a request through unless the session still carries the
// admin-set password. Only the change screen's own routes pass a marked session: the
// shell that renders it, GET /api/me, the change itself, and Authula's /auth/* subtree,
// which isPublicPath admitted before any session was read. A marker that cannot be read
// refuses the request: the gate never opens on a failure.
func (d AuthDeps) passwordChangeAllows(w http.ResponseWriter, r *http.Request, identityID string) bool {
	if d.AccountState == nil || passwordChangeRoute(r) || (d.ShellRoute != nil && d.ShellRoute(r)) {
		return true
	}
	state, err := d.AccountState(r)
	if err != nil {
		slog.Warn("aura auth: the password-change marker could not be read", "identity_id", identityID, "err", err)
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "account state unavailable"})
		return false
	}
	if state.PasswordChangeRequired {
		writeJSONStatus(w, http.StatusForbidden, map[string]string{"error": "password_change_required"})
		return false
	}
	return true
}

func passwordChangeRoute(r *http.Request) bool {
	switch r.Method + " " + r.URL.Path {
	case "GET /api/me", "POST /api/me/password":
		return true
	default:
		return false
	}
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// validateSession delegates to SessionValidator (Authula session lookup → mapped Aura
// identity UUID). There is no fallback: until 2026-10-26 a nil validator fell through to the
// retired passphrase HMAC cookie, verified with whatever SigningKey the deps carried, and
// production carried none, so an HMAC under an empty key, which anyone can compute, would
// have validated.
func (d AuthDeps) validateSession(r *http.Request) (identityID string, ok bool) {
	if d.SessionValidator == nil {
		return "", false
	}
	return d.SessionValidator(r)
}

// RequireCapability wraps a mutating-route handler with the capability_grants check
// (D-04): it reads the principal RequireAuth stashed, asks the identity store
// HasCapability(principal, capability), and 403s on a missing principal, a store error,
// or a denied capability. Phase 2 retired the `*` catch-all grant (RBAC-01); this gate is
// now interposed on every mutating route across the parent mux (see
// cmd/aura/serve_webui*.go for the full mount list), not just POST /agent/run. Each
// refusal branch also records a denial (RBAC-10, T-02-20) through DenialRecorder before
// writing the 403 — DenialRecorder is nil-safe (a no-op) so the gate still works before
// the composition root wires the store, matching SetAuditStore's 503-until-wired
// precedent. Exported so the composition root (cmd/aura) interposes it on the parent mux.
func RequireCapability(next http.Handler, deps AuthDeps, capability string) http.Handler {
	if !deps.SecretConfigured {
		return next // loopback dev - auth disabled, pass-through with RequireAuth
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identityID := principalFrom(r.Context())
		if identityID == "" {
			deps.recordDenial(r, NoPrincipalIdentityID, capability, DenialCauseNoPrincipal)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		ok, err := deps.Identities.HasCapability(r.Context(), identityID, capability)
		if err != nil {
			deps.recordDenial(r, identityID, capability, DenialCauseStoreError)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if !ok {
			deps.recordDenial(r, identityID, capability, DenialCauseNotHeld)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// capabilityDenialWriteTimeout bounds the denial-record write (T-02-21): the response is
// already going out, so a slow or dead database must not hold the 403 open indefinitely.
const capabilityDenialWriteTimeout = 3 * time.Second

// recordDenial writes one capability-refusal row via DenialRecorder (RBAC-10). It never
// lets the write's outcome change the refusal it documents (T-02-20): a nil recorder is a
// no-op, and a write failure is logged at warn — the ONE deliberate "errors passing
// silently" exception in this plan — while the 403 the caller is about to see stands
// either way. The write runs on a context.WithoutCancel-derived, timeout-bounded context
// (T-02-21): the request's own context is about to be cancelled as the response goes out,
// and a fire-and-forget goroutine would lose the write on shutdown and lose ordering, so
// this stays synchronous with a detached context instead.
func (d AuthDeps) recordDenial(r *http.Request, identityID, capability, cause string) {
	if d.DenialRecorder == nil {
		return
	}
	route := denialRoute(r)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), capabilityDenialWriteTimeout)
	defer cancel()
	if err := d.DenialRecorder.RecordDenial(ctx, identityID, capability, route, cause); err != nil {
		slog.Warn("aura: capability denial record failed", "identity", identityID, "capability", capability, "route", route, "cause", cause, "err", err)
	}
}

// denialRoute records the MATCHED route pattern (Go 1.22+ http.Request.Pattern), never
// the raw request path (T-02-23): RequireCapability is always wrapped by
// mux.Handle(pattern, ...), so the mux has already stamped r.Pattern by the time this
// gate runs, and a denial on /api/admin/identities/{id}/capabilities reads as ONE route
// in the feed instead of one row per identity id. The bounded r.Method fallback only
// fires when RequireCapability is invoked directly off a mux (this package's own unit
// tests that call it without going through http.ServeMux) — never in production, where
// every mount goes through mux.Handle.
func denialRoute(r *http.Request) string {
	if r.Pattern != "" {
		return r.Pattern
	}
	return r.Method
}

// principalKey is the unexported context key the authenticated identity id is stashed
// under by RequireAuth and read by requireCapability. A private type prevents key
// collision with any other package's context values.
type principalKey struct{}

// withPrincipal returns a request whose context carries the authenticated identity id
// (set by RequireAuth after a successful cookie verify).
func withPrincipal(r *http.Request, identityID string) *http.Request {
	ctx := context.WithValue(r.Context(), principalKey{}, identityID)
	ctx = identityctx.WithIdentityID(ctx, identityID)
	return r.WithContext(ctx)
}

// principalFrom reads the authenticated identity id RequireAuth stashed on the context;
// it returns "" when no principal is set (an unauthenticated path, or a misuse — the
// capability gate treats "" as unauthorized).
func principalFrom(ctx context.Context) string {
	id, _ := ctx.Value(principalKey{}).(string)
	if id != "" {
		return id
	}
	id = identityctx.IdentityID(ctx)
	return id
}

// localIdentityID is the seeded `local` identity (migration 0004) the owner-scoped web
// surfaces (Phase 36) fall back to when no authenticated principal is on the context: the
// loopback-dev pass-through (SecretConfigured=false, RequireAuth is a no-op) and any other
// no-principal path (D-25). In production (Authula) RequireAuth always stamps the principal
// via withPrincipal, so this fallback is dev-only and never silently scopes a real
// authenticated request to `local`.
const localIdentityID = identityctx.LocalOperatorIdentity

// scopedIdentityID resolves the owner key for an owner-scoped store call (Phase 36 MUSR-01):
// the authenticated principal when present, else the `local` fallback so the operator is
// never self-locked-out of their own conversations/approvals by the RLS owner policy.
func scopedIdentityID(ctx context.Context) string {
	if id := principalFrom(ctx); id != "" {
		return id
	}
	return localIdentityID
}

// scopedCtx returns ctx carrying the request's scoped identity, for the store calls that take
// only a context — LoadHistory, SearchConversationTurns, ListBranches, SetTitleIfNull and the
// rot-events read. Their *ForIdentity siblings take the identity as an argument; these have
// nowhere to put it but the context, and since migration 0089 an unscoped call sees nothing.
//
// It is applied per call site rather than as middleware ON PURPOSE: planting an identity on
// the REQUEST context would make principalFrom report a principal for an unauthenticated
// request, and RequireAuth/RequireCapability would then admit it. Measured — the middleware
// version turned every unauthenticated governance 401 into a 200. The identity belongs on the
// context handed to the store, never on the one the auth gate reads.
func scopedCtx(ctx context.Context) context.Context {
	return identityctx.WithIdentityID(ctx, scopedIdentityID(ctx))
}

// wantsHTML reports whether the request is a browser navigation (an Accept header that
// prefers text/html) rather than an API/XHR call. RequireAuth redirects a browser GET
// to the login page but 401s an API request, so a fetch() gets a clean status instead
// of an HTML login page.
func wantsHTML(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}
