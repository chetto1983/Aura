package agui

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/browsercontrol"
)

// A JPEG's two markers around a little of its body.
var pictureBytes = []byte{0xff, 0xd8, 0xff, 0xe0, 'p', 'a', 'g', 'e', 0xff, 0xd9}

// scriptedPicture answers a picture with what the test gives it, and records who asked.
type scriptedPicture struct {
	jpeg []byte
	err  error
	// hang blocks until the request's context ends, as a relay that never prints does.
	hang   bool
	during func()
	mu     sync.Mutex
	asked  []string
	ended  error
}

func (p *scriptedPicture) Picture(ctx context.Context, session string) ([]byte, error) {
	p.mu.Lock()
	p.asked = append(p.asked, scopedIdentityID(ctx)+"/"+session)
	p.mu.Unlock()
	if p.during != nil {
		p.during()
	}
	if p.hang {
		<-ctx.Done()
		p.mu.Lock()
		p.ended = ctx.Err()
		p.mu.Unlock()
		return nil, ctx.Err()
	}
	return p.jpeg, p.err
}

func (p *scriptedPicture) calls() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.asked)
}

func pictureServer(t *testing.T, picture BrowserPicture, relay BrowserRelay) (*httptest.Server, *browsercontrol.Registry) {
	t.Helper()
	registry := &browsercontrol.Registry{}
	s := NewServer(&scriptedRunner{}, &fakeConvStore{}, ServerConfig{})
	if picture != nil {
		s.SetBrowserPicture(picture)
	}
	if relay != nil {
		s.SetBrowserRelay(relay)
	}
	s.SetBrowserControl(registry)
	mux := s.Mux()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, withPrincipal(r, r.Header.Get("X-Test-Identity")))
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(s.BeginShutdown)
	return srv, registry
}

func getPicture(t *testing.T, srv *httptest.Server, identity, session string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/browser/sessions/"+session+"/picture", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Test-Identity", identity)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(body)
}

func wantPicture(t *testing.T, srv *httptest.Server, identity, session string, status int, body string) {
	t.Helper()
	resp, got := getPicture(t, srv, identity, session)
	if resp.StatusCode != status || got != body {
		t.Fatalf("picture of %s for %s = %d %q, want %d %q", session, identity, resp.StatusCode, got, status, body)
	}
}

func TestBrowserPictureIsTheCallersOwnAndNotKept(t *testing.T) {
	picture := &scriptedPicture{jpeg: pictureBytes}
	srv, _ := pictureServer(t, picture, nil)
	resp, body := getPicture(t, srv, "alice", "portal")
	if resp.StatusCode != http.StatusOK || body != string(pictureBytes) {
		t.Fatalf("picture = %d %q", resp.StatusCode, body)
	}
	for header, want := range map[string]string{
		"Content-Type": "image/jpeg", "Cache-Control": "no-store", "X-Content-Type-Options": "nosniff",
	} {
		if got := resp.Header.Get(header); got != want {
			t.Fatalf("%s = %q, want %q", header, got, want)
		}
	}
	getPicture(t, srv, "bob", "portal")
	if got := picture.calls(); !slices.Equal(got, []string{"alice/portal", "bob/portal"}) {
		t.Fatalf("pictures asked as %q", got)
	}
}

func TestBrowserPictureRefusals(t *testing.T) {
	const noBrowser = `{"error":"no_browser"}` + "\n"
	picture := &scriptedPicture{err: ErrNoBrowser}
	srv, registry := pictureServer(t, picture, nil)
	wantPicture(t, srv, "alice", "portal", http.StatusNotFound, noBrowser)

	picture.err = errors.New("docker is down")
	wantPicture(t, srv, "alice", "portal", http.StatusBadGateway, `{"error":"picture_failed"}`+"\n")

	before := len(picture.calls())
	// The private sign-in gives no picture, whoever asks, and neither does a name that is none.
	wantPicture(t, srv, "alice", "chatgpt-0123456789abcdef01234567", http.StatusNotFound, noBrowser)
	wantPicture(t, srv, "alice", "not%20a%20session", http.StatusNotFound, `{"error":"invalid_session"}`+"\n")
	registry.Hold("alice", "portal", "her phone")
	wantPicture(t, srv, "alice", "portal", http.StatusConflict, `{"error":"in_control"}`+"\n")
	if got := len(picture.calls()); got != before {
		t.Fatalf("a refused picture still looked into the box: %q", picture.calls())
	}
	// Another identity's hold on a session of the same name is not hers.
	picture.err, picture.jpeg = nil, pictureBytes
	wantPicture(t, srv, "bob", "portal", http.StatusOK, string(pictureBytes))
}

// A person who takes the page while the picture is being made may already be typing in it.
func TestBrowserPictureTakenInControlIsNotServed(t *testing.T) {
	picture := &scriptedPicture{jpeg: pictureBytes}
	srv, registry := pictureServer(t, picture, nil)
	picture.during = func() { registry.Hold("alice", "portal", "her laptop") }
	wantPicture(t, srv, "alice", "portal", http.StatusConflict, `{"error":"in_control"}`+"\n")
}

// A box too slow to answer may still have the page open: the card keeps its way in.
func TestBrowserPictureOfAHungRelayEndsAfterThreeSeconds(t *testing.T) {
	picture := &scriptedPicture{hang: true}
	srv, _ := pictureServer(t, picture, nil)
	started := time.Now()
	wantPicture(t, srv, "alice", "portal", http.StatusBadGateway, `{"error":"picture_failed"}`+"\n")
	if took := time.Since(started); took < 2900*time.Millisecond || took > 5*time.Second {
		t.Fatalf("the picture took %s, want about 3s", took)
	}
	picture.mu.Lock()
	defer picture.mu.Unlock()
	if !errors.Is(picture.ended, context.DeadlineExceeded) {
		t.Fatalf("the relay's context ended with %v, want its deadline", picture.ended)
	}
}

func TestBrowserPictureLeavesAnOpenViewAlone(t *testing.T) {
	relay := &echoRelay{}
	srv, _ := pictureServer(t, &scriptedPicture{jpeg: pictureBytes}, relay)
	stream := openBrowserStream(t, srv, "alice", "portal")
	defer stream.close()
	stream.next(t)
	wantPicture(t, srv, "alice", "portal", http.StatusOK, string(pictureBytes))
	wantPost(t, srv, "control", `{"held":true}`, http.StatusNoContent, "")
	wantPost(t, srv, "input", keyEvent, http.StatusNoContent, "")
	waitFor(t, "the hold and the key to reach the view's relay", func() bool { return len(relay.received(0)) == 2 })
	relay.mu.Lock()
	defer relay.mu.Unlock()
	if len(relay.sessions) != 1 {
		t.Fatalf("the picture opened a view of its own: %q", relay.sessions)
	}
}

func TestBrowserPictureWithoutABrowserWired(t *testing.T) {
	srv, _ := pictureServer(t, nil, nil)
	wantPicture(t, srv, "alice", "portal", http.StatusServiceUnavailable, `{"error":"browser_unavailable"}`+"\n")
}
