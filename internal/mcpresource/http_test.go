package mcpresource

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

const testBodyCap = 1 << 20

func resourceConfig(fixture *authFixture, requiredClaims ...string) Config {
	return Config{
		Issuers:  []Issuer{{Name: fixture.issuer, JWKSURL: fixture.server.URL}},
		Resource: testResource, Scope: testScope,
		RequiredClaims: requiredClaims,
	}
}

// personClaims is a complete token for a server that asks for an email and a name; each
// override replaces one claim, and a nil override removes it.
func personClaims(fixture *authFixture, overrides map[string]any) map[string]any {
	claims := map[string]any{
		"iss": fixture.issuer, "aud": testResource, "sub": "anna", "scope": testScope,
		"exp": time.Now().Add(time.Hour), "email": "anna@example.test", "name": "Anna",
	}
	for name, value := range overrides {
		if value == nil {
			delete(claims, name)
			continue
		}
		claims[name] = value
	}
	return claims
}

func call(handler http.Handler, path, bearer, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "http://memory.example"+path, strings.NewReader(body))
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
}

// Aura restarts, and for some seconds nothing serves its keys. A 401 would send every client
// to sign in again; 503 says the token was not judged, and the same token works afterwards.
func TestKeysOutOfReachAnswer503(t *testing.T) {
	fixture := newAuthFixture(t)
	config := resourceConfig(fixture)
	token := fixture.token(t, testResource, "anna", testScope, time.Now().Add(time.Hour))
	handler := Handler(config, NewVerifier(config, nil).Verify, testBodyCap, okHandler())

	address, keys := fixture.server.Listener.Addr().String(), fixture.server.Config.Handler
	fixture.server.Close()
	rec := call(handler, "/mcp/", token, "{}")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("keys out of reach: status = %d, want 503; body=%s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Retry-After"); got != "5" {
		t.Fatalf("Retry-After = %q, want 5", got)
	}
	if got, ok := rec.Header()["Www-Authenticate"]; ok {
		t.Fatalf("a 503 must not ask the client to sign in again: WWW-Authenticate = %q", got)
	}
	if strings.Contains(rec.Body.String(), address) {
		t.Fatalf("the answer names the internal address of the keys: %s", rec.Body)
	}

	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	back := httptest.NewUnstartedServer(keys)
	_ = back.Listener.Close()
	back.Listener = listener
	back.Start()
	defer back.Close()
	if rec := call(handler, "/mcp/", token, "{}"); rec.Code != http.StatusOK {
		t.Fatalf("keys back: status = %d, want 200; body=%s", rec.Code, rec.Body)
	}
}

// The keys are fetched again every jwksCacheTTL, so a restart shorter than that is mostly not
// noticed. Callers arriving together while the keys are out of reach get 503, none a 401.
func TestKeptKeysCoverAShortRestart(t *testing.T) {
	fixture := newAuthFixture(t)
	config := resourceConfig(fixture)
	verifier := NewVerifier(config, nil)
	start := time.Now()
	now := start
	verifier.now = func() time.Time { return now }
	token := fixture.token(t, testResource, "anna", testScope, start.Add(time.Hour))
	handler := Handler(config, verifier.Verify, testBodyCap, okHandler())
	callTogether := func(want int) {
		t.Helper()
		codes := make(chan int, 16)
		for range cap(codes) {
			go func() { codes <- call(handler, "/mcp/", token, "{}").Code }()
		}
		for range cap(codes) {
			if got := <-codes; got != want {
				t.Errorf("status = %d, want %d", got, want)
			}
		}
	}

	callTogether(http.StatusOK)
	fixture.server.Close()
	now = start.Add(jwksCacheTTL - time.Second)
	callTogether(http.StatusOK)
	now = start.Add(jwksCacheTTL)
	callTogether(http.StatusServiceUnavailable)
}

