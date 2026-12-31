package agui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/browsercontrol"
)

const (
	viewPhone      = `{"type":"view","width":360,"height":676}`
	viewReset      = `{"type":"view_reset"}`
	touchFrameRate = `{"type":"config","maxFps":15}`
	mouseFrameRate = `{"type":"config","maxFps":30}`
	postPhone      = `{"width":360,"height":676,"touch":true}`
	heldByFinger   = `{"type":"hold","on":true,"touch":true}`
	heldByMouse    = `{"type":"hold","on":true,"touch":false}`
	letGo          = `{"type":"hold","on":false,"touch":true}`
)

// postBrowser posts body to one of a session's routes and returns the status and the error code.
func postBrowser(t *testing.T, srv *httptest.Server, identity, session, route, body string) (int, string) {
	t.Helper()
	viewer, _ := lastViewers.Load(viewerKey(srv, identity, session))
	name, _ := viewer.(string)
	return postBrowserAs(t, srv, name, identity, session, route, "application/json", body)
}

// postBrowserAs posts in the name of one viewer.
func postBrowserAs(t *testing.T, srv *httptest.Server, viewer, identity, session, route, contentType, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/browser/sessions/"+session+"/"+route+"?viewer="+viewer, strings.NewReader(body))
	req.Header.Set("X-Test-Identity", identity)
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("post %s: %v", route, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	_, code, _ := strings.Cut(string(raw), `"error":"`)
	code, _, _ = strings.Cut(code, `"`)
	return resp.StatusCode, code
}

func wantPost(t *testing.T, srv *httptest.Server, route, body string, status int, code string) {
	t.Helper()
	if gotStatus, gotCode := postBrowser(t, srv, "alice", "portal", route, body); gotStatus != status || gotCode != code {
		t.Fatalf("%s %s = %d %q, want %d %q", route, body, gotStatus, gotCode, status, code)
	}
}

func viewedBrowserServer(t *testing.T, relay *echoRelay) (*httptest.Server, *browsercontrol.Registry) {
	t.Helper()
	registry := &browsercontrol.Registry{}
	return newBrowserTestServer(t, relay, registry), registry
}

func TestBrowserInputNeedsControl(t *testing.T) {
	relay := &echoRelay{}
	srv, registry := viewedBrowserServer(t, relay)
	stream := openBrowserStream(t, srv, "alice", "portal")
	defer stream.close()
	stream.next(t)

	wantPost(t, srv, "input", keyEvent, http.StatusConflict, "not_in_control")
	if got := relay.received(0); len(got) != 0 {
		t.Fatalf("input before control reached the relay: %q", got)
	}
	if registry.Held("alice", "portal") {
		t.Fatal("a refused input took control")
	}

	wantPost(t, srv, "control", `{"held":true}`, http.StatusNoContent, "")
	wantPost(t, srv, "input", keyEvent, http.StatusNoContent, "")
	waitFor(t, "the key to reach the relay", func() bool {
		got := relay.received(0)
		return len(got) == 2 && got[0] == heldByMouse && strings.Contains(got[1], "keyDown")
	})

	wantPost(t, srv, "control", `{"held":false}`, http.StatusNoContent, "")
	wantPost(t, srv, "input", keyEvent, http.StatusConflict, "not_in_control")
}

// Without a registry nobody can take control, so nothing may drive the page either.
func TestBrowserInputIsRefusedWithNoControlWired(t *testing.T) {
	relay := &echoRelay{}
	srv := newBrowserTestServer(t, relay, nil)
	stream := openBrowserStream(t, srv, "alice", "portal")
	defer stream.close()
	stream.next(t)
	wantPost(t, srv, "input", keyEvent, http.StatusConflict, "not_in_control")
	if got := relay.received(0); len(got) != 0 {
		t.Fatalf("input reached the relay: %q", got)
	}
}

func TestBrowserConfigIsNotTakenFromThePage(t *testing.T) {
	relay := &echoRelay{}
	srv, _ := viewedBrowserServer(t, relay)
	stream := openBrowserStream(t, srv, "alice", "portal")
	defer stream.close()
	stream.next(t)
	wantPost(t, srv, "control", `{"held":true}`, http.StatusNoContent, "")
	for _, line := range []string{`{"type":"config","maxFps":120}`, viewPhone, viewReset, heldByFinger} {
		wantPost(t, srv, "input", line, http.StatusBadRequest, "input_type_not_allowed")
	}
	if got := relay.received(0); !slices.Equal(got, []string{heldByMouse}) {
		t.Fatalf("a server's message came from the page: %q", got)
	}
}

func TestBrowserViewSetsTheSizeWithoutTakingControl(t *testing.T) {
	relay := &echoRelay{}
	srv, registry := viewedBrowserServer(t, relay)
	stream := openBrowserStream(t, srv, "alice", "portal")
	defer stream.close()
	stream.next(t)

	wantPost(t, srv, "view", postPhone, http.StatusNoContent, "")
	wantPost(t, srv, "view", `{"width":1280,"height":240}`, http.StatusNoContent, "")
	wantPost(t, srv, "view", `{"reset":true}`, http.StatusNoContent, "")
	want := []string{
		touchFrameRate, viewPhone,
		mouseFrameRate, `{"type":"view","width":1280,"height":240}`,
		viewReset,
	}
	waitFor(t, "the relay to be told each size", func() bool { return slices.Equal(relay.received(0), want) })
	if registry.Held("alice", "portal") {
		t.Fatal("setting the size took control")
	}
}

func TestBrowserViewRefusesASizeOutsideTheBounds(t *testing.T) {
	relay := &echoRelay{}
	srv, _ := viewedBrowserServer(t, relay)
	stream := openBrowserStream(t, srv, "alice", "portal")
	defer stream.close()
	stream.next(t)

	for name, body := range map[string]string{
		"too narrow":       `{"width":319,"height":676}`,
		"too wide":         `{"width":1281,"height":676}`,
		"too short":        `{"width":360,"height":239}`,
		"too tall":         `{"width":360,"height":1281}`,
		"zero":             `{"width":0,"height":0}`,
		"negative":         `{"width":-1,"height":676}`,
		"a string":         `{"width":"360","height":676}`,
		"a fraction":       `{"width":360.5,"height":676}`,
		"huge":             `{"width":360,"height":1e300}`,
		"missing height":   `{"width":360}`,
		"missing width":    `{"height":676,"touch":true}`,
		"empty":            `{}`,
		"null":             `null`,
		"reset set to no":  `{"reset":false}`,
		"touch not a bool": `{"width":360,"height":676,"touch":"yes"}`,
		"malformed":        `{"width":`,
	} {
		t.Run(name, func(t *testing.T) {
			wantPost(t, srv, "view", body, http.StatusBadRequest, "invalid_size")
		})
	}
	if got := relay.received(0); len(got) != 0 {
		t.Fatalf("a refused size reached the relay: %q", got)
	}
}

func TestBrowserViewIsTheCallersOwn(t *testing.T) {
	relay := &echoRelay{}
	srv, _ := viewedBrowserServer(t, relay)
	stream := openBrowserStream(t, srv, "alice", "portal")
	defer stream.close()
	stream.next(t)

	for name, tc := range map[string]struct {
		identity, session string
		status            int
		code              string
	}{
		"another identity":           {"mallory", "portal", http.StatusConflict, "no_live_view"},
		"a session nobody watches":   {"alice", "other", http.StatusConflict, "no_live_view"},
		"a traversal-shaped session": {"alice", "..%2Fx", http.StatusNotFound, "invalid_session"},
		"a sign-in that is not hers": {"alice", "chatgpt-0123456789abcdef01234567", http.StatusNotFound, "invalid_session"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, body := range []string{postPhone, `{"reset":true}`} {
				if status, code := postBrowser(t, srv, tc.identity, tc.session, "view", body); status != tc.status || code != tc.code {
					t.Fatalf("%s = %d %q, want %d %q", body, status, code, tc.status, tc.code)
				}
			}
		})
	}
	if got := relay.received(0); len(got) != 0 {
		t.Fatalf("alice's relay was driven by someone else: %q", got)
	}
}

