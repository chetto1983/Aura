package browserlogin

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

type lineWriter chan map[string]any

func (w lineWriter) Write(data []byte) (int, error) {
	var line map[string]any
	if err := json.Unmarshal(data, &line); err != nil {
		return 0, err
	}
	w <- line
	return len(data), nil
}

// loginLines collects what a login writes to the log, one decoded line at a time.
func loginLines(b *fixtureLogin) lineWriter {
	lines := make(lineWriter, 20)
	b.logger = slog.New(slog.NewJSONHandler(lines, nil))
	return lines
}

func assertLine(t *testing.T, line map[string]any, message string, want map[string]any) {
	t.Helper()
	if line["msg"] != message || line["level"] != "INFO" {
		t.Fatalf("line = %v, want an info line %q", line, message)
	}
	for key, value := range want {
		if line[key] != value {
			t.Fatalf("%s = %v, want %v in %v", key, line[key], value, line)
		}
	}
	known := []string{"box_ms", "chrome_ms", "identity_id", "kind", "level", "msg", "outcome", "page_ms", "prepared", "step", "time", "total_ms"}
	for key, value := range line {
		if !slices.Contains(known, key) {
			t.Fatalf("unexpected field %q in %v", key, line)
		}
		for _, secret := range []string{"SECRET", "chatgpt-", "://", "/browser", "state", "access-", "oaiapp", "@"} {
			if text, ok := value.(string); ok && strings.Contains(text, secret) {
				t.Fatalf("the line carries %q: %v", secret, line)
			}
		}
	}
}

func TestAStartWritesHowLongEachStepTook(t *testing.T) {
	const slow = 30 * time.Millisecond
	f := newAuthorizerFixture(t)
	l := newBrowserLauncher()
	l.open = func(_ context.Context, browser *browserFixture) error {
		time.Sleep(slow)
		browser.launch = func(context.Context) error { time.Sleep(slow); return nil }
		browser.navigate = func(context.Context) error { time.Sleep(slow); return nil }
		return nil
	}
	b := testBrowserLogin(t, f, l)
	lines := loginLines(b)
	if _, err := b.Start(ownerContext("alice"), "alice", "attempt"); err != nil {
		t.Fatal(err)
	}
	opened := receiveBrowser(t, lines)
	assertLine(t, opened, "browser sign-in start", map[string]any{"kind": "chatgpt", "identity_id": "alice", "prepared": false, "outcome": "opened"})
	for _, key := range []string{"box_ms", "chrome_ms", "page_ms"} {
		if took, _ := opened[key].(float64); took < 30 || took > 2000 {
			t.Fatalf("%s = %v, want the time of its own step", key, opened[key])
		}
	}
	if total, _ := opened["total_ms"].(float64); total < 90 {
		t.Fatalf("total_ms = %v, want what the person waited", total)
	}
	browser := receiveBrowser(t, l.opened).browser
	browser.callback <- f.callback(t, browserAuthorization(t, browser), "oaiapp_alice")
	assertLine(t, receiveBrowser(t, lines), "browser sign-in end", map[string]any{"kind": "chatgpt", "identity_id": "alice", "outcome": "approved"})
}

func TestAStartInAPreparedBrowserSaysSo(t *testing.T) {
	const slow = 300 * time.Millisecond
	l := newBrowserLauncher()
	l.open = func(context.Context, *browserFixture) error { time.Sleep(slow); return nil }
	b := testBrowserLogin(t, newAuthorizerFixture(t), l)
	lines := loginLines(b)
	prepare(t, b, "alice")
	receiveBrowser(t, receiveBrowser(t, l.opened).browser.launched)
	flow, err := b.Start(ownerContext("alice"), "alice", "attempt")
	if err != nil {
		t.Fatal(err)
	}
	line := receiveBrowser(t, lines)
	assertLine(t, line, "browser sign-in start", map[string]any{"prepared": true, "outcome": "opened"})
	if box, _ := line["box_ms"].(float64); box < 300 {
		t.Fatalf("box_ms = %v, want the spare's own", line["box_ms"])
	}
	if total, _ := line["total_ms"].(float64); total >= 300 {
		t.Fatalf("total_ms = %v: the person did not wait for the box", total)
	}
	if err = b.Cancel(ownerContext("alice"), "alice", flow.Route); err != nil {
		t.Fatal(err)
	}
	assertLine(t, receiveBrowser(t, lines), "browser sign-in end", map[string]any{"outcome": "cancelled"})
}

