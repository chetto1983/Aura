package anthropic

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/llm/openai_compat"
)

// The health check of the model transport, shortened. testPong leaves a stalled CI runner the
// time to answer a ping on loopback.
const (
	testPing = 250 * time.Millisecond
	testPong = 3 * time.Second
)

// relay forwards TCP to a server and counts the connections. silence makes the ones it holds
// swallow every byte while the kernel still acknowledges it, which is what the lab VM's NAT
// did to three connections (2026-12-24). Later connections are forwarded.
type relay struct {
	listener net.Listener
	mu       sync.Mutex
	links    []*relayLink
}

type relayLink struct {
	client, server net.Conn
	silent         atomic.Bool
}

func startRelay(t *testing.T, target string) *relay {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &relay{listener: listener}
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("tcp", target)
			if err != nil {
				_ = client.Close()
				continue
			}
			link := &relayLink{client: client, server: server}
			r.mu.Lock()
			r.links = append(r.links, link)
			r.mu.Unlock()
			wg.Go(func() { link.pump(server, client) })
			wg.Go(func() { link.pump(client, server) })
		}
	})
	t.Cleanup(func() {
		_ = listener.Close()
		r.each((*relayLink).close)
		wg.Wait()
	})
	return r
}

func (l *relayLink) pump(dst, src net.Conn) {
	defer l.close()
	buf := make([]byte, 32<<10)
	for {
		n, err := src.Read(buf)
		if err != nil {
			return
		}
		if l.silent.Load() {
			continue
		}
		if _, err := dst.Write(buf[:n]); err != nil {
			return
		}
	}
}

func (l *relayLink) close() {
	_ = l.client.Close()
	_ = l.server.Close()
}

func (r *relay) each(do func(*relayLink)) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, link := range r.links {
		do(link)
	}
	return len(r.links)
}

func (r *relay) silence() { r.each(func(l *relayLink) { l.silent.Store(true) }) }

func (r *relay) wantConnections(t *testing.T, want int) {
	t.Helper()
	if got := r.each(func(*relayLink) {}); got != want {
		t.Fatalf("%d connections opened, want %d", got, want)
	}
}

// relayedClient is a client on the transport production builds, reaching an HTTP/2 TLS
// server through a relay.
func relayedClient(t *testing.T, handler http.HandlerFunc) (*Client, *relay) {
	t.Helper()
	server := httptest.NewUnstartedServer(handler)
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)
	r := startRelay(t, server.Listener.Addr().String())
	hc := openai_compat.NewCredentialHTTPClient(5)
	transport := hc.Transport.(*http.Transport)
	transport.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	if h2 := transport.HTTP2; h2 != nil {
		h2.SendPingTimeout, h2.PingTimeout = testPing, testPong
	}
	t.Cleanup(hc.CloseIdleConnections)
	return quietClient(hc, "https://"+r.listener.Addr().String()), r
}

// call streams one request to its end and returns the error that ended it, at the open or
// mid-stream, nil after a finish reason.
func call(ctx context.Context, client *Client, text string, onText func()) error {
	stream, err := client.Stream(ctx, userRequest(text))
	if err != nil {
		return err
	}
	finished := false
	for chunk := range stream {
		if chunk.Text != "" && onText != nil {
			onText()
		}
		if chunk.Err != nil {
			err = chunk.Err
		}
		finished = finished || chunk.FinishReason != ""
	}
	if err == nil && !finished {
		return errors.New("the stream closed with neither an error nor a finish reason")
	}
	return err
}

func pause(r *http.Request, d time.Duration) {
	select {
	case <-time.After(d):
	case <-r.Context().Done():
	}
}

func TestSequentialCallsShareOneHTTP2Connection(t *testing.T) {
	protos := make(chan string, 2)
	client, relay := relayedClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		protos <- r.Proto
		writeEvents(w, textReply("Ciao")...)
	})
	for range 2 {
		if err := call(t.Context(), client, "hi", nil); err != nil {
			t.Fatal(err)
		}
		if proto := <-protos; proto != "HTTP/2.0" {
			t.Errorf("the request arrived over %s, want HTTP/2.0", proto)
		}
	}
	relay.wantConnections(t, 1)
}

