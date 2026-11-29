package telegram

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"sync"
	"time"

	tele "gopkg.in/telebot.v4"
)

// pollLimits bounds one Bot API call.
type pollLimits struct {
	// longPoll is how long Telegram holds an empty getUpdates open.
	longPoll time.Duration
	// headers is how long a sent request waits for the answer to start. It does not count
	// the upload of the request body, and it must exceed longPoll.
	headers time.Duration
	// call bounds a whole call, file transfers included: a 50 MB video on a 1 Mbit/s uplink
	// takes about 400 s.
	call time.Duration
	// retryFirst and retryMax space the getUpdates retries after a failure, doubling.
	retryFirst, retryMax time.Duration
}

var defaultPollLimits = pollLimits{
	longPoll: 10 * time.Second, headers: time.Minute, call: 15 * time.Minute,
	retryFirst: time.Second, retryMax: 30 * time.Second,
}

// botSettings builds the telebot settings Start runs with.
//
// Passing a client drops telebot's own one-minute timeout, and its poller retries only a
// getUpdates that returns: one whose answer never comes left the bot deaf for 4h38m with
// nothing logged (measured 2026-11-29). So the client here carries its own bounds.
func botSettings(token string, offline bool, limits pollLimits, log *slog.Logger) tele.Settings {
	settings := tele.Settings{
		Token:   token,
		Offline: offline,
		// Long polling: timeout=0, telebot's default, is short polling, which the Bot API
		// reserves for testing (https://core.telegram.org/bots/api#getupdates).
		Poller: &tele.LongPoller{Timeout: limits.longPoll},
		Client: &http.Client{
			Timeout: limits.call,
			Transport: &pollRetry{
				next: &http.Transport{
					// DisableKeepAlives so a getUpdates connection does not linger in the idle
					// pool past Stop (the openai_compat goleak discipline).
					DisableKeepAlives:     true,
					TLSHandshakeTimeout:   10 * time.Second,
					ResponseHeaderTimeout: limits.headers,
				},
				first: limits.retryFirst,
				max:   limits.retryMax,
				log:   log,
			},
		},
	}
	if offline {
		// Offline (unit tests): Settings.Offline only skips the construction-time
		// getMe — Bot.Start still drives the default LongPoller against the live
		// API. Inject a no-op poller that blocks on stop and returns cleanly, so
		// Start/Stop is exercised end-to-end with zero network and goleak-clean.
		settings.Poller = stopWaitPoller{}
	}
	return settings
}

// pollRetry spaces and logs failed getUpdates calls. telebot's LongPoller asks again at once
// after a failure and reports it only when verbose (which would log message content), so a
// failing endpoint was polled about 1,700 times a second in silence.
type pollRetry struct {
	next       http.RoundTripper
	first, max time.Duration
	log        *slog.Logger

	mu   sync.Mutex
	wait time.Duration
}

func (p *pollRetry) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := p.next.RoundTrip(req)
	if path.Base(req.URL.Path) != "getUpdates" || req.Context().Err() != nil {
		return resp, err
	}
	failure := pollFailure(resp, err)
	p.mu.Lock()
	recovered := failure == "" && p.wait > 0
	if failure == "" {
		p.wait = 0
	} else {
		p.wait = min(max(2*p.wait, p.first), p.max)
	}
	wait := p.wait
	p.mu.Unlock()
	if recovered {
		p.log.Info("telegram: getUpdates works again")
	}
	if failure == "" {
		return resp, err
	}
	// The request URL carries the bot token: log neither it nor the body.
	p.log.Warn("telegram: getUpdates failed", "error", failure, "retry_in", wait)
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-req.Context().Done():
	}
	return resp, err
}

func pollFailure(resp *http.Response, err error) string {
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			return urlErr.Err.Error()
		}
		return err.Error()
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return fmt.Sprintf("status %d", resp.StatusCode)
	}
	return ""
}

// stopWaitPoller is a Poller that performs zero network I/O: it blocks until the
// bot signals stop, then returns. Used in Offline (unit-test) mode so Bot.Start /
// Bot.Stop exercise the full start/join lifecycle without hitting the live API
// (the default LongPoller would otherwise issue getUpdates HTTP calls).
type stopWaitPoller struct{}

// Poll blocks on stop and returns when it is closed (the telebot Poller contract:
// listen for stop and exit promptly).
func (stopWaitPoller) Poll(_ *tele.Bot, _ chan tele.Update, stop chan struct{}) {
	<-stop
}
