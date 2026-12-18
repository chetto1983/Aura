package agui

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

// browser_live.go serves the cockpit's live view of one agent-browser session in the caller's
// own box (prd.md §12, authenticated browsing). The viewport stream binds loopback inside the box
// netns and exec is Aura's only channel in, so a GET opens the image's relay over a stdin-capable
// exec and forwards its NDJSON lines as SSE, while a POST writes one viewer input event to that
// relay's stdin. The key is the caller's identity plus the session name, so a viewer can only
// ever reach its own box.

// BrowserRelayHandle is the running relay: Kill ends it, Wait blocks until it has ended.
type BrowserRelayHandle interface {
	Kill()
	Wait() (int, error)
}

// BrowserRelay opens the relay for session in the box of the identity ctx carries. in feeds the
// relay's stdin and is closed by the handle when the relay ends; out receives its stdout.
type BrowserRelay interface {
	Open(ctx context.Context, session string, in io.ReadCloser, out io.Writer) (BrowserRelayHandle, error)
}

// browserInputTypes mirrors the relay's own allowlist (docker/aura-sandbox/browser-relay.mjs):
// only viewer input may reach the browser, and it is refused here before it reaches the box.
var browserInputTypes = map[string]bool{"input_mouse": true, "input_keyboard": true, "input_touch": true, "config": true}

const (
	browserInputMaxBytes = 16 << 10
	// browserLineMax bounds one relay line; a 1280x720 JPEG frame measured about 13 KB of base64,
	// so a line this long is not a frame and is dropped rather than buffered.
	browserLineMax = 4 << 20
	// browserLineBuffer frames may queue for a slow viewer; beyond it the newest frames are
	// dropped, because a live view wants the latest image, not every image.
	browserLineBuffer = 16
)

type browserViewers struct {
	mu sync.Mutex
	m  map[string]*browserViewer
}

type browserViewer struct {
	mu sync.Mutex // one input line at a time, never interleaved
	in *io.PipeWriter
	// replaced closes when a newer viewer takes the session, so this one's stream can say why it
	// ends instead of looking like a dropped connection.
	replaced chan struct{}
}

// browserTakenOver is the line a replaced viewer's stream ends with; the cockpit already maps
// the reason to its "open in another window" message.
var browserTakenOver = []byte("data: {\"type\":\"relay_error\",\"reason\":\"taken_over\"}\n\n")

// browserTakeoverGrace bounds how long a replaced viewer's stream waits for its relay, whose
// input has just closed, to exit on its own: a Kill that finds the exec done spares a docker
// exec of the job-tree kill per takeover. The relay exits within moments of its stdin EOF.
const browserTakeoverGrace = time.Second

func (s *Server) registerBrowserLiveRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/browser/sessions/{session}/stream", s.handleBrowserStream)
	mux.HandleFunc("POST /api/browser/sessions/{session}/input", s.handleBrowserInput)
	s.registerBrowserControlRoutes(mux)
}

