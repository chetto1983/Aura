package agui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

// browser_live.go serves the cockpit's live view of one agent-browser session in the caller's
// own box (prd.md §12, authenticated browsing). The viewport stream binds loopback inside the box
// netns and exec is Aura's only channel in, so a GET opens the image's relay over a stdin-capable
// exec and forwards its NDJSON lines as SSE, while a POST writes viewer input events to that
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

// browserInputMaxBytes holds browserInputMaxEvents of the longest events there are, which are keys.
const browserInputMaxBytes = 64 << 10

// browserTakenOver is the line a replaced viewer's stream ends with; the cockpit already maps
// the reason to its "open in another window" message.
var browserTakenOver = []byte("data: {\"type\":\"relay_error\",\"reason\":\"taken_over\"}\n\n")

// browserRelayGrace bounds how long an ending stream waits for its relay, whose input has just
// closed, to exit on its own: a Kill would cut short the page getting its size back, and one that
// finds the exec done spares a docker exec of the job-tree kill. The relay exits within moments
// of its stdin EOF.
const browserRelayGrace = time.Second

// browserStreamGrace is how long a page in a person's hands is kept for them after their stream
// has dropped: going to another app for a code can cut it in the middle of a sign-in.
const browserStreamGrace = 2 * time.Minute

// browserWriteGrace is how long a client may read nothing before its stream counts as dropped: a tab
// the phone has frozen keeps its connection, and a write to it would wait as long as that lasts.
const browserWriteGrace = 30 * time.Second

// browserInputMaxEvents is how many events one post may carry: what waited in the cockpit while the
// post before was on its way.
const browserInputMaxEvents = 200

func (s *Server) registerBrowserLiveRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/browser/sessions/{session}/stream", s.handleBrowserStream)
	mux.HandleFunc("POST /api/browser/sessions/{session}/input", s.handleBrowserInput)
	mux.HandleFunc("POST /api/browser/sessions/{session}/back", s.handleBrowserBack)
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
	flusher, _ := w.(http.Flusher)
	out := sseOut{w: w, flusher: flusher, limit: http.NewResponseController(w).SetWriteDeadline}
	if s.browserViewers.takenSince(r, session) {
		startBrowserStream(w, privateLogin)
		out.send(browserTakenOver)
		return
	}
	// The relay outlives the request: a stream that drops may keep its page for a while.
	ctx, endStream := s.untilShutdown(context.WithoutCancel(r.Context()))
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
	if r.Context().Err() != nil {
		// Nobody is left to show the page to, and a newer stream of the person's may have it.
		_ = pw.Close()
		endBrowserRelay(h, lines, ended)
		return
	}
	viewer := s.claimBrowser(ctx, session, pw)
	defer func() {
		last := s.browserViewers.release(key, viewer)
		s.releaseBrowserControl(ctx, session, viewer)
		left := make(chan struct{})
		go func() { viewer.endInput(last); close(left) }()
		endBrowserRelay(h, lines, ended)
		_ = pw.Close()
		<-left
		s.browserViewers.ended(key, viewer)
	}()

	startBrowserStream(w, privateLogin)
	held := s.hasBrowserControl(ctx, session, viewer)
	out.send(fmt.Appendf(nil, "data: {\"type\":\"control\",\"held\":%t,\"viewer\":%q}\n\n", held, viewer.id))
	if held {
		_ = s.tellBrowserHold(ctx, session, viewer)
	}
	if !s.showBrowser(ctx, r.Context(), out, viewer, lines, ended) && !privateLogin {
		s.awaitBrowserReturn(ctx, session, viewer, lines, ended)
	}
}

func startBrowserStream(w http.ResponseWriter, privateLogin bool) {
	w.Header().Set("Content-Type", "text/event-stream")
	if !privateLogin {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
}

// showBrowser writes what the relay says to the viewer's stream until one of them ends, and reports
// whether that end was meant: false when the client is gone without a word.
func (s *Server) showBrowser(ctx, client context.Context, out sseOut, viewer *browserViewer, lines browserLines, ended <-chan struct{}) bool {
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
			return true
		case <-client.Done():
			return false
		case <-viewer.left:
			return true
		case <-ended:
			endBrowserStream(out, viewer, lines)
			return true
		case <-viewer.replaced:
			endBrowserStream(out, viewer, lines)
			return true
		case <-heartbeatC:
			frame = sseHeartbeatComment
		case line := <-lines.rest:
			frame = sseDataFrame(line)
		case line := <-lines.frame:
			// What came with it goes first: under a steady stream of frames it would wait its turn.
			for len(lines.rest) > 0 {
				if !out.send(sseDataFrame(<-lines.rest)) {
					return false
				}
			}
			frame = sseDataFrame(line)
		}
		if !out.send(frame) {
			return false
		}
	}
}

