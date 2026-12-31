package browserlogin

import (
	"context"
	"errors"
	"strings"
	"time"
)

// steps says how long each step of a start took and which one it is at. Its log line carries no
// address, session or provider text.
type steps struct {
	at                string
	box, chrome, page time.Duration
}

// open brings up a session's box and its browser on an empty page.
func (b *Login) open(ctx context.Context, session string, opts LaunchOptions, t *steps) (Session, error) {
	t.at = "box"
	began := time.Now()
	browser, err := b.launcher.Open(ctx, session, opts)
	t.box = time.Since(began)
	if err != nil {
		return browser, err
	}
	if browser == nil {
		return nil, errors.New("browser login: the launcher opened no browser")
	}
	t.at = "chrome"
	began = time.Now()
	err = browser.Launch(ctx)
	t.chrome = time.Since(began)
	return browser, err
}

// started writes one line for a start. box_ms and chrome_ms are the browser's own, spent before
// the press when it was prepared; total_ms is what the person waited.
func (b *Login) started(owner, outcome string, prepared bool, began time.Time, t steps) {
	line := []any{
		"kind", b.kind(), "identity_id", owner, "outcome", outcome, "prepared", prepared,
		"box_ms", t.box.Milliseconds(), "chrome_ms", t.chrome.Milliseconds(), "page_ms", t.page.Milliseconds(),
		"total_ms", time.Since(began).Milliseconds(),
	}
	if outcome != "opened" {
		line = append(line, "step", t.at)
	}
	b.logger.Info("browser sign-in start", line...)
}

func (b *Login) ended(owner, outcome string) {
	b.logger.Info("browser sign-in end", "kind", b.kind(), "identity_id", owner, "outcome", outcome)
}

// kind tells the two sign-ins apart in the log: "chatgpt" and "signin".
func (b *Login) kind() string { return strings.TrimSuffix(b.options.Prefix, "-") }

// failure names why an attempt did not go on, from its context.
func (b *Login) failure(ctx context.Context) string {
	switch {
	case ctx.Err() == nil:
		return "failed"
	case errors.Is(context.Cause(ctx), b.startupTimeoutErr):
		return "timeout"
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "expired"
	default:
		return "cancelled"
	}
}
