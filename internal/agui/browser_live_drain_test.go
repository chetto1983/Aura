package agui

import (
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