// Measured on the lab VM 2026-12-24: a connection that opened, went silent and stayed
// acknowledged held a call for its whole 120 s deadline.
func TestASilentConnectionEndsInPingTimeAndIsNotReused(t *testing.T) {
	for name, midStream := range map[string]bool{"before headers": false, "after the first text delta": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			arrived := make(chan struct{}, 1)
			var calls atomic.Int32
			client, relay := relayedClient(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if calls.Add(1) > 1 {
					writeEvents(w, textReply("Ciao")...)
					return
				}
				if midStream {
					writeEvents(w, messageStart(10, 0, 0, "[]"), blockStart(0, `{"type":"text","text":""}`), delta(0, "text_delta", "text", "Ciao"))
				} else {
					arrived <- struct{}{}
				}
				<-r.Context().Done()
			})
			if !midStream {
				go func() {
					<-arrived
					relay.silence()
				}()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			err := call(ctx, client, "hi", relay.silence)
			if ctx.Err() != nil {
				t.Fatalf("the silent connection held the call until its deadline: %v", err)
			}
			if err == nil || !strings.Contains(err.Error(), "http2: client connection lost") || !agent.IsTransientLLMError(err) {
				t.Fatalf("error = %v (transient %v), want a transient lost connection", err, agent.IsTransientLLMError(err))
			}
			if strings.Contains(err.Error(), houseKey) {
				t.Fatalf("the error carries the house key: %v", err)
			}
			if err := call(ctx, client, "hi", nil); err != nil {
				t.Fatalf("the retry failed: %v", err)
			}
			relay.wantConnections(t, 2)
		})
	}
}

// A model that thinks for longer than the health check allows is alive as long as the peer
// answers the pings.
func TestASlowModelIsNotCutWhileItsConnectionAnswers(t *testing.T) {
	t.Parallel()
	const silence = testPing + testPong + 500*time.Millisecond
	protos := make(chan string, 1)
	client, relay := relayedClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		protos <- r.Proto
		pause(r, silence)
		writeEvents(w, reply(textBlock(0, "Ciao"))...)
		pause(r, silence)
		writeEvents(w, messageDelta("end_turn", 5), messageStop())
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := call(ctx, client, "hi", nil); err != nil {
		t.Fatalf("a slow answer was cut: %v", err)
	}
	if proto := <-protos; proto != "HTTP/2.0" {
		t.Fatalf("the request arrived over %s, so no ping was in play", proto)
	}
	relay.wantConnections(t, 1)
}

func TestCancellingOneCallLeavesTheOtherOnItsConnection(t *testing.T) {
	arrived, stopped, release := make(chan struct{}, 2), make(chan struct{}), make(chan struct{})
	client, relay := relayedClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case strings.Contains(string(body), "cancel me"):
			arrived <- struct{}{}
			<-r.Context().Done()
			close(stopped)
		case strings.Contains(string(body), "keep me"):
			writeEvents(w, reply(textBlock(0, "Ciao"))...)
			arrived <- struct{}{}
			select {
			case <-release:
				writeEvents(w, messageDelta("end_turn", 5), messageStop())
			case <-r.Context().Done():
			}
		default:
			writeEvents(w, textReply("Ciao")...)
		}
	})
	ctx, cancelAll := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelAll()
	// Two first calls would each dial, so one call opens the connection they share.
	if err := call(ctx, client, "hi", nil); err != nil {
		t.Fatal(err)
	}
	cancelled, cancelOne := context.WithCancel(ctx)
	defer cancelOne()
	kept, stoppedCall := make(chan error, 1), make(chan error, 1)
	go func() { kept <- call(ctx, client, "keep me", nil) }()
	go func() { stoppedCall <- call(cancelled, client, "cancel me", nil) }()
	<-arrived
	<-arrived
	cancelOne()
	if err := <-stoppedCall; !errors.Is(err, context.Canceled) {
		t.Fatalf("the cancelled call ended on %v", err)
	}
	<-stopped
	close(release)
	if err := <-kept; err != nil {
		t.Fatalf("cancelling one call broke the other: %v", err)
	}
	relay.wantConnections(t, 1)
}

// The silence can also fall inside the TLS handshake, before there is anything to ping.
func TestASilentHandshakeEndsAtTheConnectTimeout(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	accepted, drained := make(chan net.Conn, 1), make(chan struct{})
	go func() {
		defer close(drained)
		defer close(accepted)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		accepted <- conn
		_, _ = io.Copy(io.Discard, conn)
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		if conn := <-accepted; conn != nil {
			_ = conn.Close()
		}
		<-drained
	})
	client := quietClient(openai_compat.NewCredentialHTTPClient(1), "https://"+listener.Addr().String())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = call(ctx, client, "hi", nil)
	if ctx.Err() != nil {
		t.Fatalf("the silent handshake held the call until its deadline: %v", err)
	}
	if err == nil || !strings.Contains(err.Error(), "TLS handshake timeout") || !agent.IsTransientLLMError(err) {
		t.Fatalf("error = %v (transient %v), want a transient handshake timeout", err, agent.IsTransientLLMError(err))
	}
}

// A provider that aborts an answer resets the stream on HTTP/2 where it cut the body on
// HTTP/1.1. The loop already retried the cut.
func TestAnAnswerTheProviderAbortsIsRetryable(t *testing.T) {
	client, relay := relayedClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		writeEvents(w, reply(textBlock(0, "Ciao"))...)
		panic(http.ErrAbortHandler)
	})
	err := call(t.Context(), client, "hi", nil)
	if err == nil || !agent.IsTransientLLMError(err) {
		t.Fatalf("error = %v, want a transient one", err)
	}
	relay.wantConnections(t, 1)
}