// ended reports whether the i-th relay has exited.
func (e *echoRelay) ended(i int) func() bool {
	return func() bool {
		select {
		case <-e.handle(i).done:
			return true
		default:
			return false
		}
	}
}

func TestBrowserStreamEndResetsTheSize(t *testing.T) {
	t.Run("a view that leaves gives the page its size back before the relay goes", func(t *testing.T) {
		// The relay needs a moment for the reset after its input closes: a Kill in it would cut
		// the reset short.
		relay := &echoRelay{endDelay: 100 * time.Millisecond}
		srv, registry := viewedBrowserServer(t, relay)
		stream := openBrowserStream(t, srv, "alice", "portal")
		stream.next(t)
		wantPost(t, srv, "view", postPhone, http.StatusNoContent, "")
		wantPost(t, srv, "control", `{"held":true}`, http.StatusNoContent, "")
		wantPost(t, srv, "view", `{"leave":true}`, http.StatusNoContent, "")
		if got := relay.received(0); !slices.Equal(got, []string{touchFrameRate, viewPhone, heldByFinger, viewReset}) {
			t.Fatalf("the relay received %q, want the reset last", got)
		}
		if relay.handle(0).killedRunning.Load() {
			t.Fatal("the relay was killed before it could give the size back")
		}
		if registry.Held("alice", "portal") {
			t.Fatal("the view left and the session is still held")
		}
		wantPost(t, srv, "view", postPhone, http.StatusConflict, "no_live_view")
	})
	t.Run("a view that asked for no size, or gave it back, resets nothing", func(t *testing.T) {
		relay := &echoRelay{}
		srv, _ := viewedBrowserServer(t, relay)
		watching := openBrowserStream(t, srv, "alice", "portal")
		watching.next(t)
		watching.close()
		waitFor(t, "the relay to end", relay.ended(0))
		if got := relay.received(0); len(got) != 0 {
			t.Fatalf("watching alone resized the page: %q", got)
		}
		closed := openBrowserStream(t, srv, "alice", "portal")
		closed.next(t)
		wantPost(t, srv, "view", postPhone, http.StatusNoContent, "")
		wantPost(t, srv, "view", `{"reset":true}`, http.StatusNoContent, "")
		closed.close()
		waitFor(t, "the relay to end", relay.ended(1))
		if got := relay.received(1); !slices.Equal(got, []string{touchFrameRate, viewPhone, viewReset}) {
			t.Fatalf("the relay received %q, want one reset", got)
		}
	})
	t.Run("a replaced viewer leaves the size to the newer one, whose end resets it", func(t *testing.T) {
		relay := &echoRelay{}
		srv, _ := viewedBrowserServer(t, relay)
		first := openBrowserStream(t, srv, "alice", "portal")
		defer first.close()
		first.next(t)
		wantPost(t, srv, "view", postPhone, http.StatusNoContent, "")
		second := openBrowserStream(t, srv, "alice", "portal")
		second.next(t)
		waitFor(t, "the replaced relay to end", relay.ended(0))
		if got := relay.received(0); !slices.Equal(got, []string{touchFrameRate, viewPhone}) {
			t.Fatalf("the replaced viewer's relay received %q, want no reset", got)
		}
		second.close()
		waitFor(t, "the newer relay to end", relay.ended(1))
		if got := relay.received(1); !slices.Equal(got, []string{viewReset}) {
			t.Fatalf("the last viewer's relay received %q, want the reset", got)
		}
	})
	t.Run("a relay that is stuck is killed after the grace", func(t *testing.T) {
		relay := &echoRelay{endDelay: time.Hour}
		srv, _ := viewedBrowserServer(t, relay)
		stream := openBrowserStream(t, srv, "alice", "portal")
		stream.next(t)
		wantPost(t, srv, "view", postPhone, http.StatusNoContent, "")
		stream.close()
		waitFor(t, "the stuck relay to be killed", relay.ended(0))
		if !relay.handle(0).killedRunning.Load() {
			t.Fatal("the stuck relay ended by itself")
		}
	})
}