// awaitBrowserReturn keeps a page that was in a person's hands when their stream dropped: held, at
// its size and with its relay, until they come back (claim), say they will not, or browserStreamGrace
// has passed. A page nobody had in control has nothing to be kept from.
func (s *Server) awaitBrowserReturn(ctx context.Context, session string, viewer *browserViewer, lines browserLines, ended <-chan struct{}) {
	// Before the registry is read: a hand-back that arrives now ends the wait itself.
	viewer.dropped.Store(true)
	if !s.hasBrowserControl(ctx, session, viewer) {
		return
	}
	timer := time.NewTimer(browserStreamGrace)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			return
		case <-viewer.left:
			return
		case <-viewer.replaced:
			return
		case <-ended:
			return
		case <-lines.rest:
		case <-lines.frame:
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

// endBrowserRelay returns once a relay whose input has closed, or is about to, has ended.
func endBrowserRelay(h BrowserRelayHandle, lines browserLines, ended <-chan struct{}) {
	awaitRelayEnd(lines, ended, browserRelayGrace)
	h.Kill()
	lines.drain(ended, nil)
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
	// limit sets until when a write may wait for the client; nil lets it wait.
	limit func(time.Time) error
}

// send reports false once the client is gone, or has read nothing for browserWriteGrace.
func (o sseOut) send(frame []byte) bool {
	if o.limit != nil {
		_ = o.limit(time.Now().Add(browserWriteGrace)) // without one the write only waits longer
	}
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
	var body map[string]any
	session, ok := s.browserPost(w, r, &body, "invalid_event")
	if !ok {
		return
	}
	lines, refusal := browserInputLines(body)
	if refusal != "" {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": refusal})
		return
	}
	s.sendBrowserInput(w, r, session, lines)
}

func (s *Server) sendBrowserInput(w http.ResponseWriter, r *http.Request, session string, lines []byte) {
	viewer := s.browserViewers.posting(r, session)
	if viewer != nil && !s.hasBrowserControl(r.Context(), session, viewer) {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "not_in_control"})
		return
	}
	if viewer == nil || viewer.send(lines) != nil {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "no_live_view"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// browserInputLines is what the relay is told of one event, or of the `events` of a body in their
// order. One that a page may not send refuses them all, and refusal says so without their content.
func browserInputLines(body map[string]any) (lines []byte, refusal string) {
	events := []any{body}
	if batch, many := body["events"]; many {
		events, _ = batch.([]any)
		if len(events) == 0 || len(events) > browserInputMaxEvents {
			return nil, "invalid_event"
		}
	}
	for _, item := range events {
		event, _ := item.(map[string]any)
		if kind, _ := event["type"].(string); !browserInputTypes[kind] {
			return nil, "input_type_not_allowed"
		}
		line, err := json.Marshal(event)
		if err != nil {
			return nil, "invalid_event"
		}
		lines = append(append(lines, line...), '\n')
	}
	return lines, ""
}

// handleBrowserBack takes the page back, as its own back button would. It asks for control, as any
// other input does.
func (s *Server) handleBrowserBack(w http.ResponseWriter, r *http.Request) {
	var body struct{}
	session, ok := s.browserPost(w, r, &body, "invalid_event")
	if !ok {
		return
	}
	s.sendBrowserInput(w, r, session, []byte("{\"type\":\"back\"}\n"))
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

func (s *Server) browserSessionAllowed(ctx context.Context, session string) bool {
	if !mcpmanager.ValidBrowserSession(session) {
		return false
	}
	if strings.HasPrefix(session, "chatgpt-") {
		return s.chatGPTBrowser != nil && s.chatGPTBrowser.Owns(scopedCtx(ctx), scopedIdentityID(ctx), session)
	}
	return true
}
