package agui

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

func typed(text string) string {
	return fmt.Sprintf(`{"type":"input_keyboard","eventType":"keyDown","key":%q,"text":%q}`, text, text)
}

// What waited in the cockpit comes in one post, and reaches the page in the order it was done.
func TestBrowserInputTakesManyEventsInOrder(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		stream := g.inHand()
		events := make([]string, browserInputMaxEvents)
		want := slices.Clone(phoneInHand)
		for i := range events {
			key := fmt.Sprintf("tasto-%d", i)
			// As long as a key of a phone's keyboard is.
			events[i] = fmt.Sprintf(`{"type":"input_keyboard","eventType":"keyDown","key":%q,"code":"","windowsVirtualKeyCode":0,"modifiers":0,"text":%q}`, key, key)
			want = append(want, fmt.Sprintf(`{"code":"","eventType":"keyDown","key":%q,"modifiers":0,"text":%q,"type":"input_keyboard","windowsVirtualKeyCode":0}`, key, key))
		}
		g.want(http.StatusNoContent, stream.viewer, "input", `{"events":[`+strings.Join(events, ",")+`]}`)
		if got := g.relay.received(0); !slices.Equal(got, want) {
			g.t.Fatalf("the relay heard %d lines, want the %d in order", len(got), len(want))
		}
		g.leave(stream)
	})
}

func TestBrowserInputRefusesABatchWhole(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		stream := g.inHand()
		many := strings.TrimSuffix(strings.Repeat(typed("a")+",", browserInputMaxEvents+1), ",")
		for name, body := range map[string]string{
			"none":                 `{"events":[]}`,
			"too many":             `{"events":[` + many + `]}`,
			"not a list":           `{"events":` + typed("a") + `}`,
			"null":                 `{"events":null}`,
			"a command among keys": `{"events":[` + typed("a") + `,{"type":"navigate","url":"https://evil.test"},` + typed("b") + `]}`,
			"the server's own":     `{"events":[` + typed("a") + `,` + viewPhone + `]}`,
			"a line of its own":    `{"events":[` + typed("a") + `,"` + `input_keyboard` + `"]}`,
			"a batch in a batch":   `{"events":[` + typed("a") + `,{"events":[` + typed("b") + `]}]}`,
			"cut short":            `{"events":[` + typed("a"),
		} {
			if got := g.post(stream.viewer, "input", body); got != http.StatusBadRequest {
				g.t.Errorf("%s = %d, want 400", name, got)
			}
		}
		if got := g.relay.received(0); !slices.Equal(got, phoneInHand) {
			g.t.Fatalf("part of a refused batch reached the page: %q", got)
		}
		g.leave(stream)
	})
}

// Another post cannot come between the events of one.
func TestBrowserInputKeepsABatchTogether(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		stream := g.inHand()
		batch := `{"events":[` + strings.TrimSuffix(strings.Repeat(typed("a")+",", 50), ",") + `]}`
		for range 4 {
			go g.serve(g.t.Context(), nopWriter{}, http.MethodPost, "input?viewer="+stream.viewer, batch)
			go g.serve(g.t.Context(), nopWriter{}, http.MethodPost, "input?viewer="+stream.viewer, typed("z"))
		}
		synctest.Wait()
		run := 0
		for _, line := range g.relay.received(0)[len(phoneInHand):] {
			if strings.Contains(line, `"text":"a"`) {
				run++
				continue
			}
			if run%50 != 0 {
				g.t.Fatalf("a key came after %d of a batch of 50", run%50)
			}
		}
		if run != 200 {
			g.t.Fatalf("%d keys of 200 arrived", run)
		}
		g.leave(stream)
	})
}

func TestBrowserBackNeedsControl(t *testing.T) {
	inBubble(t, func(g *graceServer) {
		stream := g.open(false)
		g.want(http.StatusConflict, stream.viewer, "back", `{}`)
		if got := g.relay.received(0); len(got) != 0 {
			g.t.Fatalf("the page went back with nobody in control: %q", got)
		}
		g.want(http.StatusNoContent, stream.viewer, "control", `{"held":true}`)
		g.want(http.StatusNoContent, stream.viewer, "back", `{}`)
		if got := g.relay.received(0); !slices.Equal(got, []string{heldByMouse, `{"type":"back"}`}) {
			g.t.Fatalf("the relay heard %q", got)
		}
		g.leave(stream)
	})
}

type nopWriter struct{}

func (nopWriter) Header() http.Header         { return http.Header{} }
func (nopWriter) WriteHeader(int)             {}
func (nopWriter) Write(p []byte) (int, error) { return len(p), nil }
