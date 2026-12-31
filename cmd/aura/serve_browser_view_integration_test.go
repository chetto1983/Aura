//go:build docker_integration

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/browsercontrol"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

// The page's size and a finger on it, on the real image and through the server's own routes.

// touchPage is taller than any view and notes what a finger did to it.
const touchPage = `data:text/html,<body style='margin:0;height:4000px'><script>
window.touches=[]; window.moves=0;
for (const type of ['touchstart','touchend','touchcancel']) addEventListener(type, () => touches.push(type), {passive:true});
addEventListener('touchmove', () => { moves += 1; }, {passive:true});
</script>`

// phoneView is a person's view of a page, open in a box of its own.
type phoneView struct {
	t      *testing.T
	ctx    context.Context
	router *usersandbox.SandboxRouter
	box    usersandbox.BoxHandle
	url    string
	stream io.Closer
	frames <-chan viewFrame
	// said is every line of the stream but its frames.
	said *saidLines
}

type saidLines struct {
	mu    sync.Mutex
	lines []string
}

func (s *saidLines) add(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines = append(s.lines, line)
}

func (s *saidLines) all() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.lines)
}

func openPhoneView(t *testing.T, openFlags, page string) *phoneView {
	t.Helper()
	ctx, router, h := liveBox(t)
	v := &phoneView{t: t, ctx: ctx, router: router, box: h, said: &saidLines{}}
	v.run(openFlags + ` open "` + page + `"`)

	server := agui.NewServer(nil, nil, agui.ServerConfig{})
	server.SetBrowserRelay(sandboxBrowserRelay{router: router})
	server.SetBrowserControl(&browsercontrol.Registry{})
	mux := server.Mux()
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r.WithContext(identityctx.WithIdentityID(r.Context(), h.IdentityID)))
	}))
	t.Cleanup(web.Close)
	v.url = web.URL + "/api/browser/sessions/phone/"
	stream, err := http.Get(v.url + "stream")
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	// Before web.Close, which waits for every open request.
	t.Cleanup(func() { _ = stream.Body.Close() })
	v.stream, v.frames = stream.Body, readFrames(stream.Body, v.said)
	v.next("the page", func(viewFrame) bool { return true })
	return v
}

// run is one agent-browser command on the session, as the agent's own calls are.
func (v *phoneView) run(args string) string {
	v.t.Helper()
	res, err := v.router.Exec(v.ctx, v.box, usersandbox.ExecRequest{Command: "agent-browser --session phone " + args})
	if err != nil || res.ExitCode != 0 {
		v.t.Fatalf("agent-browser %s: err=%v code=%d out=%s err=%s", args, err, res.ExitCode, res.Stdout, res.Stderr)
	}
	return strings.TrimSpace(string(res.Stdout))
}

func (v *phoneView) becomes(js, want string) {
	v.t.Helper()
	got := ""
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if got = v.run(`eval "` + js + `"`); got == want {
			return
		}
	}
	v.t.Fatalf("%s = %s, want %s", js, got, want)
}

