package agui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chetto1983/aura/internal/browsercontrol"
)

// The two minutes a dropped stream keeps the page, on synctest's clock: the routes are called with
// no network between, and a goroutine left behind fails the bubble.

type graceServer struct {
	t        *testing.T
	s        *Server
	mux      http.Handler
	session  string
	relay    *echoRelay
	registry *browsercontrol.Registry
}

// inBubble runs do on a server whose clock only the test moves.
func inBubble(t *testing.T, do func(g *graceServer)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		relay, registry := &echoRelay{}, &browsercontrol.Registry{}
		s := NewServer(&scriptedRunner{}, &fakeConvStore{}, ServerConfig{})
		s.SetBrowserRelay(relay)
		s.SetBrowserControl(registry)
		defer func() {
			// A test that failed half way leaves a stream open, which would hide the others' failures.
			if t.Failed() {
				s.BeginShutdown()
				time.Sleep(browserStreamGrace)
			}
		}()
		do(&graceServer{t: t, s: s, mux: s.Mux(), session: "portal", relay: relay, registry: registry})
	})
}

// graceStream is one stream, open until drop is called.
type graceStream struct {
	mu sync.Mutex
	// limit is how long a write may take, and stuck a client that reads nothing any more.
	limit  time.Time
	stuck  bool
	header http.Header
	body   bytes.Buffer
	drop   context.CancelFunc
	over   chan struct{}
	viewer string
}

func (w *graceStream) Header() http.Header { return w.header }

func (w *graceStream) WriteHeader(int) {}

func (w *graceStream) SetWriteDeadline(limit time.Time) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.limit = limit
	return nil
}

func (w *graceStream) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stuck {
		if w.limit.IsZero() {
			w.limit = time.Now().Add(time.Hour)
		}
		time.Sleep(time.Until(w.limit))
		return 0, os.ErrDeadlineExceeded
	}
	return w.body.Write(p)
}

func (w *graceStream) standsStill() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stuck = true
}

func (w *graceStream) said() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var lines []string
	for line := range strings.SplitSeq(w.body.String(), "\n") {
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			lines = append(lines, data)
		}
	}
	return lines
}

func (g *graceServer) serve(ctx context.Context, w http.ResponseWriter, method, route, body string) {
	r := httptest.NewRequestWithContext(ctx, method, "/api/browser/sessions/"+g.session+"/"+route, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	g.mux.ServeHTTP(w, withPrincipal(r, "alice"))
}

// start asks for a stream and does not wait for it.
func (g *graceServer) start() *graceStream { return g.startAfter("") }

// startAfter is start as a view that opens again by itself asks: it names the viewer it was.
func (g *graceServer) startAfter(viewer string) *graceStream {
	ctx, drop := context.WithCancel(g.t.Context())
	stream := &graceStream{header: http.Header{}, drop: drop, over: make(chan struct{})}
	go func() {
		defer close(stream.over)
		g.serve(ctx, stream, http.MethodGet, "stream?after="+viewer, "")
	}()
	return stream
}

// open is a stream that begins by saying whether it holds the page, and its viewer's name.
func (g *graceServer) open(held bool) *graceStream {
	g.t.Helper()
	stream := g.start()
	synctest.Wait()
	var first struct {
		Type, Viewer string
		Held         *bool
	}
	lines := stream.said()
	if len(lines) == 0 || json.Unmarshal([]byte(lines[0]), &first) != nil || first.Type != "control" || first.Viewer == "" {
		g.t.Fatalf("the stream begins with %q, want who holds the page and the viewer's name", lines)
	}
	if first.Held == nil || *first.Held != held {
		g.t.Fatalf("the stream begins with %s, want held %t", lines[0], held)
	}
	stream.viewer = first.Viewer
	return stream
}

func (g *graceServer) post(viewer, route, body string) int {
	w := httptest.NewRecorder()
	g.serve(g.t.Context(), w, http.MethodPost, route+"?viewer="+viewer, body)
	synctest.Wait()
	return w.Code
}

func (g *graceServer) want(status int, viewer, route, body string) {
	g.t.Helper()
	if got := g.post(viewer, route, body); got != status {
		g.t.Fatalf("%s %s = %d, want %d", route, body, got, status)
	}
}

// inHand opens a view on a phone that has the page at its size and in control.
func (g *graceServer) inHand() *graceStream {
	g.t.Helper()
	stream := g.open(false)
	g.want(http.StatusNoContent, stream.viewer, "view", postPhone)
	g.want(http.StatusNoContent, stream.viewer, "control", `{"held":true}`)
	return stream
}

func (g *graceServer) leave(stream *graceStream) {
	g.t.Helper()
	g.want(http.StatusNoContent, stream.viewer, "view", `{"leave":true}`)
}

func (g *graceServer) held() bool { return g.registry.Held("alice", g.session) }

var phoneInHand = []string{touchFrameRate, viewPhone, heldByFinger}

// isOver checks that the i-th relay has ended and that these are all the lines it heard.
func (g *graceServer) isOver(i int, lines ...string) {
	g.t.Helper()
	synctest.Wait()
	if !g.relay.ended(i)() {
		g.t.Fatalf("relay %d is still running", i)
	}
	if got := g.relay.received(i); !slices.Equal(got, lines) {
		g.t.Fatalf("relay %d heard %q, want %q", i, got, lines)
	}
}

func withReset(lines []string) []string { return append(slices.Clone(lines), viewReset) }

func TestBrowserDroppedStreamKeepsThePageTwoMinutes(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		stream := g.inHand()
		stream.drop()
		time.Sleep(119 * time.Second)
		synctest.Wait()
		if !g.held() || g.relay.ended(0)() {
			g.t.Fatal("a stream that dropped lost the page before its two minutes")
		}
		if got := g.relay.received(0); !slices.Equal(got, phoneInHand) {
			g.t.Fatalf("the page was touched meanwhile: %q", got)
		}
		time.Sleep(time.Second)
		g.isOver(0, withReset(phoneInHand)...)
		if g.held() || !g.registry.Stale("alice", "portal") {
			g.t.Fatal("after two minutes the page must be Aura's, her references old")
		}
		<-stream.over
		g.want(http.StatusConflict, stream.viewer, "view", postPhone)
	})
}