func (s *Server) handleBrowserStream(w http.ResponseWriter, r *http.Request) {
	session := r.PathValue("session")
	privateLogin := strings.HasPrefix(session, "chatgpt-")
	if privateLogin {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
	}
	if !s.browserSessionAllowed(r.Context(), session) {
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "invalid_session"})
		return
	}
	if s.browserRelay == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_unavailable"})
		return
	}
	ctx, endStream := s.untilShutdown(r.Context())
	defer endStream()
	key := scopedIdentityID(ctx) + "\x00" + session
	lines := make(chan []byte, browserLineBuffer)
	pr, pw := io.Pipe()
	h, err := s.browserRelay.Open(ctx, session, pr, &browserLineSink{ctx: ctx, out: lines, privateLogin: privateLogin})
	if err != nil {
		_ = pw.Close()
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "sandbox_unavailable"})
		return
	}
	ended := make(chan struct{})
	go func() { _, _ = h.Wait(); close(ended) }()
	viewer := s.browserViewers.claim(key, pw)
	defer func() {
		s.releaseBrowserControl(ctx, session, viewer)
		s.browserViewers.release(key, viewer)
		h.Kill()
		_ = pw.Close()
		drainBrowserLines(lines, ended, nil)
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	if !privateLogin {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	out := sseOut{w: w, flusher: flusher}
	out.flush()
	var heartbeatC <-chan time.Time
	if s.heartbeatInterval > 0 {
		ticker := time.NewTicker(s.heartbeatInterval)
		defer ticker.Stop()
		heartbeatC = ticker.C
	}
	for {
		var frame []byte
		select {
		case <-ctx.Done():
			return
		case <-ended:
			endBrowserStream(out, viewer, lines, ended, browserTakeoverGrace)
			return
		case <-viewer.replaced:
			endBrowserStream(out, viewer, lines, ended, browserTakeoverGrace)
			return
		case <-heartbeatC:
			frame = sseHeartbeatComment
		case line := <-lines:
			frame = sseDataFrame(line)
		}
		if !out.send(frame) {
			return
		}
	}
}

// endBrowserStream writes a stream's last words once its relay ended or a newer viewer took the
// session: the loop may see either first, so the decision is made here, once. A replaced
// viewer's relay ends because its input closed, so that viewer is told the session was taken
// over, and the relay gets a bounded moment to finish on that EOF so the deferred Kill finds it
// done. Any other end is the relay's own, and what it queued before exiting goes out: its
// relay_error line is the viewer's only explanation.
func endBrowserStream(out sseOut, viewer *browserViewer, lines <-chan []byte, ended <-chan struct{}, grace time.Duration) {
	select {
	case <-viewer.replaced:
		out.send(browserTakenOver)
		awaitRelayEnd(lines, ended, grace)
		return
	default:
	}
	for {
		select {
		case line := <-lines:
			if !out.send(sseDataFrame(line)) {
				return
			}
		default:
			return
		}
	}
}

// awaitRelayEnd waits at most grace for the relay to end. It does not watch the request: the
// cockpit closes its stream as soon as it reads taken_over.
func awaitRelayEnd(lines <-chan []byte, ended <-chan struct{}, grace time.Duration) {
	timer := time.NewTimer(grace)
	defer timer.Stop()
	drainBrowserLines(lines, ended, timer.C)
}

// drainBrowserLines drops what the relay still writes until it has ended, or until stop fires
// (a nil stop never does): a relay_error waiting for room would otherwise hold the exec's pump,
// and Wait with it.
func drainBrowserLines(lines <-chan []byte, ended <-chan struct{}, stop <-chan time.Time) {
	for {
		select {
		case <-ended:
			return
		case <-stop:
			return
		case <-lines:
		}
	}
}

func sseDataFrame(line []byte) []byte {
	return append(append([]byte("data: "), line...), '\n', '\n')
}

// sseOut writes SSE frames to the response, each flushed as it is written.
type sseOut struct {
	w       io.Writer
	flusher http.Flusher
}

// send reports false once the client is gone.
func (o sseOut) send(frame []byte) bool {
	if _, err := o.w.Write(frame); err != nil {
		return false
	}
	o.flush()
	return true
}

func (o sseOut) flush() {
	if o.flusher != nil {
		o.flusher.Flush()
	}
}

func (s *Server) handleBrowserInput(w http.ResponseWriter, r *http.Request) {
	session := r.PathValue("session")
	if !s.browserSessionAllowed(r.Context(), session) {
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "invalid_session"})
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeJSONStatus(w, http.StatusUnsupportedMediaType, map[string]string{"error": "json_required"})
		return
	}
	var event map[string]any
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, browserInputMaxBytes)).Decode(&event); err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_event"})
		return
	}
	if kind, _ := event["type"].(string); !browserInputTypes[kind] {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "input_type_not_allowed"})
		return
	}
	line, err := json.Marshal(event)
	if err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_event"})
		return
	}
	viewer := s.browserViewers.get(scopedIdentityID(r.Context()) + "\x00" + session)
	if viewer != nil {
		// The operator's hand is on the page before the event reaches it, so an agent call
		// racing this one is refused rather than interleaved.
		s.holdBrowserControl(r.Context(), session, viewer)
	}
	if viewer == nil || viewer.send(append(line, '\n')) != nil {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "no_live_view"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) browserSessionAllowed(ctx context.Context, session string) bool {
	if !mcpmanager.ValidBrowserSession(session) {
		return false
	}
	if strings.HasPrefix(session, "chatgpt-") {
		return s.chatGPTBrowser != nil && s.chatGPTBrowser.Owns(scopedCtx(ctx), scopedIdentityID(ctx), session)
	}
	return true
}