// Every way of not getting the keys is the server's fault, not the token's.
func TestUnusableKeysAnswer503(t *testing.T) {
	fixture := newAuthFixture(t)
	token := fixture.token(t, testResource, "anna", testScope, time.Now().Add(time.Hour))
	for name, answer := range map[string]http.HandlerFunc{
		"an error status": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
		"a redirect":      func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/login", http.StatusFound) },
		"not keys":        func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>booting</html>") },
	} {
		t.Run(name, func(t *testing.T) {
			keys := httptest.NewServer(answer)
			defer keys.Close()
			config := resourceConfig(fixture)
			config.Issuers = []Issuer{NewIssuer(fixture.issuer, keys.URL)}
			rec := call(Handler(config, NewVerifier(config, nil).Verify, testBodyCap, okHandler()), "/mcp/", token, "{}")
			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("status = %d, want 503; body=%s", rec.Code, rec.Body)
			}
		})
	}
}

func TestMissingRequiredClaimIs401(t *testing.T) {
	fixture := newAuthFixture(t)
	config := resourceConfig(fixture, "email", "name")
	handler := Handler(config, NewVerifier(config, fixture.server.Client()).Verify, testBodyCap, okHandler())
	for name, tc := range map[string]struct {
		overrides map[string]any
		status    int
	}{
		"complete":      {status: http.StatusOK},
		"no email":      {overrides: map[string]any{"email": nil}, status: http.StatusUnauthorized},
		"blank email":   {overrides: map[string]any{"email": "  "}, status: http.StatusUnauthorized},
		"no name":       {overrides: map[string]any{"name": nil}, status: http.StatusUnauthorized},
		"email no text": {overrides: map[string]any{"email": 42}, status: http.StatusUnauthorized},
	} {
		t.Run(name, func(t *testing.T) {
			rec := call(handler, "/mcp/", fixture.Sign(t, personClaims(fixture, tc.overrides)), "{}")
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.status, rec.Body)
			}
		})
	}
}

func TestRequiredClaimsReachTheHandler(t *testing.T) {
	fixture := newAuthFixture(t)
	config := resourceConfig(fixture, "email", "name")
	var seen *auth.TokenInfo
	handler := Handler(config, NewVerifier(config, fixture.server.Client()).Verify, testBodyCap,
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = auth.TokenInfoFromContext(r.Context()) }))

	token := fixture.Sign(t, personClaims(fixture, map[string]any{"name": " Anna ", "client_id": "claude-code"}))
	if rec := call(handler, "/mcp/", token, "{}"); rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body)
	}
	for name, want := range map[string]string{
		"email": "anna@example.test", "name": "Anna",
		"iss": fixture.issuer, "sub": "anna", "client_id": "claude-code",
	} {
		if seen.Extra[name] != want {
			t.Errorf("Extra[%q] = %v, want %q", name, seen.Extra[name], want)
		}
	}
}

// Handler judges the token before the SDK's middleware sees it: a header the two would read
// differently must end in a refusal, never in an unjudged call.
func TestOnlyABearerHeaderReachesTheServer(t *testing.T) {
	fixture := newAuthFixture(t)
	config := resourceConfig(fixture)
	handler := Handler(config, NewVerifier(config, fixture.server.Client()).Verify, testBodyCap, okHandler())
	token := fixture.token(t, testResource, "anna", testScope, time.Now().Add(time.Hour))
	for header, status := range map[string]int{
		"Bearer " + token:            http.StatusOK,
		"bearer \t " + token:         http.StatusOK,
		"":                           http.StatusUnauthorized,
		token:                        http.StatusUnauthorized,
		"Bearer":                     http.StatusUnauthorized,
		"Basic " + token:             http.StatusUnauthorized,
		"Bearer " + token + " extra": http.StatusUnauthorized,
	} {
		req := httptest.NewRequest(http.MethodPost, testResource, nil)
		req.Header.Set("Authorization", header)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Errorf("header %.12q: status = %d, want %d", header, rec.Code, status)
		}
	}
}

