package agui

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/browsercontrol"
)

// echoRelay stands in for the in-box relay: it announces itself, then echoes every input line
// it receives on stdin back out, the way a browser answers a click with a new frame. failWith
// makes it end on its own after its status line with that relay_error reason. openDelay is how
// long it takes to open, and endDelay how long to exit once its input closes. errsOnKill makes a relay killed after its
// input closed write a buffer's worth of frames and a relay_error before it exits.
type echoRelay struct {
	openErr    error
	openDelay  time.Duration
	failWith   string
	endDelay   time.Duration
	errsOnKill bool
	mu         sync.Mutex
	sessions   []string
	handles    []*echoHandle
}

// received is every line the i-th opened relay has read from its stdin.
func (e *echoRelay) received(i int) []string {
	h := e.handle(i)
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.got)
}

type echoHandle struct {
	stop chan struct{}
	done chan struct{}
	once sync.Once
	// killedRunning records a Kill that reached the relay before it had ended.
	killedRunning atomic.Bool
	mu            sync.Mutex
	got           []string
	// out is where the relay writes, for a test that writes there too.
	out io.Writer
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
	time.Sleep(e.openDelay)
	h := &echoHandle{stop: make(chan struct{}), done: make(chan struct{}), out: out}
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
				h.mu.Lock()
				h.got = append(h.got, sc.Text())
				h.mu.Unlock()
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

func (e *echoRelay) opened() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.handles)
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
	return newBrowserTestServer(t, relay, &browsercontrol.Registry{})
}

func newBrowserTestServer(t *testing.T, relay BrowserRelay, registry *browsercontrol.Registry) *httptest.Server {
	t.Helper()
	s := NewServer(&scriptedRunner{}, &fakeConvStore{}, ServerConfig{})
	if relay != nil {
		s.SetBrowserRelay(relay)
	}
	s.SetBrowserControl(registry)
	mux := s.Mux()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, withPrincipal(r, r.Header.Get("X-Test-Identity")))
	}))
	t.Cleanup(srv.Close)
	// Before Close, which waits for the streams: one that dropped may still keep its page.
	t.Cleanup(s.BeginShutdown)
	return srv
}

type sseReader struct {
	resp   *http.Response
	lines  chan string
	viewer string
}

// lastViewers has the name of the newest viewer of each session, which every post carries.
var lastViewers sync.Map

func viewerKey(srv *httptest.Server, identity, session string) string {
	return srv.URL + "/" + identity + "/" + session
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
	// A test that fails with the stream open would leave the server's own cleanup waiting for it.
	t.Cleanup(r.close)
	_, viewer, named := strings.Cut(r.next(t), `"viewer":"`)
	if !named {
		t.Fatal("the stream does not begin with its viewer's name")
	}
	r.viewer, _, _ = strings.Cut(viewer, `"`)
	lastViewers.Store(viewerKey(srv, identity, session), r.viewer)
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
	viewer, _ := lastViewers.Load(viewerKey(srv, identity, session))
	name, _ := viewer.(string)
	status, _ := postBrowserAs(t, srv, name, identity, session, "input", contentType, body)
	return status
}

const keyEvent = `{"type":"input_keyboard","eventType":"keyDown","key":"a","text":"a"}`

