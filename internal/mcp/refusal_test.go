package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// googleRefusal is what mapstools.googleapis.com answered a tools/call without a key, measured
// 2026-12-13: a 403 whose body is a JSON-RPC RESULT, which go-sdk v1.9.0 drops for "Forbidden".
const googleRefusal = `{"id":2,"jsonrpc":"2.0","result":{"content":[{"text":"Permission denied on the service.","type":"text"}],"isError":true}}`

// startRefusingSDKServer serves a real SDK endpoint that answers every tools/call with status and
// body, as Google's Maps MCP does without a key, while initialize and tools/list pass.
func startRefusingSDKServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := newSDKFixtureServer(1, 0)
	handler := sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server { return srv }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		if bytes.Contains(raw, []byte(`"tools/call"`)) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		for session := range srv.Sessions() {
			_ = session.Close()
		}
		ts.Close()
	})
	return ts
}

func openRefusing(t *testing.T, ts *httptest.Server, env ...string) *sdkmcp.ClientSession {
	t.Helper()
	server := ManagedServer{Type: ServerTypeStreamableHTTP, URL: ts.URL, Env: env}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	session, err := OpenSDKSession(ctx, "maps", server, RuntimeEgressPolicy(false, server), SessionOptions{})
	if err != nil {
		t.Fatalf("OpenSDKSession: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func callWatched(t *testing.T, session *sdkmcp.ClientSession) (Refusal, bool, error) {
	t.Helper()
	ctx, refused := WatchRefusals(context.Background())
	_, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "echo", Arguments: map[string]any{"text": "x"}})
	r, ok := refused()
	return r, ok, err
}

func TestARefusedCallRecordsTheServersText(t *testing.T) {
	session := openRefusing(t, startRefusingSDKServer(t, http.StatusForbidden, googleRefusal), "MCP_OAUTH_DISABLED=true")
	r, ok, err := callWatched(t, session)
	if err == nil {
		t.Fatal("CallTool succeeded against a 403")
	}
	if !ok || r != (Refusal{Status: http.StatusForbidden, Text: "Permission denied on the service."}) {
		t.Fatalf("refusal = %+v, %v, want 403 with Google's text", r, ok)
	}
}

// With no OAuth settings a remote server carries an authorization handler, and the SDK hands it
// the 403 before any error forms; the refusal must survive that round.
func TestARefusalSurvivesTheAuthorizationRetry(t *testing.T) {
	session := openRefusing(t, startRefusingSDKServer(t, http.StatusForbidden, googleRefusal))
	r, ok, err := callWatched(t, session)
	if err == nil {
		t.Fatal("CallTool succeeded against a 403")
	}
	if !ok || r.Text != "Permission denied on the service." {
		t.Fatalf("refusal = %+v, %v, want Google's text after the authorization round", r, ok)
	}
}

// The peek must hand the SDK the body it would have read: a JSON-RPC error still reaches the
// caller as the SDK formats it.
func TestTheSDKStillReadsARefusedBody(t *testing.T) {
	body := `{"jsonrpc":"2.0","id":2,"error":{"code":-32001,"message":"quota exhausted for this key"}}`
	session := openRefusing(t, startRefusingSDKServer(t, http.StatusForbidden, body), "MCP_OAUTH_DISABLED=true")
	r, ok, err := callWatched(t, session)
	if err == nil || !strings.Contains(err.Error(), "quota exhausted for this key") {
		t.Fatalf("CallTool error = %v, want the SDK's own JSON-RPC error", err)
	}
	if !ok || r.Text != "quota exhausted for this key" {
		t.Fatalf("refusal = %+v, %v", r, ok)
	}
}

func TestAnUnwatchedOrSuccessfulCallRecordsNothing(t *testing.T) {
	session := openRefusing(t, startRefusingSDKServer(t, http.StatusInternalServerError, "boom"), "MCP_OAUTH_DISABLED=true")
	if _, ok, _ := callWatched(t, session); ok {
		t.Fatal("a 500 was recorded as a refusal")
	}
}

// Concurrent requests keep their own slots: each is refused with its own text, and the server
// answers only once all of them are in flight, so a shared slot would show. It runs at the
// transport because go-sdk v1.9.0 fails a whole session on a 403 whose body is not JSON-RPC
// (streamable.go, failConnection), and a call written after that never reaches the wire: through
// a session, how many calls are in flight together depends on the runner's timing.
func TestConcurrentRefusalsStayInTheirOwnSlot(t *testing.T) {
	texts := []string{"first", "second", "third", "fourth"}
	var arrived sync.WaitGroup
	arrived.Add(len(texts))
	allIn := make(chan struct{})
	go func() { arrived.Wait(); close(allIn) }()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived.Done()
		<-allIn
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "denied for "+r.URL.Query().Get("call"))
	}))
	t.Cleanup(ts.Close)
	client := withRefusalWatch(ts.Client())
	var wg sync.WaitGroup
	for _, text := range texts {
		wg.Go(func() {
			ctx, refused := WatchRefusals(context.Background())
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"?call="+text, nil)
			resp, err := client.Do(req)
			if err != nil {
				t.Errorf("call %q: %v", text, err)
				return
			}
			_ = resp.Body.Close()
			if r, ok := refused(); !ok || r.Text != "denied for "+text {
				t.Errorf("call %q: refusal = %+v, %v", text, r, ok)
			}
		})
	}
	wg.Wait()
}