func TestMuxServesEveryAddress(t *testing.T) {
	fixture := newAuthFixture(t)
	config := resourceConfig(fixture)
	server := mcp.NewServer(&mcp.Implementation{Name: "mux-test", Version: "1"}, nil)
	mux := Mux(config, NewVerifier(config, fixture.server.Client()).Verify, 256, server)

	health := httptest.NewRecorder()
	mux.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/health", nil))
	if health.Code != http.StatusOK || health.Body.String() != `{"status":"ok"}` {
		t.Fatalf("/health = %d %q", health.Code, health.Body)
	}
	for _, path := range []string{
		"/.well-known/oauth-protected-resource",
		"/.well-known/oauth-protected-resource/mcp",
		"/.well-known/oauth-protected-resource/mcp/",
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		var metadata oauthex.ProtectedResourceMetadata
		if err := json.NewDecoder(rec.Body).Decode(&metadata); err != nil || metadata.Resource != testResource {
			t.Fatalf("%s = %d, resource %q, %v", path, rec.Code, metadata.Resource, err)
		}
	}

	token := fixture.token(t, testResource, "anna", testScope, time.Now().Add(time.Hour))
	oversized := `{"jsonrpc":"2.0","method":"` + strings.Repeat("x", 256) + `"}`
	for _, path := range []string{"/mcp", "/mcp/"} {
		if rec := call(mux, path, "", "{}"); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s without a token = %d, want 401", path, rec.Code)
		}
		if rec := call(mux, path, token, oversized); rec.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s with an oversized body = %d, want 413", path, rec.Code)
		}
	}
}

// What stands between the check and the server sees the token's claims, may answer by itself, and
// passes the tools what it finds out, on a stateless server too.
func TestMuxPutsMiddlewareBetweenTheTokenAndTheTools(t *testing.T) {
	fixture := newAuthFixture(t)
	config := resourceConfig(fixture, "email")
	type found struct{}
	server := mcp.NewServer(&mcp.Implementation{Name: "between-test", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "who"}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		who, _ := ctx.Value(found{}).(string)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: who}}}, nil, nil
	})
	var order []string
	outer := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "outer")
			if r.Header.Get("X-Refuse") != "" {
				http.Error(w, "refused", http.StatusTeapot)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	inner := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "inner")
			email := auth.TokenInfoFromContext(r.Context()).Extra["email"]
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), found{}, email)))
		})
	}
	mux := Mux(config, NewVerifier(config, fixture.server.Client()).Verify, testBodyCap, server, outer, inner)

	const body = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"who","arguments":{}}}`
	if rec := call(mux, "/mcp", "", body); rec.Code != http.StatusUnauthorized || order != nil {
		t.Fatalf("without a token: %d, and the middleware ran: %v", rec.Code, order)
	}
	token := fixture.Sign(t, personClaims(fixture, nil))
	for refuse, want := range map[string]int{"": http.StatusOK, "yes": http.StatusTeapot} {
		order = nil
		req := httptest.NewRequest(http.MethodPost, "http://memory.example/mcp", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Refuse", refuse)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("X-Refuse %q: %d, want %d; %s", refuse, rec.Code, want, rec.Body)
		}
		if refuse == "" && (!strings.Contains(rec.Body.String(), "anna@example.test") || !slices.Equal(order, []string{"outer", "inner"})) {
			t.Fatalf("order %v, answer %s", order, rec.Body)
		}
	}
}

func TestCappedBodyHandlerRejectsOversizedBodyBeforeDispatch(t *testing.T) {
	called := false
	handler := cappedBodyHandler(4, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		called = true
	}))
	request := httptest.NewRequest(http.MethodPost, "/mcp/", strings.NewReader("12345"))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusRequestEntityTooLarge)
	}
	if called {
		t.Fatal("oversized request reached MCP decoder")
	}
}

func TestCappedBodyHandlerRestoresAcceptedBody(t *testing.T) {
	handler := cappedBodyHandler(4, http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("read restored body: %v", err)
		}
		_, _ = w.Write(body)
	}))
	request := httptest.NewRequest(http.MethodPost, "/mcp/", bytes.NewBufferString("1234"))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.String() != "1234" {
		t.Fatalf("response = %d %q", response.Code, response.Body.String())
	}
}