func (v *phoneView) post(route, body string) {
	v.t.Helper()
	resp, err := http.Post(v.url+route, "application/json", strings.NewReader(body))
	if err != nil {
		v.t.Fatalf("post %s: %v", route, err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		v.t.Fatalf("post %s %s = %d", route, body, resp.StatusCode)
	}
}

// leave closes the view and returns once its stream has ended.
func (v *phoneView) leave() {
	_ = v.stream.Close()
	for range v.frames {
	}
}

const (
	phoneSize = `{"width":360,"height":676,"touch":true}`
	pageSize  = "[innerWidth, innerHeight].join()"
)

// A phone's view: the page takes the phone's width and streams at twice its pixels, a finger
// scrolls it, and once the stream has ended the page has its own size and no finger on it.
func TestBrowserViewFitsThePageOnTheRealImage(t *testing.T) {
	v := openPhoneView(t, "", touchPage)
	v.post("view", phoneSize)
	if frame := v.next("a 360-wide page", func(f viewFrame) bool { return f.width == 360 }); frame.pixels < 700 {
		t.Fatalf("a 360-wide page streams a picture %d wide, want at least 700", frame.pixels)
	}
	v.becomes(pageSize, `"360,676"`)

	v.post("control", `{"held":true}`)
	touch := func(kind, points string, took int) {
		t.Helper()
		v.post("input", fmt.Sprintf(`{"type":"input_touch","eventType":%q,"touchPoints":%s,"took":%d}`, kind, points, took))
	}
	at := func(y int) string { return fmt.Sprintf(`[{"x":180,"y":%d,"id":0}]`, y) }
	touch("touchStart", at(600), 0)
	// What is not a point is dropped, and the view goes on.
	touch("touchMove", `[null]`, 10)
	touch("touchMove", `[{"x":"180","y":500}]`, 10)
	touch("touchMove", `7`, 10)
	touch("touchMove", at(200), 200)
	touch("touchEnd", `[]`, 0)
	v.becomes("scrollY > 200", "true")
	v.becomes("touches.join()", `"touchstart,touchend"`)
	// The one move of a slow network is the finger's path at its own pace, not a jump.
	v.becomes("moves > 3", "true")

	touch("touchStart", at(300), 0)
	v.leave()
	v.becomes(pageSize, `"1280,577"`)
	v.becomes("touches.join()", `"touchstart,touchend,touchstart,touchcancel"`)
}

// agent-browser runs one command at a time. A view opened and closed while Aura's own is running
// has its size and its reset wait behind it, and the page still ends at its own size.
func TestBrowserViewResetOutlivesABusyBrowser(t *testing.T) {
	v := openPhoneView(t, "", touchPage)
	waited := make(chan struct{})
	go func() {
		defer close(waited)
		_, _ = v.router.Exec(v.ctx, v.box, usersandbox.ExecRequest{Command: "agent-browser --session phone wait 6000"})
	}()
	time.Sleep(500 * time.Millisecond)
	v.post("view", phoneSize)
	time.Sleep(time.Second)
	v.leave()
	select {
	case <-waited:
		t.Fatal("the browser was not busy while the view was open")
	default:
	}
	<-waited
	time.Sleep(time.Second)
	if size := v.run(`eval "` + pageSize + `"`); size != `"1280,577"` {
		t.Fatalf("the page is %s with nobody watching, want its own size", size)
	}
}

// With a window, Chrome is at least 500 wide: a narrower page has its frames taken at 500, the
// page at their left. The cockpit cuts them there (web/src/browserLive/liveInput.ts), by the page
// width that the stream says again at each resize.
func TestBrowserViewOfAWindowIsWiderThanThePage(t *testing.T) {
	v := openPhoneView(t, "--headed", touchPage)
	v.post("view", phoneSize)
	frame := v.next("a window around a 360-wide page", func(f viewFrame) bool { return f.width == 500 && f.pixels == 1000 })
	if frame.page != 360 {
		t.Fatalf("the stream says the page is %d wide, want 360", frame.page)
	}
	v.becomes(pageSize, `"360,676"`)
	v.post("view", `{"width":640,"height":676}`)
	if frame := v.next("a page wider than the least window", func(f viewFrame) bool { return f.width == 640 }); frame.page != 640 {
		t.Fatalf("the stream says the page is %d wide, want 640", frame.page)
	}
	v.leave()
	v.becomes(pageSize, `"1280,577"`)
}

// viewFrame is one frame of a view: the width it was taken at in CSS pixels, the picture's in its
// own, and the page's, as the stream's last status gave it.
type viewFrame struct{ width, pixels, page int }

// readFrames reads the frames of a view's stream until it ends, keeping the newest, and every other
// line in said.
func readFrames(stream io.Reader, said *saidLines) <-chan viewFrame {
	frames := make(chan viewFrame, 1)
	go func() {
		defer close(frames)
		page := 0
		sc := bufio.NewScanner(stream)
		sc.Buffer(make([]byte, 1<<20), 8<<20)
		for sc.Scan() {
			var msg struct {
				Type          string
				Data          []byte
				ViewportWidth int
				Metadata      struct{ DeviceWidth float64 }
			}
			data, ok := strings.CutPrefix(sc.Text(), "data: ")
			if !ok || json.Unmarshal([]byte(data), &msg) != nil {
				continue
			}
			if msg.Type == "status" {
				page = msg.ViewportWidth
			}
			if msg.Type != "frame" {
				said.add(data)
				continue
			}
			picture, err := jpeg.DecodeConfig(bytes.NewReader(msg.Data))
			if err != nil {
				continue
			}
			select {
			case <-frames:
			default:
			}
			frames <- viewFrame{width: int(msg.Metadata.DeviceWidth), pixels: picture.Width, page: page}
		}
	}()
	return frames
}

// next waits for a frame that is what the test wants.
func (v *phoneView) next(what string, wanted func(viewFrame) bool) viewFrame {
	v.t.Helper()
	deadline := time.After(20 * time.Second)
	last := viewFrame{}
	for {
		select {
		case frame, ok := <-v.frames:
			if !ok {
				v.t.Fatal("the stream ended")
			}
			if last = frame; wanted(frame) {
				return frame
			}
		case <-deadline:
			v.t.Fatalf("no frame of %s within 20s, the last is %+v", what, last)
		}
	}
}
