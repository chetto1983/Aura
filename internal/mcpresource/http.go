package mcpresource

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

const (
	metadataPath      = "/.well-known/oauth-protected-resource"
	retryAfterSeconds = "5"
)

// Mux serves the MCP server behind the token check, the resource metadata a client reads to
// learn where to sign in, and the liveness probe. Each of between stands after the token check and
// before the server, the first outermost: it reads the token's claims from the request
// (auth.TokenInfoFromContext), and what it puts in the request's context reaches the tools.
func Mux(cfg Config, verify auth.TokenVerifier, maxBody int64, server *mcp.Server, between ...func(http.Handler) http.Handler) *http.ServeMux {
	most := maxBody
	if cfg.Large != nil {
		most = max(maxBody, cfg.Large.MaxBody)
	}
	next := statelessHandler(server, most, cfg.JSONResponse)
	for _, wrap := range slices.Backward(between) {
		next = wrap(next)
	}
	handler := Handler(cfg, verify, maxBody, next)
	metadata := protectedResourceMetadata(cfg)

	mux := http.NewServeMux()
	mux.Handle("/mcp", handler)
	mux.Handle("/mcp/", handler)
	mux.Handle(metadataPath, metadata)
	mux.Handle(metadataPath+"/mcp", metadata)
	mux.Handle(metadataPath+"/mcp/", metadata)
	// Liveness must not touch the database: a probe that fails when the database blips
	// would restart this process for someone else's outage.
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	return mux
}

// Handler lets a request through to next only with a bearer token verify accepts, and only
// with a body of at most maxBody bytes, but for the tool of cfg.Large. A token verify cannot judge (ErrKeysUnavailable) is
// answered 503.
func Handler(cfg Config, verify auth.TokenVerifier, maxBody int64, next http.Handler) http.Handler {
	if cfg.Large != nil {
		next = largeCallHandler(maxBody, *cfg.Large, next)
	} else {
		next = cappedBodyHandler(maxBody, next)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// auth.RequireBearerToken answers 500 to every error it does not know, so the token is
		// judged here first and the middleware is handed the result. A header it reads as a
		// bearer and bearerToken does not leaves info nil, which it refuses.
		var info *auth.TokenInfo
		var err error
		if raw, ok := bearerToken(r); ok {
			info, err = verify(r.Context(), raw, r)
		}
		if errors.Is(err, ErrKeysUnavailable) {
			w.Header().Set("Retry-After", retryAfterSeconds)
			http.Error(w, ErrKeysUnavailable.Error(), http.StatusServiceUnavailable)
			return
		}
		judged := func(context.Context, string, *http.Request) (*auth.TokenInfo, error) { return info, err }
		auth.RequireBearerToken(judged, &auth.RequireBearerTokenOptions{
			ResourceMetadataURL: requestResourceURL(r, metadataPath+"/mcp/"),
			Scopes:              []string{cfg.Scope},
		})(next).ServeHTTP(w, r)
	})
}

// bearerToken reads the header as auth.RequireBearerToken does.
func bearerToken(r *http.Request) (string, bool) {
	fields := strings.Fields(r.Header.Get("Authorization"))
	if len(fields) != 2 || !strings.EqualFold(fields[0], "bearer") {
		return "", false
	}
	return fields[1], true
}

// statelessHandler is stateless because go-sdk v1.9.0 serves protocol 2026-07-28 only on a
// stateless handler (mcp/streamable.go, the stateful branch answers -32022 with the legacy
// versions). Measured 2026-12-04 on the memory server. A server built on this package must
// therefore need no session: identity and actor come from each request's token and headers, no
// tool sends a server-to-client request, and the tool set never changes at runtime. Legacy
// clients still work.
//
// The SDK bounds a body too, at 4 MiB unless it is told otherwise: maxBody is the one limit.
func statelessHandler(server *mcp.Server, maxBody int64, jsonResponse bool) http.Handler {
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true, MaxRequestBodyBytes: maxBody, JSONResponse: jsonResponse})
}

func requestResourceURL(r *http.Request, path string) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host + path
}

func protectedResourceMetadata(cfg Config) http.Handler {
	return auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:             cfg.Resource,
		AuthorizationServers: cfg.issuerNames(),
		ScopesSupported:      []string{cfg.Scope},
	})
}

func cappedBodyHandler(maxBytes int64, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Body == nil {
			next.ServeHTTP(w, request)
			return
		}
		body, isRead := readBody(w, request, maxBytes)
		if !isRead {
			return
		}
		request.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, request)
	})
}

const tooLarge = "request body too large"

// readBody reads a body of at most maxBytes, and answers the request itself when it cannot.
func readBody(w http.ResponseWriter, request *http.Request, maxBytes int64) ([]byte, bool) {
	limited := http.MaxBytesReader(w, request.Body, maxBytes)
	body, err := io.ReadAll(limited)
	if closeErr := limited.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			http.Error(w, tooLarge, http.StatusRequestEntityTooLarge)
			return nil, false
		}
		http.Error(w, "cannot read request body", http.StatusBadRequest)
		return nil, false
	}
	return body, true
}