// Two windows open one session at once, each asking for its size and for control. One of them is
// left, and once both have left nothing is held and the page has its own size.
func TestBrowserTwoViewersRacingLeaveOneOwner(t *testing.T) {
	relay := &echoRelay{}
	srv, registry := viewedBrowserServer(t, relay)
	var wg sync.WaitGroup
	streams := make([]*sseReader, 2)
	for i := range streams {
		wg.Go(func() {
			streams[i] = openBrowserStream(t, srv, "alice", "portal")
			for _, post := range [][2]string{{"view", postPhone}, {"control", `{"held":true}`}, {"input", keyEvent}} {
				if status, code := postBrowserAs(t, srv, streams[i].viewer, "alice", "portal", post[0], "application/json", post[1]); status != http.StatusNoContent && status != http.StatusConflict {
					t.Errorf("%s = %d %q", post[0], status, code)
				}
			}
		})
	}
	wg.Wait()
	for _, stream := range streams {
		if status, code := postBrowserAs(t, srv, stream.viewer, "alice", "portal", "view", "application/json", `{"leave":true}`); status != http.StatusNoContent && status != http.StatusConflict {
			t.Errorf("leave = %d %q", status, code)
		}
	}
	waitFor(t, "both relays to end", func() bool { return relay.ended(0)() && relay.ended(1)() })
	waitFor(t, "control to be released", func() bool { return !registry.Held("alice", "portal") })
	resets := 0
	for i := range streams {
		got := relay.received(i)
		if n := len(got); n > 0 && got[n-1] == viewReset {
			resets++
		}
	}
	if resets != 1 {
		t.Fatalf("%d relays gave the size back, want the last viewer's alone: %q, %q", resets, relay.received(0), relay.received(1))
	}
}

// The relay reads the page's fields only while a person holds the page with a finger, so it is told
// when that begins and when it ends.
func TestBrowserHoldReachesTheRelay(t *testing.T) {
	relay := &echoRelay{}
	srv, _ := viewedBrowserServer(t, relay)
	stream := openBrowserStream(t, srv, "alice", "portal")
	defer stream.close()
	stream.next(t)
	want := []string{}
	post := func(route, body string, lines ...string) {
		t.Helper()
		wantPost(t, srv, route, body, http.StatusNoContent, "")
		want = append(want, lines...)
		waitFor(t, "the relay to hear of "+body, func() bool { return slices.Equal(relay.received(0), want) })
	}

	post("control", `{"held":true}`, heldByMouse)
	// A view that takes control as it opens says only afterwards that a finger is on it.
	post("view", postPhone, touchFrameRate, viewPhone, heldByFinger)
	post("view", postPhone, touchFrameRate, viewPhone)
	post("view", `{"reset":true}`, viewReset)
	post("control", `{"held":false}`, letGo)
	post("view", `{"width":1280,"height":240}`, mouseFrameRate, `{"type":"view","width":1280,"height":240}`)
	post("control", `{"held":true}`, heldByMouse)
}
