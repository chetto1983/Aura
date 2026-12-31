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
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/browsercontrol"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
	"github.com/chetto1983/aura/internal/testenv"
)

// TestBrowserRelayDrivesTheBoxBrowser is the live-view chain end to end on the real image
// (prd.md §12): the relay adapter opens browser-relay.mjs over a stdin-capable exec in the
// identity's box, frames come back out, and a click plus typed text sent the way the cockpit
// sends them land in the page. The field's value is then read with agent-browser itself.
func TestBrowserRelayDrivesTheBoxBrowser(t *testing.T) {
	ctx, router, h := liveBox(t)
	run := func(cmd string) string {
		t.Helper()
		res, err := router.Exec(ctx, h, usersandbox.ExecRequest{Command: cmd})
		if err != nil || res.ExitCode != 0 {
			t.Fatalf("exec %q: err=%v code=%d out=%s err=%s", cmd, err, res.ExitCode, res.Stdout, res.Stderr)
		}
		return string(res.Stdout)
	}
	run(`agent-browser --session live open "data:text/html,<input id=u autofocus style='position:absolute;left:0;top:0;width:400px;height:40px'>"`)
	// Admission finds this real Chrome in the box: with one slot, another identity is refused.
	other := identityctx.WithIdentityID(ctx, egressITIdentity(t))
	if err := router.AdmitBrowser(other); err == nil || !strings.Contains(err.Error(), "browser capacity") {
		t.Fatalf("a second identity was admitted beside an open Chrome: %v", err)
	}

	view := openLiveView(t, ctx, router, "live")
	view.click(100, 20)
	for _, ch := range "hi.1" {
		s := string(ch)
		view.send(map[string]any{"type": "input_keyboard", "eventType": "keyDown", "key": s, "text": s})
		view.send(map[string]any{"type": "input_keyboard", "eventType": "keyUp", "key": s})
	}
	// A non-input command must be dropped by the relay itself, not only by the HTTP layer.
	view.send(map[string]any{"type": "navigate", "url": "about:blank"})

	deadline := time.Now().Add(10 * time.Second)
	value := ""
	for time.Now().Before(deadline) {
		value = strings.TrimSpace(run(`agent-browser --session live eval "document.getElementById('u')?.value ?? 'NAVIGATED'"`))
		if value == `"hi.1"` {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if value != `"hi.1"` {
		t.Fatalf("field value = %s, want \"hi.1\" typed through the relay (and no navigation)", value)
	}

	view.close()
	if n, err := router.SuspendIdle(ctx, time.Now().Add(24*time.Hour)); err != nil || n != 0 {
		t.Fatalf("the idle sweep stopped the browser box: %d, %v", n, err)
	}

	// The agent closing its browser under a live view reads as closed, not as never reached.
	watching := openLiveView(t, ctx, router, "live")
	run(`agent-browser --session live close`)
	if reason := watching.endReason(); reason != "stream_closed" {
		t.Fatalf("relay end after the agent closed the browser = %q, want stream_closed", reason)
	}

	// Once the Chrome is closed its slot frees, with the box still running.
	admitted := router.AdmitBrowser(other)
	for deadline := time.Now().Add(10 * time.Second); admitted != nil && time.Now().Before(deadline); {
		time.Sleep(200 * time.Millisecond)
		admitted = router.AdmitBrowser(other)
	}
	if admitted != nil {
		t.Fatalf("the slot did not free when the Chrome closed: %v", admitted)
	}
}

// touchPage is taller than any view and notes what a finger did to it.
const touchPage = `data:text/html,<body style='margin:0;height:4000px'><script>
window.touches=[]; window.moves=0;
for (const type of ['touchstart','touchend','touchcancel']) addEventListener(type, () => touches.push(type), {passive:true});
addEventListener('touchmove', () => { moves += 1; }, {passive:true});
</script>`

// TestBrowserViewFitsThePageOnTheRealImage is a phone's view on the real image, through the
// server's own routes: the page takes the phone's width and streams at twice its pixels, a finger
// scrolls it, and once the stream has ended the page has its own size and no finger on it.
func TestBrowserViewFitsThePageOnTheRealImage(t *testing.T) {
	ctx, router, h := liveBox(t)
	eval := func(js string) string {
		t.Helper()
		res, err := router.Exec(ctx, h, usersandbox.ExecRequest{Command: `agent-browser --session phone eval "` + js + `"`})
		if err != nil || res.ExitCode != 0 {
			t.Fatalf("eval %q: err=%v code=%d err=%s", js, err, res.ExitCode, res.Stderr)
		}
		return strings.TrimSpace(string(res.Stdout))
	}
	becomes := func(js, want string) {
		t.Helper()
		got := ""
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if got = eval(js); got == want {
				return
			}
		}
		t.Fatalf("%s = %s, want %s", js, got, want)
	}
	if res, err := router.Exec(ctx, h, usersandbox.ExecRequest{Command: `agent-browser --session phone open "` + touchPage + `"`}); err != nil || res.ExitCode != 0 {
		t.Fatalf("open: err=%v out=%s err=%s", err, res.Stdout, res.Stderr)
	}

	server := agui.NewServer(nil, nil, agui.ServerConfig{})
	server.SetBrowserRelay(sandboxBrowserRelay{router: router})
	server.SetBrowserControl(&browsercontrol.Registry{})
	mux := server.Mux()
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r.WithContext(identityctx.WithIdentityID(r.Context(), h.IdentityID)))
	}))
	defer web.Close()
	post := func(route, body string) {
		t.Helper()
		resp, err := http.Post(web.URL+"/api/browser/sessions/phone/"+route, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatalf("post %s: %v", route, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("post %s %s = %d", route, body, resp.StatusCode)
		}
	}
	stream, err := http.Get(web.URL + "/api/browser/sessions/phone/stream")
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	// Before web.Close, which waits for every open request.
	defer func() { _ = stream.Body.Close() }()
	frames := readFrames(stream.Body)
	nextFrame(t, frames, 0)

	post("view", `{"width":360,"height":676,"touch":true}`)
	if frame := nextFrame(t, frames, 360); frame.pixels < 700 {
		t.Fatalf("a 360-wide page streams a picture %d wide, want at least 700", frame.pixels)
	}
	becomes("[innerWidth, innerHeight].join()", `"360,676"`)

	post("control", `{"held":true}`)
	touch := func(kind string, y, at int) {
		t.Helper()
		points := "[]"
		if y > 0 {
			points = fmt.Sprintf(`[{"x":180,"y":%d,"id":0}]`, y)
		}
		post("input", fmt.Sprintf(`{"type":"input_touch","eventType":%q,"touchPoints":%s,"at":%d}`, kind, points, at))
	}
	touch("touchStart", 600, 1000)
	touch("touchMove", 200, 1200)
	touch("touchEnd", 0, 1200)
	becomes("scrollY > 200", "true")
	becomes("touches.join()", `"touchstart,touchend"`)
	// The one move of a slow network is the finger's path at its own pace, not a jump.
	becomes("moves > 3", "true")

	touch("touchStart", 300, 3000)
	_ = stream.Body.Close()
	for range frames {
	}
	becomes("[innerWidth, innerHeight].join()", `"1280,577"`)
	becomes("touches.join()", `"touchstart,touchend,touchstart,touchcancel"`)
}

