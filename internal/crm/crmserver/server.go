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
	maxBodyBytes = 1 << 20
	emailClaim   = "email"
	nameClaim    = "name"
	// roleHeader is what Aura says of the person on this call. A token lives 12 hours, and a role
	// withdrawn in Aura must not.
	roleHeader = "X-Aura-Identity-Role"
)

// RequiredClaims are what a token must say of the person beside who issued it. The Config given to
// New asks for them.
var RequiredClaims = []string{emailClaim, nameClaim}

// New answers for store at /mcp to whoever verify accepts, once signed in to the CRM.
func New(store *crm.Store, cfg mcpresource.Config, verify auth.TokenVerifier) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "aura-crm", Title: "CRM", Version: "1.0.0"}, nil)
	addOverviewTools(server, store)
	return mcpresource.Mux(cfg, verify, maxBodyBytes, server, signedIn(store))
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
				slog.Error("crm: nobody can be signed in", "subject", claims.Subject, "error", err)
				w.Header().Set("Retry-After", "5")
				http.Error(w, "Il CRM non è disponibile, riprova tra poco.", http.StatusServiceUnavailable)
				return
			}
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

// errInternal is all a caller learns of a failure that is not theirs. The log has the rest.
var errInternal = errors.New("Il CRM non è riuscito a rispondere, riprova tra poco.") //nolint:staticcheck,revive // read by people, in the cockpit

// addReadTool serves a tool that changes nothing, whose answer is JSON.
func addReadTool[In, Out any](server *mcp.Server, tool *mcp.Tool, answer func(context.Context, crm.Caller, In) (Out, error)) {
	closed := false
	tool.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: &closed, OpenWorldHint: &closed}
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, input In) (*mcp.CallToolResult, Out, error) {
		caller, _ := ctx.Value(callerKey{}).(crm.Caller)
		out, err := answer(ctx, caller, input)
		if err != nil {
			slog.Error("crm: a tool failed", "tool", tool.Name, "error", err)
			return nil, out, errInternal
		}
		return nil, out, nil
	})
}
