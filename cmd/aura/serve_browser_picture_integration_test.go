//go:build docker_integration

package main

import (
	"bytes"
	"errors"
	"image/jpeg"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

// The card's picture on the real image: one frame beside an open view, none once the browser is
// closed, and no box started for it.
func TestBrowserPictureOnTheRealImage(t *testing.T) {
	v := openPhoneView(t, touchPage)
	relay := sandboxBrowserRelay{router: v.router}
	v.post("view", phoneSize)
	v.next("a 360-wide page", func(f viewFrame) bool { return f.width == 360 })

	started := time.Now()
	picture, err := relay.Picture(v.ctx, "phone")
	if err != nil {
		t.Fatalf("picture: %v", err)
	}
	took := time.Since(started)
	config, err := jpeg.DecodeConfig(bytes.NewReader(picture))
	if err != nil {
		t.Fatalf("decode the picture: %v", err)
	}
	t.Logf("picture %dx%d, %d bytes, in %s", config.Width, config.Height, len(picture), took)
	// The view is still the session's, at its size.
	v.run(`eval "document.body.style.background='red'"`)
	v.next("a frame after the picture", func(f viewFrame) bool { return f.width == 360 })
	wantColour(t, v, "red")

	if _, err := relay.Picture(v.ctx, "never-opened"); !errors.Is(err, agui.ErrNoBrowser) {
		t.Fatalf("picture of a session never opened = %v, want ErrNoBrowser", err)
	}
	v.run("close")
	if _, err := relay.Picture(v.ctx, "phone"); !errors.Is(err, agui.ErrNoBrowser) {
		t.Fatalf("picture of a closed browser = %v, want ErrNoBrowser", err)
	}
	if _, err := v.router.SuspendIdle(v.ctx, time.Now().Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := v.router.Destroy(v.ctx, v.box.IdentityID); err != nil {
		t.Fatal(err)
	}
	if _, err := relay.Picture(v.ctx, "phone"); !errors.Is(err, agui.ErrNoBrowser) {
		t.Fatalf("picture with no box = %v, want ErrNoBrowser", err)
	}
	if state, err := v.router.BoxState(v.ctx, usersandbox.Browser); err != nil || state != usersandbox.BoxStopped {
		t.Fatalf("the box is %q (%v) after a picture, want none started", state, err)
	}
}

// The card's usual request: no view is open, so the picture's client is the stream's only one. The
// stream first hands such a client the last frame it ever had, so the picture is checked by what
// it shows. A page that never stops painting sends its next frame while one is being printed.
func TestBrowserPictureWithNoViewOpenOnTheRealImage(t *testing.T) {
	ctx, router, h := liveBox(t)
	v := &phoneView{t: t, ctx: ctx, router: router, box: h}
	for _, colour := range []string{"red", "lime", "blue"} {
		v.run(`open "data:text/html,<body style='background:` + colour + `'>"`)
		wantColour(t, v, colour)
	}
	v.run(`open "data:text/html,<body style='margin:0'><canvas id=c width=1280 height=577></canvas><script>` +
		`const x=c.getContext('2d'),d=x.createImageData(1280,577);` +
		`(function paint(){for(let i=0;i<d.data.length;i++)d.data[i]=Math.random()*256;x.putImageData(d,0,0);requestAnimationFrame(paint)})()</script>"`)
	for range 5 {
		if _, err := (sandboxBrowserRelay{router: router}).Picture(ctx, "phone"); err != nil {
			t.Fatalf("picture of a page that never stops painting: %v", err)
		}
	}
}

// wantColour takes a picture and reads the colour in its middle.
func wantColour(t *testing.T, v *phoneView, colour string) {
	t.Helper()
	started := time.Now()
	picture, err := sandboxBrowserRelay{router: v.router}.Picture(v.ctx, "phone")
	if err != nil {
		t.Fatalf("picture of the %s page: %v", colour, err)
	}
	took := time.Since(started)
	image, err := jpeg.Decode(bytes.NewReader(picture))
	if err != nil {
		t.Fatalf("decode the picture: %v", err)
	}
	r, g, b, _ := image.At(image.Bounds().Dx()/2, image.Bounds().Dy()/2).RGBA()
	got := map[[3]bool]string{{true, false, false}: "red", {false, true, false}: "lime", {false, false, true}: "blue"}[[3]bool{r > 0x8000, g > 0x8000, b > 0x8000}]
	if got != colour {
		t.Fatalf("the picture of the %s page shows %q (%#x %#x %#x)", colour, got, r, g, b)
	}
	t.Logf("%s page: %d bytes in %s", colour, len(picture), took)
}
