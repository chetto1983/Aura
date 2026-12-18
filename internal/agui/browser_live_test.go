package agui

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/browsercontrol"
)

// echoRelay stands in for the in-box relay: it announces itself, then echoes every input line
// it receives on stdin back out, the way a browser answers a click with a new frame. failWith
// makes it end on its own after its status line with that relay_error reason, and endDelay is
// how long it takes to exit once its input closes. errsOnKill makes a relay killed after its
// input closed write a buffer's worth of frames and a relay_error before it exits.
type echoRelay struct {
	openErr    error
	failWith   string
	endDelay   time.Duration
	errsOnKill bool
	mu         sync.Mutex
	sessions   []string
	handles    []*echoHandle
}

type echoHandle struct {
	stop chan struct{}
	done chan struct{}
	once sync.Once
	// killedRunning records a Kill that reached the relay before it had ended.
	killedRunning atomic.Bool
}

func (h *echoHandle) Kill() {
	select {
	case <-h.done:
	default:
		h.killedRunning.Store(true)
	}
	h.once.Do(func() { close(h.stop) })
}

func (h *echoHandle) Wait() (int, error) { <-h.done; return 0, nil }

func (e *echoRelay) Open(ctx context.Context, session string, in io.ReadCloser, out io.Writer) (BrowserRelayHandle, error) {
	if e.openErr != nil {
		return nil, e.openErr
	}
	h := &echoHandle{stop: make(chan struct{}), done: make(chan struct{})}
	e.mu.Lock()
	e.sessions = append(e.sessions, scopedIdentityID(ctx)+"/"+session)
	e.handles = append(e.handles, h)
	e.mu.Unlock()
	go func() {
		defer close(h.done)
		_, _ = io.WriteString(out, `{"type":"status","connected":true}`+"\n")
		if e.failWith != "" {
			_, _ = io.WriteString(out, `{"type":"relay_error","reason":"`+e.failWith+`"}`+"\n")
			_ = in.Close()
			return
		}
		read := make(chan string)
		go func() {
			defer close(read)
			sc := bufio.NewScanner(in)
			for sc.Scan() {
				read <- sc.Text()
			}
		}()
		for {
			select {
			case <-h.stop:
				_ = in.Close()
				for range read {
				}
				return
			case line, ok := <-read:
				if !ok {
					select {
					case <-h.stop:
						e.errOnKill(out)
					case <-time.After(e.endDelay):
					}
					return
				}
				_, _ = io.WriteString(out, `{"type":"echo","got":`+line+"}\n")
			}
		}
	}()
	return h, nil
}

func (e *echoRelay) errOnKill(out io.Writer) {
	if !e.errsOnKill {
		return
	}
	for range browserLineBuffer {
		_, _ = io.WriteString(out, `{"type":"frame"}`+"\n")
	}
	_, _ = io.WriteString(out, `{"type":"relay_error","reason":"stream_closed"}`+"\n")
}

func (e *echoRelay) handle(i int) *echoHandle {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.handles[i]
}

// browserTestServer serves the agui mux with the identity taken from a test header, the way
// RequireAuth plants the session's principal in production.
func browserTestServer(t *testing.T, relay BrowserRelay) *httptest.Server {
	t.Helper()
	s := NewServer(&scriptedRunner{}, &fakeConvStore{}, ServerConfig{})
	if relay != nil {
		s.SetBrowserRelay(relay)
	}
	mux := s.Mux()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, withPrincipal(r, r.Header.Get("X-Test-Identity")))
	}))
	t.Cleanup(srv.Close)
	return srv
}

type sseReader struct {
	resp  *http.Response
	lines chan string
}

func openBrowserStream(t *testing.T, srv *httptest.Server, identity, session string) *sseReader {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/browser/sessions/"+session+"/stream", nil)
	req.Header.Set("X-Test-Identity", identity)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream status=%d type=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	r := &sseReader{resp: resp, lines: make(chan string, 16)}
	go func() {
		defer close(r.lines)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				r.lines <- data
			}
		}
	}()
	return r
}

func (r *sseReader) next(t *testing.T) string {
	t.Helper()
	select {
	case line, ok := <-r.lines:
		if !ok {
			t.Fatal("stream ended")
		}
		return line
	case <-time.After(5 * time.Second):
		t.Fatal("no SSE data within 5s")
	}
	return ""
}

func (r *sseReader) close() {
	_ = r.resp.Body.Close()
	for range r.lines {
	}
}

