package openai_compat_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/llm/openai_compat"
)

func plainCall(t *testing.T, client *openai_compat.Client, prompt string) error {
	t.Helper()
	stream, err := client.Stream(t.Context(), llm.Request{Model: "m", Messages: []llm.Message{{Role: llm.RoleUser, Content: prompt}}})
	if err != nil {
		return err
	}
	for chunk := range stream {
		if chunk.Err != nil {
			err = chunk.Err
		}
	}
	return err
}

// A llama.cpp server speaks plain HTTP/1.1 and drops a connection it finds idle. A call that
// meets the drop either lands on a new connection or fails with an error the loop retries.
func TestAPlainServerThatDropsItsIdleConnection(t *testing.T) {
	type arrival struct{ proto, from string }
	arrivals := make(chan arrival, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			return
		}
		arrivals <- arrival{r.Proto, r.RemoteAddr}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ciao\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	client := openai_compat.New(llm.Config{BaseURL: srv.URL, Provider: "llamacpp", ConnectTimeoutSec: 5})
	mustCall := func() arrival {
		t.Helper()
		if err := plainCall(t, client, "hi"); err != nil {
			t.Fatal(err)
		}
		return <-arrivals
	}
	for range 10 {
		first, second := mustCall(), mustCall()
		if first.proto != "HTTP/1.1" || second != first {
			t.Fatalf("two calls arrived as %v and %v, want one HTTP/1.1 connection", first, second)
		}
		srv.CloseClientConnections()
		if err := plainCall(t, client, "hi"); err == nil {
			<-arrivals
		} else if !agent.IsTransientLLMError(err) {
			t.Fatalf("the dropped connection failed the call for good: %v", err)
		}
	}
}

// The prompt does not fit the socket buffers, so the close meets a write.
func TestAPlainServerThatClosesWhileThePromptIsSent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
			_ = conn.Close()
		}
	}))
	defer srv.Close()
	client := openai_compat.New(llm.Config{BaseURL: srv.URL, Provider: "llamacpp", ConnectTimeoutSec: 5})
	prompt := strings.Repeat("long prompt ", 1<<19)
	for range 5 {
		if err := plainCall(t, client, prompt); err == nil || !agent.IsTransientLLMError(err) {
			t.Errorf("error = %v, want a transient one", err)
		}
	}
}