func TestAStartThatFailsWritesItsStep(t *testing.T) {
	broken := func(context.Context) error { return errors.New("SECRET https://auth.openai.com?state=SECRET") }
	hangs := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	for _, test := range []struct {
		name, outcome, step string
		open                func(context.Context, *browserFixture) error
	}{
		{"box", "failed", "box", func(ctx context.Context, _ *browserFixture) error { return broken(ctx) }},
		{"chrome", "failed", "chrome", func(_ context.Context, b *browserFixture) error { b.launch = broken; return nil }},
		{"page", "failed", "page", func(_ context.Context, b *browserFixture) error { b.navigate = broken; return nil }},
		{"timeout", "timeout", "page", func(_ context.Context, b *browserFixture) error { b.navigate = hangs; return nil }},
		{"cancelled", "cancelled", "chrome", func(_ context.Context, b *browserFixture) error { b.launch = hangs; return nil }},
	} {
		t.Run(test.name, func(t *testing.T) {
			l := newBrowserLauncher()
			l.open = test.open
			b := testBrowserLogin(t, newAuthorizerFixture(t), l)
			lines := loginLines(b)
			if test.name == "timeout" {
				b.startupTimeout = 50 * time.Millisecond
			}
			ctx, cancel := context.WithCancel(ownerContext("alice"))
			defer cancel()
			if test.name == "cancelled" {
				time.AfterFunc(50*time.Millisecond, cancel)
			}
			if _, err := b.Start(ctx, "alice", "attempt"); err == nil {
				t.Fatal("a broken start succeeded")
			}
			assertLine(t, receiveBrowser(t, lines), "browser sign-in start", map[string]any{"outcome": test.outcome, "step": test.step})
			if err := b.Close(); err != nil {
				t.Fatal(err)
			}
			if len(lines) != 0 {
				t.Fatalf("a start that never opened wrote an end: %v", <-lines)
			}
		})
	}
}

func TestASignInWritesHowItEnded(t *testing.T) {
	for _, outcome := range []string{"failed", "expired"} {
		t.Run(outcome, func(t *testing.T) {
			l := newBrowserLauncher()
			b := testBrowserLogin(t, newAuthorizerFixture(t), l)
			if outcome == "expired" {
				b.timeToLive = 80 * time.Millisecond
			}
			lines := loginLines(b)
			if _, err := b.Start(ownerContext("alice"), "alice", "attempt"); err != nil {
				t.Fatal(err)
			}
			receiveBrowser(t, lines)
			if outcome == "failed" {
				receiveBrowser(t, l.opened).browser.callback <- url.Values{"state": {"SECRET"}, "code": {"SECRET"}}
			}
			assertLine(t, receiveBrowser(t, lines), "browser sign-in end", map[string]any{"outcome": outcome})
		})
	}
}

func TestASpareThatDoesNotOpenIsWrittenDown(t *testing.T) {
	l := newBrowserLauncher()
	l.open = func(context.Context, *browserFixture) error { return errors.New("SECRET capacity") }
	b := testBrowserLogin(t, newAuthorizerFixture(t), l)
	lines := loginLines(b)
	prepare(t, b, "alice")
	assertLine(t, receiveBrowser(t, lines), "browser sign-in not prepared", map[string]any{"kind": "chatgpt", "identity_id": "alice", "step": "box"})
}