// viewFrame is one frame of a view: the page's width in CSS pixels and the picture's in its own.
type viewFrame struct{ page, pixels int }

// readFrames reads the frames of a view's stream until it ends, keeping the newest.
func readFrames(stream io.Reader) <-chan viewFrame {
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
			if !ok || json.Unmarshal([]byte(data), &msg) != nil || msg.Type != "frame" {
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
			frames <- viewFrame{page: int(msg.Metadata.DeviceWidth), pixels: picture.Width}
		}
	}()
	return frames
}

// nextFrame waits for a frame of a page of that width, or for any with a width of 0.
func nextFrame(t *testing.T, frames <-chan viewFrame, page int) viewFrame {
	t.Helper()
	deadline := time.After(20 * time.Second)
	last := viewFrame{}
	for {
		select {
		case frame, ok := <-frames:
			if !ok {
				t.Fatal("the stream ended")
			}
			if last = frame; page == 0 || frame.page == page {
				return frame
			}
		case <-deadline:
			t.Fatalf("no frame of a page %d wide within 20s, the last is %+v", page, last)
		}
	}
}

// liveBox routes the box of a fresh identity from the real image and stops it after the test.
func liveBox(t *testing.T) (context.Context, *usersandbox.SandboxRouter, usersandbox.BoxHandle) {
	t.Helper()
	testenv.Dockerd(t)
	image := strings.TrimSpace(os.Getenv("AURA_SANDBOX_IMAGE"))
	if image == "" {
		image = "aura-sandbox:latest"
	}
	cfg := &config.Config{
		Profile:       config.ProfileSingleUserHardened,
		AuthulaSecret: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Sandbox:       config.SandboxConfig{Image: image, CPULimit: 1, MemoryLimit: 1 << 30, PidsLimit: 256, IdleTTLSec: 1, BrowserMaxActive: 1},
	}
	router := buildSandboxRouter(cfg, nil)
	ctx := identityctx.WithIdentityID(context.Background(), egressITIdentity(t))
	h, err := router.RouteBrowser(ctx)
	if err != nil {
		t.Fatalf("route: %v", err)
	}
	t.Cleanup(func() {
		if err := router.Destroy(context.Background(), h.IdentityID); err != nil {
			t.Error(err)
		}
	})
	return ctx, router, h
}