func postBrowserInput(t *testing.T, srv *httptest.Server, identity, session, contentType, body string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/browser/sessions/"+session+"/input", strings.NewReader(body))
	req.Header.Set("X-Test-Identity", identity)
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("post input: %v", err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

const keyEvent = `{"type":"input_keyboard","eventType":"keyDown","key":"a","text":"a"}`

func TestBrowserLiveRelaysFramesAndInput(t *testing.T) {
	srv := browserTestServer(t, &echoRelay{})
	stream := openBrowserStream(t, srv, "alice", "login")
	defer stream.close()

	if got := stream.next(t); got != `{"type":"status","connected":true}` {
		t.Fatalf("first frame = %s, want the relay's status line", got)
	}
	if code := postBrowserInput(t, srv, "alice", "login", "application/json", keyEvent); code != http.StatusNoContent {
		t.Fatalf("input status = %d, want 204", code)
	}
	if got := stream.next(t); !strings.Contains(got, `"got":{"eventType":"keyDown"`) {
		t.Fatalf("echo = %s, want the key event re-encoded and relayed to the box", got)
	}
}

func TestBrowserLiveInputIsRefusedUnlessItIsTheCallersOwnViewer(t *testing.T) {
	srv := browserTestServer(t, &echoRelay{})
	stream := openBrowserStream(t, srv, "alice", "login")
	defer stream.close()
	stream.next(t)

	for name, tc := range map[string]struct {
		identity, session, contentType, body string
		want                                 int
	}{
		"another identity cannot type into alice's browser": {"mallory", "login", "application/json", keyEvent, http.StatusConflict},
		"no viewer on that session":                         {"alice", "other", "application/json", keyEvent, http.StatusConflict},
		"a non-input command never reaches the box":         {"alice", "login", "application/json", `{"type":"navigate","url":"https://evil.test"}`, http.StatusBadRequest},
		"a form post is refused":                            {"alice", "login", "application/x-www-form-urlencoded", keyEvent, http.StatusUnsupportedMediaType},
		"malformed json":                                    {"alice", "login", "application/json", `{"type":`, http.StatusBadRequest},
		"a traversal-shaped session":                        {"alice", "..%2Fx", "application/json", keyEvent, http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			if got := postBrowserInput(t, srv, tc.identity, tc.session, tc.contentType, tc.body); got != tc.want {
				t.Fatalf("status = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestBrowserLiveSecondViewerTakesOver(t *testing.T) {
	srv := browserTestServer(t, &echoRelay{})
	first := openBrowserStream(t, srv, "alice", "login")
	defer first.close()
	first.next(t)
	second := openBrowserStream(t, srv, "alice", "login")
	defer second.close()
	second.next(t)

	if got := first.next(t); !strings.Contains(got, `"reason":"taken_over"`) {
		t.Fatalf("the replaced viewer got %s, want it told the session was taken over", got)
	}
	select {
	case _, ok := <-first.lines:
		if ok {
			t.Fatal("the first viewer kept receiving after a second one took the session")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the first viewer's stream never ended")
	}
	if code := postBrowserInput(t, srv, "alice", "login", "application/json", keyEvent); code != http.StatusNoContent {
		t.Fatalf("input to the new viewer = %d, want 204", code)
	}
	if got := second.next(t); !strings.Contains(got, `"echo"`) {
		t.Fatalf("second viewer got %s, want the echo", got)
	}
}

// The old relay exits on its closed input a moment after a takeover: the replaced viewer's
// stream waits for it, so its Kill finds the relay done instead of killing a running exec.
func TestBrowserLiveTakeoverLetsTheOldRelayEndBeforeItsKill(t *testing.T) {
	relay := &echoRelay{endDelay: 100 * time.Millisecond}
	srv := browserTestServer(t, relay)
	first := openBrowserStream(t, srv, "alice", "login")
	first.next(t)
	second := openBrowserStream(t, srv, "alice", "login")
	defer second.close()
	second.next(t)
	if got := first.next(t); !strings.Contains(got, `"reason":"taken_over"`) {
		t.Fatalf("the replaced viewer got %s, want taken_over", got)
	}
	first.close()
	waitFor(t, "the replaced viewer's relay to be killed", func() bool {
		select {
		case <-relay.handle(0).stop:
			return true
		default:
			return false
		}
	})
	if relay.handle(0).killedRunning.Load() {
		t.Fatal("the replaced viewer killed its relay before it could exit on its closed input")
	}
}

// A relay that ends on its own says why, and that reason reaches the viewer whichever of the
// queued line and the relay's end the stream sees first.
func TestBrowserLiveForwardsTheRelaysOwnEnd(t *testing.T) {
	srv := browserTestServer(t, &echoRelay{failWith: "stream_closed"})
	stream := openBrowserStream(t, srv, "alice", "login")
	defer stream.close()
	stream.next(t)
	if got := stream.next(t); got != `{"type":"relay_error","reason":"stream_closed"}` {
		t.Fatalf("last line = %s, want the relay's own reason", got)
	}
}

func TestEndBrowserStream(t *testing.T) {
	closed := func() chan struct{} { c := make(chan struct{}); close(c); return c }
	queued := func(lines ...string) chan []byte {
		c := make(chan []byte, len(lines))
		for _, l := range lines {
			c <- []byte(l)
		}
		return c
	}
	frame := `{"type":"frame"}`
	reason := `{"type":"relay_error","reason":"stream_closed"}`

	t.Run("the relay's own end forwards what it queued", func(t *testing.T) {
		var buf bytes.Buffer
		viewer := &browserViewer{replaced: make(chan struct{})}
		endBrowserStream(sseOut{w: &buf}, viewer, queued(frame, reason), closed(), time.Hour)
		if want := "data: " + frame + "\n\ndata: " + reason + "\n\n"; buf.String() != want {
			t.Fatalf("wrote %q, want %q", buf.String(), want)
		}
	})
	t.Run("a replaced viewer is told it was taken over, even when the relay has ended too", func(t *testing.T) {
		var buf bytes.Buffer
		viewer := &browserViewer{replaced: closed()}
		endBrowserStream(sseOut{w: &buf}, viewer, queued(reason), closed(), time.Hour)
		if buf.String() != string(browserTakenOver) {
			t.Fatalf("wrote %q, want only taken_over", buf.String())
		}
	})
	t.Run("a line the old relay writes while it is waited for never stalls it", func(t *testing.T) {
		var buf bytes.Buffer
		viewer := &browserViewer{replaced: closed()}
		lines := make(chan []byte)
		ended := make(chan struct{})
		returned := make(chan struct{})
		go func() {
			defer close(returned)
			endBrowserStream(sseOut{w: &buf}, viewer, lines, ended, time.Hour)
		}()
		select {
		case lines <- []byte(reason):
		case <-time.After(5 * time.Second):
			t.Fatal("a relay line written during the wait stalled")
		}
		close(ended)
		<-returned
		if buf.String() != string(browserTakenOver) {
			t.Fatalf("wrote %q, want only taken_over", buf.String())
		}
	})
	t.Run("an old relay that never ends is waited for no longer than the grace", func(t *testing.T) {
		var buf bytes.Buffer
		viewer := &browserViewer{replaced: closed()}
		// Room for the line: a runner that stalls this goroutine past the grace must not turn
		// the send into a false red. The subtest above pins the drain itself.
		lines := make(chan []byte, 1)
		lines <- []byte(reason)
		returned := make(chan struct{})
		start := time.Now()
		go func() {
			defer close(returned)
			endBrowserStream(sseOut{w: &buf}, viewer, lines, make(chan struct{}), 50*time.Millisecond)
		}()
		select {
		case <-returned:
		case <-time.After(5 * time.Second):
			t.Fatal("the wait for a relay that never ends did not return")
		}
		if waited := time.Since(start); waited < 50*time.Millisecond {
			t.Fatalf("returned after %v, before the grace", waited)
		}
		if buf.String() != string(browserTakenOver) {
			t.Fatalf("wrote %q, want only taken_over", buf.String())
		}
	})
}

func TestBrowserLiveRefusesWhatItCannotServe(t *testing.T) {
	get := func(srv *httptest.Server, session string) int {
		resp, err := http.Get(srv.URL + "/api/browser/sessions/" + session + "/stream")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if got := get(browserTestServer(t, nil), "login"); got != http.StatusServiceUnavailable {
		t.Fatalf("no relay wired: status = %d, want 503", got)
	}
	if got := get(browserTestServer(t, &echoRelay{openErr: errors.New("box down")}), "login"); got != http.StatusServiceUnavailable {
		t.Fatalf("relay cannot open: status = %d, want 503", got)
	}
	if got := get(browserTestServer(t, &echoRelay{}), strings.Repeat("x", 49)); got != http.StatusNotFound {
		t.Fatalf("overlong session: status = %d, want 404", got)
	}
}

func TestBrowserLineSinkKeepsTheViewerLive(t *testing.T) {
	out := make(chan []byte, 1)
	sink := &browserLineSink{ctx: context.Background(), out: out}
	if _, err := io.WriteString(sink, `{"type":"frame","seq":1}`+"\n"+`{"type":"fr`); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := io.WriteString(sink, `ame","seq":2}`+"\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got := string(<-out); got != `{"type":"frame","seq":1}` {
		t.Fatalf("first line = %s", got)
	}
	select {
	case extra := <-out:
		t.Fatalf("a frame arriving while the viewer was behind was queued instead of dropped: %s", extra)
	default:
	}

	ctx, cancel := context.WithCancel(context.Background())
	blocked := &browserLineSink{ctx: ctx, out: make(chan []byte)}
	cancel()
	if _, err := io.WriteString(blocked, `{"type":"relay_error","reason":"no_such_session"}`+"\n"); !errors.Is(err, context.Canceled) {
		t.Fatalf("relay_error with no room: err = %v, want it to wait and give up only on ctx", err)
	}

	big := &browserLineSink{ctx: context.Background(), out: out}
	_, _ = big.Write(make([]byte, browserLineMax+1))
	if len(big.pending) != 0 {
		t.Fatalf("an unterminated line past %d bytes is kept (%d bytes)", browserLineMax, len(big.pending))
	}
}

func postBrowserControl(t *testing.T, srv *httptest.Server, identity, session, body string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/browser/sessions/"+session+"/control", strings.NewReader(body))
	req.Header.Set("X-Test-Identity", identity)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("post control: %v", err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// controlledBrowserServer is browserTestServer with the control registry wired.
func controlledBrowserServer(t *testing.T) (*httptest.Server, *browsercontrol.Registry) {
	t.Helper()
	s := NewServer(&scriptedRunner{}, &fakeConvStore{}, ServerConfig{})
	s.SetBrowserRelay(&echoRelay{})
	registry := &browsercontrol.Registry{}
	s.SetBrowserControl(registry)
	mux := s.Mux()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, withPrincipal(r, r.Header.Get("X-Test-Identity")))
	}))
	t.Cleanup(srv.Close)
	return srv, registry
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The viewer's input takes the session, the control route hands it back, and the end of the
// viewer's stream releases it; a release always leaves the session stale for the agent.
func TestBrowserControlFollowsTheViewer(t *testing.T) {
	srv, registry := controlledBrowserServer(t)
	stream := openBrowserStream(t, srv, "alice", "portal")
	stream.next(t)
	if registry.Held("alice", "portal") {
		t.Fatal("watching must not take the session")
	}
	if code := postBrowserInput(t, srv, "alice", "portal", "application/json", keyEvent); code != http.StatusNoContent {
		t.Fatalf("input = %d", code)
	}
	if !registry.Held("alice", "portal") {
		t.Fatal("the viewer's input must take the session")
	}
	if code := postBrowserControl(t, srv, "alice", "portal", `{"held":false}`); code != http.StatusNoContent {
		t.Fatalf("release = %d", code)
	}
	if registry.Held("alice", "portal") || !registry.Stale("alice", "portal") {
		t.Fatal("a release must free the session and leave it stale")
	}
	if code := postBrowserControl(t, srv, "alice", "portal", `{"held":true}`); code != http.StatusNoContent || !registry.Held("alice", "portal") {
		t.Fatalf("take = %d, held=%v", code, registry.Held("alice", "portal"))
	}
	stream.close()
	waitFor(t, "the stream's end to release the session", func() bool { return !registry.Held("alice", "portal") })
}

// A replaced viewer's stream ending late must not free the newer viewer's hold.
func TestBrowserControlSurvivesTheReplacedViewer(t *testing.T) {
	srv, registry := controlledBrowserServer(t)
	first := openBrowserStream(t, srv, "alice", "portal")
	first.next(t)
	postBrowserInput(t, srv, "alice", "portal", "application/json", keyEvent)
	second := openBrowserStream(t, srv, "alice", "portal")
	defer second.close()
	second.next(t)
	postBrowserInput(t, srv, "alice", "portal", "application/json", keyEvent)
	first.close()
	time.Sleep(100 * time.Millisecond)
	if !registry.Held("alice", "portal") {
		t.Fatal("the first viewer's late end released the second viewer's hold")
	}
}

func TestBrowserControlRefusesWhatItCannotServe(t *testing.T) {
	srv, _ := controlledBrowserServer(t)
	if code := postBrowserControl(t, srv, "alice", "portal", `{"held":false}`); code != http.StatusConflict {
		t.Fatalf("no viewer = %d, want 409", code)
	}
	stream := openBrowserStream(t, srv, "alice", "portal")
	defer stream.close()
	stream.next(t)
	for name, body := range map[string]string{"no held": `{}`, "malformed": `{"held":`} {
		if code := postBrowserControl(t, srv, "alice", "portal", body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if code := postBrowserControl(t, srv, "mallory", "portal", `{"held":false}`); code != http.StatusConflict {
		t.Fatalf("another identity = %d, want 409", code)
	}
	if code := postBrowserControl(t, srv, "alice", "..%2Fx", `{"held":false}`); code != http.StatusNotFound {
		t.Fatalf("traversal = %d, want 404", code)
	}
	plain := browserTestServer(t, &echoRelay{})
	if code := postBrowserControl(t, plain, "alice", "portal", `{"held":false}`); code != http.StatusServiceUnavailable {
		t.Fatalf("unwired = %d, want 503", code)
	}
}