// A refusal answered by a later attempt (a retry after authorization, a busy retry) is no longer
// the call's last word.
func TestALaterAnswerClearsTheRefusal(t *testing.T) {
	var calls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(ts.Close)
	client := withRefusalWatch(ts.Client())
	ctx, refused := WatchRefusals(context.Background())
	for range 2 {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL, nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	if r, ok := refused(); ok {
		t.Fatalf("refusal = %+v after a 500 answered the retry", r)
	}
}

// A 413 is an answer to a request the server did not take. Only when nothing of the call went before it
// does it say that the call did nothing: with an answer before it, or a request lost before or after, it
// cannot tell.
func TestARequestTooLargeIsNotSentOnlyWhenItIsTheFirst(t *testing.T) {
	const lost = 0
	base := errors.New(`sending "tools/call": Request Entity Too Large`)
	for name, c := range map[string]struct {
		before []int
		unread bool
		after  []int
	}{
		"the first request":                {nil, true, nil},
		"after the sign-in it asked for":   {[]int{http.StatusUnauthorized}, true, nil},
		"the same one sent again":          {[]int{http.StatusRequestEntityTooLarge}, true, nil},
		"after an answer":                  {[]int{http.StatusOK}, false, nil},
		"after an answer and a sign-in":    {[]int{http.StatusAccepted, http.StatusUnauthorized}, false, nil},
		"after a fault of the server":      {[]int{http.StatusBadGateway}, false, nil},
		"after a request lost on its way":  {[]int{lost}, false, nil},
		"before a request lost on its way": {nil, false, []int{lost}},
	} {
		statuses := slices.Concat(c.before, []int{http.StatusRequestEntityTooLarge}, c.after)
		// A lost request ends its connection, so the next one is served by another goroutine.
		answers := make(chan int, len(statuses))
		for _, status := range statuses {
			answers <- status
		}
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			status := <-answers
			if status == lost {
				panic(http.ErrAbortHandler)
			}
			w.WriteHeader(status)
		}))
		client := withRefusalWatch(ts.Client())
		ctx, refused := WatchRefusals(context.Background())
		for range statuses {
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL, strings.NewReader("x"))
			if resp, err := client.Do(req); err == nil {
				_ = resp.Body.Close()
			}
		}
		ts.Close()
		r, ok := refused()
		if !ok || r.Status != http.StatusRequestEntityTooLarge || r.Unread != c.unread {
			t.Errorf("%s: refusal %+v, %v; want a 413 with unread %v", name, r, ok, c.unread)
			continue
		}
		err := RefusalError("mail", base, r)
		if errors.Is(err, ErrNotSent) != c.unread || !errors.Is(err, base) || strings.Contains(err.Error(), "credential") {
			t.Errorf("%s: %v (not sent %v)", name, err, errors.Is(err, ErrNotSent))
		}
	}
}

func TestRefusalTextShapes(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("é", 10_000)
	for name, tc := range map[string]struct{ body, want string }{
		"json-rpc result": {googleRefusal, "Permission denied on the service."},
		"json-rpc error":  {`{"jsonrpc":"2.0","id":1,"error":{"code":1,"message":"bad key"}}`, "bad key"},
		"plain text":      {"Forbidden by policy\n", "Forbidden by policy"},
		"long text":       {long, strings.Repeat("é", 300)},
		"not utf-8":       {"\xff\xfe\xfd", ""},
		"cut mid-rune":    {"denied: caffè"[:len("denied: caffè")-1], "denied: caff"},
		"json, no rpc":    {`{"detail":"Not authenticated"}`, `{"detail":"Not authenticated"}`},
		"empty":           {"", ""},
	} {
		got := refusalText([]byte(tc.body))
		if got != tc.want {
			t.Errorf("%s: refusalText = %q (%d runes), want %q", name, got, utf8.RuneCountInString(got), tc.want)
		}
	}
}

func TestRefusalErrorWording(t *testing.T) {
	t.Parallel()
	base := errors.New(`sending "tools/call": Forbidden`)
	got := RefusalError("maps-aura-misura", base, Refusal{Status: 403, Text: "Permission denied on the service."})
	want := `the server refused the call (HTTP 403): "Permission denied on the service." ` +
		`Its credential is set by an operator in Strumenti → Connettori → "maps-aura-misura" → "Dettagli tecnici" → "Modifica ambiente", ` +
		`as an HTTP header or a Bearer token; Aura cannot change it. ` +
		`(sending "tools/call": Forbidden)`
	if got.Error() != want {
		t.Fatalf("RefusalError =\n%s\nwant\n%s", got, want)
	}
	if !errors.Is(got, base) {
		t.Fatal("RefusalError does not wrap the SDK's error")
	}
	signIn := fmt.Errorf(`sending "tools/call": %w`, ErrOAuthAuthorizationRequired)
	if got := RefusalError("crm", signIn, Refusal{Status: 401}); got != signIn {
		t.Fatalf("an identity's missing sign-in was explained as an operator credential: %q", got)
	}
	bare := RefusalError("maps", base, Refusal{Status: 401})
	if !strings.HasPrefix(bare.Error(), "the server refused the call (HTTP 401): Its credential") {
		t.Fatalf("RefusalError without text = %q", bare)
	}
	long := RefusalError("maps-aura-misura", base, Refusal{Status: 403, Text: strings.Repeat("é", refusalTextRunes)})
	if n := len(long.Error()); n >= 2048 {
		t.Fatalf("a refusal with the longest text is %d bytes, over the 2048-byte error cap", n)
	}
}