func TestBrowserReturnFindsThePageAsItWas(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		first := g.inHand()
		first.drop()
		time.Sleep(time.Minute)
		second := g.open(true)
		if second.viewer == first.viewer {
			g.t.Fatal("two viewers with one name")
		}
		g.isOver(0, phoneInHand...)
		if !g.held() || g.registry.Stale("alice", "portal") {
			g.t.Fatal("the return lost the control on the way")
		}
		// The new relay hears of the hold and of the finger before anything is asked of it.
		if got := g.relay.received(1); !slices.Equal(got, []string{heldByFinger}) {
			g.t.Fatalf("the new relay heard %q, want the hold", got)
		}
		g.want(http.StatusNoContent, second.viewer, "input", keyEvent)

		// The first one's two minutes pass, and end nothing.
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		if !g.held() || g.relay.ended(1)() {
			g.t.Fatal("the old stream's end reached the new one")
		}
		// It drops again: two minutes more, from now.
		second.drop()
		time.Sleep(119 * time.Second)
		synctest.Wait()
		if !g.held() {
			g.t.Fatal("the second break is shorter than the first")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if g.held() || !g.relay.ended(1)() {
			g.t.Fatal("the page was never given back")
		}
		if got := g.relay.received(1); got[len(got)-1] != viewReset {
			g.t.Fatalf("the size it inherited was not undone: %q", got)
		}
	})
}

// A mouse holds the page with no word of a finger, and the new relay is told so too.
func TestBrowserReturnWithAMouseTellsTheHold(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		first := g.open(false)
		g.want(http.StatusNoContent, first.viewer, "control", `{"held":true}`)
		first.drop()
		second := g.open(true)
		if got := g.relay.received(1); !slices.Equal(got, []string{heldByMouse}) {
			g.t.Fatalf("the new relay heard %q, want the hold", got)
		}
		g.leave(second)
	})
}

func TestBrowserSecondWindowInheritsALiveHold(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		first := g.inHand()
		second := g.open(true)
		if got := first.said(); !strings.Contains(got[len(got)-1], "taken_over") {
			g.t.Fatalf("the first window's last word is %s", got[len(got)-1])
		}
		<-first.over
		g.isOver(0, phoneInHand...)
		g.leave(second)
	})
}

func TestBrowserLeaveGivesThePageBackAtOnce(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		began := time.Now()
		open := g.inHand()
		g.leave(open)
		g.isOver(0, withReset(phoneInHand)...)
		if g.held() || !g.registry.Stale("alice", "portal") {
			g.t.Fatal("the view left and the page is not Aura's")
		}
		<-open.over

		dropped := g.inHand()
		dropped.drop()
		synctest.Wait()
		g.leave(dropped)
		g.isOver(1, withReset(phoneInHand)...)
		if g.held() {
			g.t.Fatal("X on a view whose stream had dropped left the page held")
		}
		if waited := time.Since(began); waited != 0 {
			g.t.Fatalf("leaving took %v", waited)
		}
		g.want(http.StatusConflict, dropped.viewer, "view", `{"leave":true}`)
	})
}