// liveView is the cockpit's side of the relay: viewer input in, stream messages out.
type liveView struct {
	t      *testing.T
	handle agui.BrowserRelayHandle
	input  *io.PipeWriter
	output *io.PipeWriter
	frames chan string
}

// openLiveView opens the relay the way the cockpit does and returns once a frame has arrived.
func openLiveView(t *testing.T, ctx context.Context, router *usersandbox.SandboxRouter, session string) *liveView {
	t.Helper()
	pr, pw := io.Pipe()
	outR, outW := io.Pipe()
	handle, err := sandboxBrowserRelay{router: router}.Open(ctx, session, pr, outW)
	if err != nil {
		t.Fatalf("open relay: %v", err)
	}
	v := &liveView{t: t, handle: handle, input: pw, output: outW, frames: make(chan string, 64)}
	go func() {
		defer close(v.frames)
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 1<<20), 8<<20)
		for sc.Scan() {
			var msg struct{ Type, Reason string }
			if json.Unmarshal(sc.Bytes(), &msg) == nil {
				v.frames <- strings.TrimSuffix(msg.Type+":"+msg.Reason, ":")
			}
		}
	}()
	deadline := time.After(20 * time.Second)
	for {
		select {
		case got, ok := <-v.frames:
			if !ok {
				t.Fatal("relay stream ended before a frame")
			}
			if got == "frame" {
				return v
			}
			if strings.HasPrefix(got, "relay_error") {
				t.Fatalf("relay reported an error: %s", got)
			}
		case <-deadline:
			t.Fatal("no frame from the relay within 20s")
		}
	}
}

func (v *liveView) send(msg map[string]any) {
	v.t.Helper()
	b, _ := json.Marshal(msg)
	if _, err := v.input.Write(append(b, '\n')); err != nil {
		v.t.Fatalf("write input: %v", err)
	}
}

func (v *liveView) click(x, y int) {
	v.t.Helper()
	for _, ev := range []string{"mousePressed", "mouseReleased"} {
		v.send(map[string]any{"type": "input_mouse", "eventType": ev, "x": x, "y": y, "button": "left", "clickCount": 1})
	}
}

// endReason waits for the relay to end on its own and returns the reason it gave.
func (v *liveView) endReason() string {
	v.t.Helper()
	deadline := time.After(20 * time.Second)
	for {
		select {
		case got, ok := <-v.frames:
			if !ok {
				v.t.Fatal("relay stream ended without a reason")
			}
			if reason, found := strings.CutPrefix(got, "relay_error:"); found {
				_ = v.input.Close()
				_, _ = v.handle.Wait()
				_ = v.output.Close()
				for range v.frames {
				}
				return reason
			}
		case <-deadline:
			v.t.Fatal("the relay did not end within 20s")
		}
	}
}

// close ends viewer input and requires the relay to exit cleanly on that EOF.
func (v *liveView) close() {
	v.t.Helper()
	_ = v.input.Close()
	if code, err := v.handle.Wait(); err != nil || code != 0 {
		v.t.Fatalf("relay exit: code=%d err=%v, want a clean exit on input EOF", code, err)
	}
	_ = v.output.Close()
	for range v.frames {
	}
}
