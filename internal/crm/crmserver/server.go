// Package crmserver serves the CRM to the people of Aura, over MCP.
package crmserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/mcpresource"
)

const (
	// maxBodyBytes lets in the longest formatted text a record keeps, 200 KB, with the rest of the record: JSON
	// writes six bytes for one at most, as Go does for a `&`. Aura's route has the same (internal/agui/crm_api.go).
	maxBodyBytes = 6*200_000 + 64<<10
	emailClaim   = "email"
	nameClaim    = "name"
	// roleHeader is what Aura says of the person on this call. A token lives 12 hours, and a role
	// withdrawn in Aura must not.
	roleHeader = "X-Aura-Identity-Role"
)

// RequiredClaims are what a token must say of the person beside who issued it. The Config given to
// New asks for them.
var RequiredClaims = []string{emailClaim, nameClaim}

// New answers for store at /mcp and under /api/v1/ to whoever verify accepts, once signed in to the CRM.
func New(store *crm.Store, cfg mcpresource.Config, verify auth.TokenVerifier) http.Handler {
	server := NewMCP(store)
	// A list answers whole texts, and Go writes six bytes for each of their marks.
	cfg.JSONResponse = true
	// The routes have no such call: theirs is the config without it.
	tools := cfg
	tools.Large = &mcpresource.LargeCall{Tool: uploadFileTool, MaxBody: largestCall, AtOnce: filesAtOnce}
	mux := mcpresource.Mux(tools, verify, maxBodyBytes, server, signedIn(store))
	mux.Handle("/api/v1/", mcpresource.Handler(cfg, verify, maxBodyBytes, signedIn(store)(restRoutes(store))))
	addFileRoutes(mux, store)
	return mux
}

// NewMCP is the server of the CRM's tools. A call reaches it with the person New has signed in.
func NewMCP(store *crm.Store) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "aura-crm", Title: "CRM", Version: "1.0.0"}, nil)
	addOverviewTools(server, store)
	addRecordTools(server, store)
	addSearchTool(server, store)
	addCreateTools(server, store)
	addChangeTools(server, store)
	addFileTools(server, store)
	return server
}

type callerKey struct{}

// signedIn lets through the requests of a person the CRM knows, or meets now, with the Caller in
// the request's context.
func signedIn(store *crm.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims := claimsOf(auth.TokenInfoFromContext(r.Context()))
			caller, err := store.SignIn(r.Context(), claims, crm.ParseRole(r.Header.Get(roleHeader)))
			if errors.Is(err, crm.ErrEmailTaken) {
				slog.Warn("crm: a new person is refused", "subject", claims.Subject, "error", err)
				w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
				http.Error(w, "Un altro account del CRM usa già questa email.", http.StatusUnauthorized)
				return
			}
			if err != nil {
				// A caller who hung up is not a failure of the CRM, and nobody reads the answer.
				if r.Context().Err() != nil {
					return
				}
				slog.Error("crm: nobody can be signed in", "subject", claims.Subject, "error", err)
				w.Header().Set("Retry-After", "5")
				http.Error(w, "Il CRM non è disponibile, riprova tra poco.", http.StatusServiceUnavailable)
				return
			}
			caller.Base = "http://" + r.Host
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, caller)))
		})
	}
}

// claimsOf reads what the verifier found in the token.
func claimsOf(token *auth.TokenInfo) crm.Claims {
	text := func(name string) string {
		value, _ := token.Extra[name].(string)
		return value
	}
	return crm.Claims{
		Issuer: text(mcpresource.IssuerClaim), Subject: text(mcpresource.SubjectClaim),
		Name: text(nameClaim), Email: text(emailClaim),
	}
}
