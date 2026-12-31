package agui

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A replaced viewer's relay that outlives the takeover grace is killed, and may write a full
// buffer and a relay_error as it dies, when nothing reads the stream's lines any more. The
// stream keeps them drained, so the relay ends while its viewer is still connected; otherwise
// the relay_error would hold the exec's pump, and Wait with it, until the request ended.
func TestBrowserLiveReplacedRelayEndsWhenItErrsAfterTheGrace(t *testing.T) {
	relay := &echoRelay{endDelay: time.Hour, errsOnKill: true}
	srv := browserTestServer(t, relay)
	first := openBrowserStream(t, srv, "alice", "login")
	defer first.close()
	first.next(t)
	second := openBrowserStream(t, srv, "alice", "login")
	defer second.close()
	second.next(t)
	waitFor(t, "the replaced viewer's relay to end", func() bool {
		select {
		case <-relay.handle(0).done:
			return true
		default:
			return false
		}
	})
}

// hangUp is a client that leaves after its second line.
type hangUp struct {
	said  []string
	leave context.CancelFunc
}

func (h *hangUp) Write(p []byte) (int, error) {
	if h.said = append(h.said, string(p)); len(h.said) == 2 {
		h.leave()
	}
	return len(p), nil
}

// A page that never stops moving must not hold back who has the control, or where its fields are.
func TestBrowserLiveSaysWhatWaitsBeforeAFrame(t *testing.T) {
	for range 200 {
		lines := newBrowserLines()
		lines.put([]byte(`{"type":"frame"}`))
		lines.put([]byte(`{"type":"fields"}`))
		client, leave := context.WithCancel(t.Context())
		out := &hangUp{leave: leave}
		viewer := &browserViewer{replaced: make(chan struct{}), left: make(chan struct{})}
		if (&Server{}).showBrowser(t.Context(), client, sseOut{w: out}, viewer, lines, make(chan struct{})) {
			t.Fatal("a client that is gone ended its stream on purpose")
		}
		if !strings.Contains(out.said[0], "fields") {
			t.Fatalf("the frame went first: %q", out.said)
		}
	}
}
