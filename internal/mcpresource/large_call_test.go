package mcpresource

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func toolCall(name string, size int) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":{"a":"` + strings.Repeat("x", size) + `"}}}`
}

// Only the large tool has its room, and only up to its own limit. What passes reaches the server whole.
func TestLargeCall(t *testing.T) {
	var reached string
	handler := largeCallHandler(200, LargeCall{Tool: "big", MaxBody: 1000, AtOnce: 1}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		reached = string(body)
		w.WriteHeader(http.StatusOK)
	}))
	atLimit := toolCall("big", 1000-len(toolCall("big", 0)))
	for name, test := range map[string]struct {
		body string
		want int
	}{
		"small, any tool":           {toolCall("small", 10), http.StatusOK},
		"no body":                   {"", http.StatusOK},
		"large, another tool":       {toolCall("small", 300), http.StatusRequestEntityTooLarge},
		"large, not a call":         {strings.Replace(toolCall("big", 300), "tools/call", "tools/list", 1), http.StatusRequestEntityTooLarge},
		"large, several calls":      {"[" + toolCall("big", 300) + "]", http.StatusRequestEntityTooLarge},
		"large, not JSON":           {strings.Repeat("x", 300), http.StatusRequestEntityTooLarge},
		"large, the name elsewhere": {strings.Replace(toolCall("small", 300), `"a"`, `"name":"big","a"`, 1), http.StatusRequestEntityTooLarge},
		"at its limit":              {atLimit, http.StatusOK},
		"a byte over it":            {atLimit + " ", http.StatusRequestEntityTooLarge},
	} {
		reached = "nothing"
		answered := httptest.NewRecorder()
		handler.ServeHTTP(answered, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(test.body)))
		if answered.Code != test.want {
			t.Errorf("%s: %d, want %d", name, answered.Code, test.want)
		}
		if want := map[bool]string{true: test.body, false: "nothing"}[test.want == http.StatusOK]; reached != want {
			t.Errorf("%s: %d bytes reach the server, want %d", name, len(reached), len(want))
		}
	}
}

// No more than AtOnce large calls are read at one time. The others wait, a small one passes them, and one who
// gives up while waiting takes no turn.
func TestLargeCallsTakeTurns(t *testing.T) {
	entered, leave := make(chan struct{}), make(chan struct{})
	var inside atomic.Int32
	handler := largeCallHandler(200, LargeCall{Tool: "big", MaxBody: 1000, AtOnce: 2}, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if body, _ := io.ReadAll(r.Body); len(body) < 200 {
			return
		}
		inside.Add(1)
		entered <- struct{}{}
		<-leave
		inside.Add(-1)
	}))
	send := func(ctx context.Context, body string) {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodPost, "/mcp", strings.NewReader(body)))
	}
	done := make(chan struct{})
	for range 3 {
		go func() {
			send(t.Context(), toolCall("big", 300))
			done <- struct{}{}
		}()
	}
	<-entered
	<-entered
	select {
	case <-entered:
		t.Fatal("three large calls are read at once")
	case <-time.After(50 * time.Millisecond):
	}
	send(t.Context(), toolCall("small", 1))
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	send(gone, toolCall("big", 300))

	leave <- struct{}{}
	<-entered
	if now := inside.Load(); now != 2 {
		t.Errorf("%d are read at once", now)
	}
	close(leave)
	for range 3 {
		<-done
	}
}
