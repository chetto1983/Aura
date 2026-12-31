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
	viewer string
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

func openPhoneView(t *testing.T, page string) *phoneView {
	t.Helper()
	ctx, router, h := liveBox(t)
	v := &phoneView{t: t, ctx: ctx, router: router, box: h, said: &saidLines{}}
	v.run(`open "` + page + `"`)

	server := agui.NewServer(nil, nil, agui.ServerConfig{})
	server.SetBrowserRelay(sandboxBrowserRelay{router: router})
	server.SetBrowserControl(&browsercontrol.Registry{})
	mux := server.Mux()
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r.WithContext(identityctx.WithIdentityID(r.Context(), h.IdentityID)))
	}))
	t.Cleanup(web.Close)
	// Before web.Close, which waits for the streams: one that dropped may still keep its page.
	t.Cleanup(server.BeginShutdown)
	v.url = web.URL + "/api/browser/sessions/phone/"
	v.show()
	return v
}

// show opens the view's stream, the first time or after it dropped, and waits for the page. It
// returns whether the view has the page in hand from the start.
func (v *phoneView) show() (held bool) {
	v.t.Helper()
	stream, err := http.Get(v.url + "stream")
	if err != nil {
		v.t.Fatalf("open stream: %v", err)
	}
	v.t.Cleanup(func() { _ = stream.Body.Close() })
	body := bufio.NewReader(stream.Body)
	line, _ := body.ReadString('\n')
	var first struct {
		Viewer string
		Held   bool
	}
	if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &first) != nil || first.Viewer == "" {
		v.t.Fatalf("the stream begins with %q, want its viewer's name", line)
	}
	v.viewer, v.stream, v.frames = first.Viewer, stream.Body, readFrames(body, v.said)
	v.next("the page", func(viewFrame) bool { return true })
	return first.Held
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
	resp, err := http.Post(v.url+route+"?viewer="+v.viewer, "application/json", strings.NewReader(body))
	if err != nil {
		v.t.Fatalf("post %s: %v", route, err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		v.t.Fatalf("post %s %s = %d", route, body, resp.StatusCode)
	}
}

// leave closes the view as X does and returns once its stream has ended.
func (v *phoneView) leave() {
	v.t.Helper()
	v.post("view", `{"leave":true}`)
	v.drop()
}

// drop cuts the view's stream, as a phone that goes to another app does.
func (v *phoneView) drop() {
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
	v := openPhoneView(t, touchPage)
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
	// At once: the card asks for its picture as soon as the leave is answered.
	if size := v.run(`eval "` + pageSize + `"`); size != `"1280,577"` {
		t.Fatalf("the page is %s when the leave is answered, want its own size", size)
	}
	v.becomes("touches.join()", `"touchstart,touchend,touchstart,touchcancel"`)
}

// agent-browser runs one command at a time. A view opened and closed while Aura's own is running
// has its size and its reset wait behind it, and the page still ends at its own size.
func TestBrowserViewResetOutlivesABusyBrowser(t *testing.T) {
	v := openPhoneView(t, touchPage)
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

// A finger's moves that waited in the cockpit come in one post with its start and its end. They are
// still a finger's: the page scrolls while they last, and goes on by itself once the finger lifts.
func TestBrowserViewKeepsTheMomentumOfABatch(t *testing.T) {
	v := openPhoneView(t, touchPage)
	v.post("view", phoneSize)
	v.becomes(pageSize, `"360,676"`)
	v.post("control", `{"held":true}`)
	v.post("input", `{"events":[
		{"type":"input_touch","eventType":"touchStart","touchPoints":[{"x":180,"y":600,"id":0}],"took":0},
		{"type":"input_touch","eventType":"touchMove","touchPoints":[{"x":180,"y":250,"id":0}],"took":200},
		{"type":"input_touch","eventType":"touchEnd","touchPoints":[],"took":0}]}`)
	v.becomes("touches.join()", `"touchstart,touchend"`)
	v.becomes("moves > 3", "true")
	// The finger went 350 pixels up.
	v.becomes("scrollY > 420", "true")
	v.leave()
}

const twoPages = `data:text/html,<title>one</title><body style='margin:0'><input id=q style='position:absolute;left:20px;top:20px;width:300px;height:40px'>`

// A person goes to another app in the middle of a page: the stream is cut, and the page is as they
// left it when they come back, still in their hands. Then they go back a page, and close the view.
func TestBrowserViewKeepsThePageThroughABreak(t *testing.T) {
	v := openPhoneView(t, twoPages)
	v.goTo(twoPages + "two")
	v.post("view", phoneSize)
	v.post("control", `{"held":true}`)
	v.becomes(pageSize, `"360,676"`)
	v.tap(100, 40)
	v.waitFocus("text")
	v.typeText("a", "b")
	v.becomes("q.value", `"ab"`)
	v.run(`eval "window.sizes = 0; addEventListener('resize', () => { sizes += 1 })"`)

	v.drop()
	time.Sleep(6 * time.Second)
	v.becomes(pageSize, `"360,676"`)
	if held := v.show(); !held {
		t.Fatal("the person came back and the page is not in their hands")
	}
	// The new relay reads the fields without being told of the finger again.
	v.waitFocus("text")
	v.typeText("c")
	v.becomes("[q.value, sizes].join()", `"abc,0"`)

	v.post("back", `{}`)
	v.becomes("document.body.textContent.includes('two')", "false")
	v.leave()
	if size := v.run(`eval "` + pageSize + `"`); size != `"1280,577"` {
		t.Fatalf("the page is %s when the leave is answered, want its own size", size)
	}
}

// viewFrame is one frame of a view: the width it was taken at in CSS pixels, and the picture's in its
// own.
type viewFrame struct{ width, pixels int }

// readFrames reads the frames of a view's stream until it ends, keeping the newest, and every other
// line in said.
func readFrames(stream io.Reader, said *saidLines) <-chan viewFrame {
	frames := make(chan viewFrame, 1)
	go func() {
		defer close(frames)
		sc := bufio.NewScanner(stream)
		sc.Buffer(make([]byte, 1<<20), 8<<20)
		for sc.Scan() {
			var msg struct {
				Type     string
				Data     []byte
				Metadata struct{ DeviceWidth float64 }
			}
			data, ok := strings.CutPrefix(sc.Text(), "data: ")
			if !ok || json.Unmarshal([]byte(data), &msg) != nil {
				continue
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
			frames <- viewFrame{width: int(msg.Metadata.DeviceWidth), pixels: picture.Width}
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