// claim makes pw the session's input target. A second viewer replaces the first: closing the
// old pipe ends the old relay's input, so there is never more than one hand on the browser.
func (v *browserViewers) claim(key string, pw *io.PipeWriter) *browserViewer {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.m == nil {
		v.m = map[string]*browserViewer{}
	}
	if old := v.m[key]; old != nil {
		close(old.replaced)
		_ = old.in.Close()
	}
	viewer := &browserViewer{in: pw, replaced: make(chan struct{})}
	v.m[key] = viewer
	return viewer
}

// release forgets viewer unless a newer one has already taken the session.
func (v *browserViewers) release(key string, viewer *browserViewer) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.m[key] == viewer {
		delete(v.m, key)
	}
}

func (v *browserViewers) get(key string) *browserViewer {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.m[key]
}

func (b *browserViewer) send(line []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, err := b.in.Write(line)
	return err
}

// browserLineSink splits the relay's stdout into lines for the SSE loop. It runs on the exec
// pump goroutine: frames are dropped when the viewer is behind, and a relay_error line, which is
// the viewer's only explanation for a stream that ends, always waits for room.
type browserLineSink struct {
	ctx          context.Context
	out          chan<- []byte
	pending      []byte
	privateLogin bool
}

func (b *browserLineSink) Write(p []byte) (int, error) {
	b.pending = append(b.pending, p...)
	for {
		i := bytes.IndexByte(b.pending, '\n')
		if i < 0 {
			break
		}
		line := bytes.Clone(b.pending[:i])
		b.pending = b.pending[i+1:]
		if len(line) == 0 {
			continue
		}
		if b.privateLogin {
			line = browserLoginMetadata(line)
			if len(line) == 0 {
				continue
			}
		}
		if !bytes.Contains(line, []byte(`"relay_error"`)) {
			select {
			case b.out <- line:
			default:
			}
			continue
		}
		select {
		case b.out <- line:
		case <-b.ctx.Done():
			return len(p), b.ctx.Err()
		}
	}
	if len(b.pending) > browserLineMax {
		b.pending = nil
	}
	return len(p), nil
}

// Browser metadata must not carry returning-login ID token hints or callback codes to the SPA.
func browserLoginMetadata(line []byte) []byte {
	var value any
	if json.Unmarshal(line, &value) != nil {
		return nil
	}
	var clean func(any) any
	clean = func(value any) any {
		switch typed := value.(type) {
		case map[string]any:
			for key, item := range typed {
				typed[key] = clean(item)
			}
		case []any:
			for key, item := range typed {
				typed[key] = clean(item)
			}
		case string:
			if parsed, err := url.Parse(typed); err == nil && parsed.Host != "" && (parsed.Scheme == "https" || parsed.Scheme == "http") {
				parsed.RawQuery, parsed.Fragment, parsed.User = "", "", nil
				return parsed.String()
			}
		}
		return value
	}
	result, err := json.Marshal(clean(value))
	if err != nil {
		return nil
	}
	return result
}
