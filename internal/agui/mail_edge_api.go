package agui

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// The mail client is Gofer's own web UI, served by Caddy under /MailClient on the cockpit's
// origin (spec 2026-12-02 §10). Caddy's forward_auth asks this endpoint who the person is
// for every request it sends there, assets and live updates included: RequireAuth checks the
// cockpit session in front of it, and this answers with a short-lived first-party assertion
// of the identity for Gofer, which Caddy copies onto the request.

// MailEdgeIdentityPath is the endpoint Caddy's forward_auth asks (caddy/Caddyfile). Its
// refusal sends a browser to /login with the mail-client page in `next` (loginTarget).
const MailEdgeIdentityPath = "/api/mail/edge-identity"

// MailEdgeIdentityHeader carries the assertion; Caddy's forward_auth copies it to Gofer
// (GOFER_EDGE_IDENTITY_HEADER) after stripping any copy the browser sent.
const MailEdgeIdentityHeader = "X-Aura-Identity"

// ErrMailEdgeNotHuman is what a mint answers for an identity that is not a person: only a
// person has a mailbox to open.
var ErrMailEdgeNotHuman = errors.New("agui: only a person's identity opens the mail client")

// mailEdgeReissueBefore is how long before its expiry a cached assertion is replaced, so the
// one Caddy forwards never expires on its way to Gofer.
const mailEdgeReissueBefore = 60 * time.Second

type mailEdgeMint func(ctx context.Context, identityID string) (token string, expires time.Time, err error)

// mailEdgeIdentity caches one assertion per identity: minting reads the identity's profile
// from Postgres, and forward_auth fires on every request the mail client makes.
type mailEdgeIdentity struct {
	mint mailEdgeMint
	now  func() time.Time
	mu   sync.Mutex
	byID map[string]*mailEdgeEntry
}

// mailEdgeEntry's lock serializes minting per identity, so the burst of first requests a page
// makes mints once.
type mailEdgeEntry struct {
	mu      sync.Mutex
	token   string
	expires time.Time
}

// NewMailEdgeIdentityHandler answers GET /api/mail/edge-identity behind RequireAuth: 204 with
// the assertion mint makes for the signed-in identity, 403 for an identity that is not a
// person, 401 with no principal, 503 when minting fails. Nothing failed is cached.
func NewMailEdgeIdentityHandler(mint func(ctx context.Context, identityID string) (token string, expires time.Time, err error)) http.Handler {
	return newMailEdgeIdentity(mint, time.Now)
}

func newMailEdgeIdentity(mint mailEdgeMint, now func() time.Time) *mailEdgeIdentity {
	return &mailEdgeIdentity{mint: mint, now: now, byID: map[string]*mailEdgeEntry{}}
}

func (h *mailEdgeIdentity) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// Only the principal RequireAuth bound counts: with auth off it binds none, and no
	// assertion is made for whoever a context might otherwise name.
	identityID, _ := r.Context().Value(principalKey{}).(string)
	if identityID == "" {
		writeJSONStatus(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	token, err := h.assertion(r.Context(), identityID)
	switch {
	case errors.Is(err, ErrMailEdgeNotHuman):
		writeJSONStatus(w, http.StatusForbidden, map[string]string{"error": "not_a_person"})
	case err != nil:
		slog.Warn("mail edge: no identity assertion", "identity_id", identityID, "err", err)
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "mail_identity_unavailable"})
	default:
		w.Header().Set(MailEdgeIdentityHeader, token)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *mailEdgeIdentity) assertion(ctx context.Context, identityID string) (string, error) {
	h.mu.Lock()
	entry := h.byID[identityID]
	if entry == nil {
		entry = &mailEdgeEntry{}
		h.byID[identityID] = entry
	}
	h.mu.Unlock()

	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.token != "" && h.now().Add(mailEdgeReissueBefore).Before(entry.expires) {
		return entry.token, nil
	}
	token, expires, err := h.mint(ctx, identityID)
	if err != nil {
		return "", err
	}
	entry.token, entry.expires = token, expires
	return token, nil
}