// A leave is answered once its relay has ended, or the card would take a picture of the phone's page.
func TestBrowserLeaveIsAnsweredWhenTheRelayHasEnded(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		g.relay.endDelay = 300 * time.Millisecond
		stream := g.inHand()
		began := time.Now()
		g.leave(stream)
		if !g.relay.ended(0)() || time.Since(began) < g.relay.endDelay {
			g.t.Fatal("answered while the page could still have the phone's size")
		}
	})
}

// A view that only watches closes its stream before it says that it leaves, as a phone's does after
// "Riconsegna": by then its page is on its way back, and the answer still waits for it.
func TestBrowserLeaveOfAWatchingViewWaitsForThePageToo(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		g.relay.endDelay = 300 * time.Millisecond
		stream := g.open(false)
		g.want(http.StatusNoContent, stream.viewer, "view", postPhone)
		began := time.Now()
		stream.drop()
		synctest.Wait()
		g.leave(stream)
		if !g.relay.ended(0)() || time.Since(began) < g.relay.endDelay {
			g.t.Fatal("answered while the page could still have the phone's size")
		}
		<-stream.over
		g.want(http.StatusConflict, stream.viewer, "view", `{"leave":true}`)
		if n := len(g.s.browserViewers.ending); n != 0 {
			g.t.Fatalf("%d views that ended are still remembered", n)
		}
	})
}

func TestBrowserLatePostsOfAClosedViewTouchNothing(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		first := g.inHand()
		second := g.open(true)
		for _, viewer := range []string{first.viewer, "", "nobody"} {
			for _, post := range [][2]string{
				{"view", `{"leave":true}`}, {"view", `{"reset":true}`}, {"view", postPhone},
				{"control", `{"held":false}`}, {"control", `{"held":true}`}, {"back", `{}`}, {"input", keyEvent},
			} {
				g.want(http.StatusConflict, viewer, post[0], post[1])
			}
		}
		if got := g.relay.received(1); !slices.Equal(got, []string{heldByFinger}) || !g.held() || g.relay.ended(1)() {
			g.t.Fatalf("a closed view acted on the open one: held %t, %q", g.held(), got)
		}
		g.leave(second)
	})
}

// "Riconsegna" may arrive after the stream has dropped: nobody comes back for that page.
func TestBrowserHandedBackDuringTheGraceEndsIt(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		stream := g.inHand()
		stream.drop()
		synctest.Wait()
		g.want(http.StatusNoContent, stream.viewer, "control", `{"held":false}`)
		if g.held() || !g.relay.ended(0)() {
			g.t.Fatal("the page was handed back and its view goes on")
		}
		g.isOver(0, withReset(phoneInHand)...)
	})
}

func TestBrowserWatchingAloneHasNoGrace(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		stream := g.open(false)
		g.want(http.StatusNoContent, stream.viewer, "view", postPhone)
		stream.drop()
		g.isOver(0, touchFrameRate, viewPhone, viewReset)
	})
}

// Two tabs come back at once for the same page: one has it, with one relay.
func TestBrowserTwoStreamsRacingForTheGraceLeaveOneHolder(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		g.inHand().drop()
		synctest.Wait()
		streams := []*graceStream{g.start(), g.start()}
		synctest.Wait()
		running := 0
		for i := range 3 {
			if !g.relay.ended(i)() {
				running++
			}
		}
		if running != 1 || !g.held() {
			g.t.Fatalf("%d relays run and held is %t, want one that holds the page", running, g.held())
		}
		for _, stream := range streams {
			stream.drop()
		}
		time.Sleep(browserStreamGrace)
		synctest.Wait()
		if g.held() || !g.relay.ended(1)() || !g.relay.ended(2)() {
			g.t.Fatal("something is left running")
		}
	})
}

// Aura may close her browser while the person is away: there is nothing left to wait for.
func TestBrowserClosedDuringTheGraceEndsIt(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		stream := g.inHand()
		stream.drop()
		synctest.Wait()
		g.relay.handle(0).Kill()
		synctest.Wait()
		select {
		case <-stream.over:
		default:
			g.t.Fatal("the relay ended and its stream still waits")
		}
		if g.held() {
			g.t.Fatal("a browser that is gone is still held")
		}
	})
}