func TestBrowserLiveRelaysFramesAndInput(t *testing.T) {
	srv := browserTestServer(t, &echoRelay{})
	stream := openBrowserStream(t, srv, "alice", "login")
	defer stream.close()

	if got := stream.next(t); got != `{"type":"status","connected":true}` {
		t.Fatalf("first frame = %s, want the relay's status line", got)
	}
	takeBrowserControl(t, srv, "alice", "login")
	if got := stream.next(t); !strings.Contains(got, heldByMouse) {
		t.Fatalf("echo = %s, want the relay told of the hold first", got)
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
	takeBrowserControl(t, srv, "alice", "login")
	if got := second.next(t); !strings.Contains(got, heldByMouse) {
		t.Fatalf("echo = %s, want the relay told of the hold first", got)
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
	frame := `{"type":"frame"}`
	reason := `{"type":"relay_error","reason":"stream_closed"}`
	queued := func() browserLines {
		lines := newBrowserLines()
		lines.put([]byte(reason))
		lines.put([]byte(frame))
		return lines
	}

	t.Run("the relay's own end forwards what it queued, its reason last", func(t *testing.T) {
		var buf bytes.Buffer
		endBrowserStream(sseOut{w: &buf}, &browserViewer{replaced: make(chan struct{})}, queued())
		if want := "data: " + frame + "\n\ndata: " + reason + "\n\n"; buf.String() != want {
			t.Fatalf("wrote %q, want %q", buf.String(), want)
		}
	})
	t.Run("a replaced viewer is told it was taken over, even when the relay has ended too", func(t *testing.T) {
		var buf bytes.Buffer
		viewer := &browserViewer{replaced: make(chan struct{})}
		close(viewer.replaced)
		endBrowserStream(sseOut{w: &buf}, viewer, queued())
		if buf.String() != string(browserTakenOver) {
			t.Fatalf("wrote %q, want only taken_over", buf.String())
		}
	})
}

func TestAwaitRelayEnd(t *testing.T) {
	t.Run("what the relay writes while it is waited for never stalls it", func(t *testing.T) {
		lines, ended, returned := newBrowserLines(), make(chan struct{}), make(chan struct{})
		go func() {
			defer close(returned)
			awaitRelayEnd(lines, ended, time.Hour)
		}()
		written := make(chan struct{})
		go func() {
			defer close(written)
			for range 3 * browserLineBuffer {
				lines.put([]byte(`{"type":"tabs"}`))
				lines.put([]byte(`{"type":"frame"}`))
			}
		}()
		select {
		case <-written:
		case <-time.After(5 * time.Second):
			t.Fatal("a relay line written during the wait stalled")
		}
		close(ended)
		<-returned
	})
	t.Run("a relay that never ends is waited for no longer than the grace", func(t *testing.T) {
		start := time.Now()
		awaitRelayEnd(newBrowserLines(), make(chan struct{}), 50*time.Millisecond)
		if waited := time.Since(start); waited < 50*time.Millisecond {
			t.Fatalf("returned after %v, before the grace", waited)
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

func postBrowserControl(t *testing.T, srv *httptest.Server, identity, session, body string) int {
	t.Helper()
	status, _ := postBrowser(t, srv, identity, session, "control", body)
	return status
}

func takeBrowserControl(t *testing.T, srv *httptest.Server, identity, session string) {
	t.Helper()
	if code := postBrowserControl(t, srv, identity, session, `{"held":true}`); code != http.StatusNoContent {
		t.Fatalf("take control = %d, want 204", code)
	}
}

// controlledBrowserServer is browserTestServer with the control registry in the test's hands.
func controlledBrowserServer(t *testing.T) (*httptest.Server, *browsercontrol.Registry) {
	t.Helper()
	registry := &browsercontrol.Registry{}
	return newBrowserTestServer(t, &echoRelay{}, registry), registry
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

// The control route takes the session and hands it back, and a view that leaves releases it; a
// release always leaves the session stale for the agent.
func TestBrowserControlFollowsTheViewer(t *testing.T) {
	srv, registry := controlledBrowserServer(t)
	stream := openBrowserStream(t, srv, "alice", "portal")
	stream.next(t)
	if registry.Held("alice", "portal") {
		t.Fatal("watching must not take the session")
	}
	takeBrowserControl(t, srv, "alice", "portal")
	if !registry.Held("alice", "portal") {
		t.Fatal("the press must take the session")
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
	wantPost(t, srv, "view", `{"leave":true}`, http.StatusNoContent, "")
	if registry.Held("alice", "portal") {
		t.Fatal("the view left and the session is still held")
	}
}

// A replaced viewer's stream ending late must not free the newer viewer's hold.
func TestBrowserControlSurvivesTheReplacedViewer(t *testing.T) {
	srv, registry := controlledBrowserServer(t)
	first := openBrowserStream(t, srv, "alice", "portal")
	first.next(t)
	takeBrowserControl(t, srv, "alice", "portal")
	second := openBrowserStream(t, srv, "alice", "portal")
	defer second.close()
	second.next(t)
	takeBrowserControl(t, srv, "alice", "portal")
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
	plain := newBrowserTestServer(t, &echoRelay{}, nil)
	if code := postBrowserControl(t, plain, "alice", "portal", `{"held":false}`); code != http.StatusServiceUnavailable {
		t.Fatalf("unwired = %d, want 503", code)
	}
}
