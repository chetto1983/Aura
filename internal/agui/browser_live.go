package agui

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

// browser_live.go serves the cockpit's live view of one agent-browser session in the caller's
// own box (prd.md §12, authenticated browsing). The viewport stream binds loopback inside the box
// netns and exec is Aura's only channel in, so a GET opens the image's relay over a stdin-capable
// exec and forwards its NDJSON lines as SSE, while a POST writes one viewer input event to that
// relay's stdin. The key is the caller's identity plus the session name, so a viewer can only
// ever reach its own box. Input needs control (browser_control.go), the page's size does not
// (browser_view.go).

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
var browserInputTypes = map[string]bool{"input_mouse": true, "input_keyboard": true, "input_touch": true}

const browserInputMaxBytes = 16 << 10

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
	// sized records that the page has a size this view asked for, which its end undoes. A viewer
	// that takes the session inherits it with the page.
	sized atomic.Bool
	// touch records that a finger is on the view, as its last size said.
	touch atomic.Bool
}

// browserTakenOver is the line a replaced viewer's stream ends with; the cockpit already maps
// the reason to its "open in another window" message.
var browserTakenOver = []byte("data: {\"type\":\"relay_error\",\"reason\":\"taken_over\"}\n\n")

// browserRelayGrace bounds how long an ending stream waits for its relay, whose input has just
// closed, to exit on its own: a Kill would cut short the page getting its size back, and one that
// finds the exec done spares a docker exec of the job-tree kill. The relay exits within moments
// of its stdin EOF.
const browserRelayGrace = time.Second

func (s *Server) registerBrowserLiveRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/browser/sessions/{session}/stream", s.handleBrowserStream)
	mux.HandleFunc("POST /api/browser/sessions/{session}/input", s.handleBrowserInput)
	s.registerBrowserViewRoutes(mux)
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
	key := browserViewerKey(ctx, session)
	lines := newBrowserLines()
	pr, pw := io.Pipe()
	h, err := s.browserRelay.Open(ctx, session, pr, &browserLineSink{lines: lines, privateLogin: privateLogin})
	if err != nil {
		_ = pw.Close()
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "sandbox_unavailable"})
		return
	}
	ended := make(chan struct{})
	go func() { _, _ = h.Wait(); close(ended) }()
	viewer := s.browserViewers.claim(key, pw)
	defer func() {
		last := s.browserViewers.release(key, viewer)
		s.releaseBrowserControl(ctx, session, viewer)
		left := make(chan struct{})
		go func() { viewer.leave(last); close(left) }()
		awaitRelayEnd(lines, ended, browserRelayGrace)
		h.Kill()
		lines.drain(ended, nil)
		_ = pw.Close()
		<-left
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
			endBrowserStream(out, viewer, lines)
			return
		case <-viewer.replaced:
			endBrowserStream(out, viewer, lines)
			return
		case <-heartbeatC:
			frame = sseHeartbeatComment
		case line := <-lines.rest:
			frame = sseDataFrame(line)
		case line := <-lines.frame:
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
// over. Any other end is the relay's own, and what it queued before exiting goes out: its
// relay_error line is the viewer's only explanation.
func endBrowserStream(out sseOut, viewer *browserViewer, lines browserLines) {
	select {
	case <-viewer.replaced:
		out.send(browserTakenOver)
		return
	default:
	}
	for _, waiting := range []<-chan []byte{lines.frame, lines.rest} {
		for len(waiting) > 0 {
			if !out.send(sseDataFrame(<-waiting)) {
				return
			}
		}
	}
}

// awaitRelayEnd waits at most grace for the relay to end. It does not watch the request: the
// cockpit closes its stream as soon as it reads taken_over.
func awaitRelayEnd(lines browserLines, ended <-chan struct{}, grace time.Duration) {
	timer := time.NewTimer(grace)
	defer timer.Stop()
	lines.drain(ended, timer.C)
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
	var event map[string]any
	session, ok := s.browserPost(w, r, &event, "invalid_event")
	if !ok {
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
	viewer := s.browserViewers.get(browserViewerKey(r.Context(), session))
	if viewer != nil && !s.hasBrowserControl(r.Context(), session, viewer) {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "not_in_control"})
		return
	}
	if viewer == nil || viewer.send(append(line, '\n')) != nil {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "no_live_view"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// browserPost reads the JSON body of a post about one session. When the session is not the
// caller's to name, or the body is not what the route takes, it answers itself and ok is false.
func (s *Server) browserPost(w http.ResponseWriter, r *http.Request, body any, invalid string) (session string, ok bool) {
	session = r.PathValue("session")
	if !s.browserSessionAllowed(r.Context(), session) {
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "invalid_session"})
		return "", false
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeJSONStatus(w, http.StatusUnsupportedMediaType, map[string]string{"error": "json_required"})
		return "", false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, browserInputMaxBytes)).Decode(body); err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": invalid})
		return "", false
	}
	return session, true
}

func browserViewerKey(ctx context.Context, session string) string {
	return scopedIdentityID(ctx) + "\x00" + session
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
	viewer := &browserViewer{in: pw, replaced: make(chan struct{})}
	if old := v.m[key]; old != nil {
		close(old.replaced)
		_ = old.in.Close()
		viewer.sized.Store(old.sized.Load())
	}
	v.m[key] = viewer
	return viewer
}

// release forgets viewer and reports whether it was still the session's: false when a newer one
// has taken it.
func (v *browserViewers) release(key string, viewer *browserViewer) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.m[key] != viewer {
		return false
	}
	delete(v.m, key)
	return true
}

// withCurrent runs do on the session's viewer while none can take its place or leave, and
// reports whether there is one.
func (v *browserViewers) withCurrent(key string, do func(*browserViewer)) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	viewer := v.m[key]
	if viewer != nil {
		do(viewer)
	}
	return viewer != nil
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
