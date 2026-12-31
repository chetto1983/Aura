package agui

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
)

// browser_viewers.go keeps the one viewer of each browser session (prd.md §12): the stream that
// shows its page, and the relay that stream opened. A viewer has a name, which its stream says first
// and every post of its view carries: a post that arrives late acts on no view but its own.

type browserViewers struct {
	mu sync.Mutex
	m  map[string]*browserViewer
}

type browserViewer struct {
	// id is random: after a restart a late post must find nobody of its name.
	id string
	mu sync.Mutex // one write of lines at a time, never interleaved
	in *io.PipeWriter
	// replaced closes when a newer viewer takes the session, so this one's stream can say why it
	// ends instead of looking like a dropped connection.
	replaced chan struct{}
	// left closes when nobody will come back to this view, and its stream ends at once.
	left     chan struct{}
	leaveNow func()
	// dropped records that its stream has ended without a word: what it holds is kept for a while.
	dropped atomic.Bool
	// gone closes once the relay has ended too, after the page got its size back.
	gone chan struct{}
	// sized records that the page has a size this view asked for, which its end undoes. A viewer
	// that takes the session inherits it with the page.
	sized atomic.Bool
	// touch records that a finger is on the view, as its last size said. It is inherited too: the
	// same phone may be coming back.
	touch atomic.Bool
}

func browserViewerKey(ctx context.Context, session string) string {
	return scopedIdentityID(ctx) + "\x00" + session
}

// claim makes pw the session's input target. A second viewer replaces the first, whether that one's
// stream is open or has dropped: closing the old pipe ends the old relay's input, so there is never
// more than one hand on the browser. The size, the finger and, through transfer, the control stay
// with the person.
func (v *browserViewers) claim(key string, pw *io.PipeWriter, transfer func(from, to *browserViewer)) *browserViewer {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.m == nil {
		v.m = map[string]*browserViewer{}
	}
	viewer := &browserViewer{id: rand.Text(), in: pw, replaced: make(chan struct{}), left: make(chan struct{}), gone: make(chan struct{})}
	viewer.leaveNow = sync.OnceFunc(func() { close(viewer.left) })
	if old := v.m[key]; old != nil {
		close(old.replaced)
		_ = old.in.Close()
		viewer.sized.Store(old.sized.Load())
		viewer.touch.Store(old.touch.Load())
		transfer(old, viewer)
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

// withPosting runs do on the viewer r is a post of, while none can take its place or leave. It
// reports whether that viewer is the session's.
func (v *browserViewers) withPosting(r *http.Request, session string, do func(*browserViewer)) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	viewer := v.m[browserViewerKey(r.Context(), session)]
	if viewer == nil || viewer.id != r.URL.Query().Get("viewer") {
		return false
	}
	do(viewer)
	return true
}

// posting is the viewer r is a post of, nil when it is not the session's.
func (v *browserViewers) posting(r *http.Request, session string) (viewer *browserViewer) {
	v.withPosting(r, session, func(current *browserViewer) { viewer = current })
	return viewer
}

func (b *browserViewer) send(lines []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, err := b.in.Write(lines)
	return err
}