func TestBrowserShutdownEndsTheGrace(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		g.inHand().drop()
		synctest.Wait()
		g.s.BeginShutdown()
		g.isOver(0, withReset(phoneInHand)...)
		if g.held() {
			g.t.Fatal("the server stopped and the page is still held")
		}
	})
}

// The readings of the fields go on while nobody reads the stream, and the frames with them.
func TestBrowserGraceDrainsTheRelay(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		stream := g.inHand()
		stream.drop()
		synctest.Wait()
		written := make(chan struct{})
		go func() {
			defer close(written)
			for i := range 10 * browserLineBuffer {
				_, _ = fmt.Fprintf(g.relay.handle(0).out, "{\"type\":\"fields\",\"n\":%d}\n{\"type\":\"frame\"}\n", i)
			}
		}()
		synctest.Wait()
		select {
		case <-written:
		default:
			g.t.Fatal("the relay stands still with nobody watching")
		}
		g.leave(stream)
	})
}

// The phone comes back into sight after the person went on at the computer: nobody asked it to take
// the page, so it does not, and a press there still does.
func TestBrowserReturnByItselfDoesNotTakeThePageFromAnotherWindow(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		phone := g.inHand()
		phone.drop()
		synctest.Wait()
		computer := g.open(true)
		back := g.startAfter(phone.viewer)
		synctest.Wait()
		if got := back.said(); len(got) != 1 || !strings.Contains(got[0], "taken_over") {
			g.t.Fatalf("the phone was told %q, want taken_over alone", got)
		}
		<-back.over
		if g.relay.opened() != 2 || !g.held() || g.relay.ended(1)() {
			g.t.Fatal("the phone took the page from the computer")
		}
		g.want(http.StatusNoContent, computer.viewer, "input", keyEvent)
		pressed := g.open(true)
		g.leave(pressed)
	})
}

// Its own page, or one nobody has any more, is there for whoever comes back by itself.
func TestBrowserReturnByItselfFindsItsOwnPage(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		first := g.inHand()
		first.drop()
		synctest.Wait()
		second := g.startAfter(first.viewer)
		synctest.Wait()
		if got := second.said(); len(got) == 0 || !strings.Contains(got[0], `"held":true`) {
			g.t.Fatalf("its own page was refused: %q", got)
		}
		second.drop()
		time.Sleep(browserStreamGrace)
		synctest.Wait()
		third := g.startAfter(first.viewer)
		synctest.Wait()
		if got := third.said(); len(got) == 0 || !strings.Contains(got[0], `"held":false`) {
			g.t.Fatalf("a page nobody has was refused: %q", got)
		}
		third.drop()
	})
}

// A line that breaks twice: the first try is answered after the second, with nobody listening.
func TestBrowserStreamWhoseClientHasGoneTakesNothing(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		first := g.inHand()
		first.drop()
		synctest.Wait()
		g.relay.openDelay = 5 * time.Second
		lost := g.start()
		synctest.Wait()
		lost.drop()
		g.relay.openDelay = 0
		good := g.open(true)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if got := good.said(); strings.Contains(got[len(got)-1], "taken_over") || !g.held() {
			g.t.Fatalf("the abandoned stream took the page: %q", got)
		}
		<-lost.over
		if n := g.relay.opened(); n != 3 || !g.relay.ended(2)() {
			g.t.Fatalf("%d relays opened, want three with the abandoned one ended", n)
		}
		g.leave(good)
	})
}

// A moving page fills the line of a phone that reads no more: that stream has dropped too.
func TestBrowserStreamNobodyReadsHasDropped(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		stream := g.inHand()
		stream.standsStill()
		g.want(http.StatusNoContent, stream.viewer, "control", `{"held":true}`) // which the relay echoes
		time.Sleep(browserStreamGrace + time.Minute)
		g.isOver(0, append(slices.Clone(phoneInHand), heldByFinger, viewReset)...)
		if g.held() {
			g.t.Fatal("a page nobody reads is still held")
		}
	})
}

// ownedSignIn is a private sign-in whose session is everybody's.
type ownedSignIn struct{ ChatGPTBrowserLogin }

func (ownedSignIn) Owns(context.Context, string, string) bool { return true }

// Aura never drives the private sign-in, so there is nobody to keep its page from, and its flow
// ends with its window.
func TestPrivateBrowserHasNoGrace(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		g.session = "chatgpt-0123456789abcdef01234567"
		g.s.chatGPTBrowser = ownedSignIn{}
		stream := g.inHand()
		stream.drop()
		g.isOver(0, withReset(phoneInHand)...)
		if g.held() {
			g.t.Fatal("a sign-in whose window closed is still held")
		}
	})
}
