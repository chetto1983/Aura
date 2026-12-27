package mcpresource

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

func quietLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

// A stop asked for in the middle of a call lets that call finish.
func TestServeFinishesTheCallInProgressWhenStopped(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	entered := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			close(entered)
			<-ctx.Done()
			time.Sleep(50 * time.Millisecond)
		}
		_, _ = io.WriteString(w, "done")
	})
	address := freeAddress(t)
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, address, handler, quietLogger()) }()
	waitUntilServing(t, address)

	answered := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + address + "/slow")
		if err != nil {
			answered <- err.Error()
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		answered <- string(body)
	}()
	<-entered
	stop()
	if got := <-answered; got != "done" {
		t.Fatalf("the call in progress got %q, want its answer", got)
	}
	if err := <-served; err != nil {
		t.Fatalf("Serve = %v, want a clean stop", err)
	}
	if conn, err := net.Dial("tcp", address); err == nil {
		_ = conn.Close()
		t.Fatal("the address still answers after Serve returned")
	}
}

func TestServeReportsAnAddressItCannotTake(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	if err := Serve(t.Context(), taken.Addr().String(), http.NotFoundHandler(), quietLogger()); err == nil {
		t.Fatal("Serve on a taken address returned no error")
	}
}

func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}

func waitUntilServing(t *testing.T, address string) {
	t.Helper()
	for range 100 {
		if resp, err := http.Get("http://" + address); err == nil {
			_ = resp.Body.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("Serve never answered")
}
