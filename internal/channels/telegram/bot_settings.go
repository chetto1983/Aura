package telegram

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// botSettings builds the telebot settings Start runs with, and the getUpdates retry their client
// carries, which Stop halts.
//
// Passing a client drops telebot's own one-minute timeout, and its poller retries only a
// getUpdates that returns: one whose answer never comes left the bot deaf for 4h38m with
// nothing logged (measured 2026-11-29). So the client here carries its own bounds.
func botSettings(token string, offline bool, limits pollLimits, log *slog.Logger) (tele.Settings, *pollRetry) {
	retry := newPollRetry(&http.Transport{
		// DisableKeepAlives so a getUpdates connection does not linger in the idle
		// pool past Stop (the openai_compat goleak discipline).
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: limits.headers,
	}, limits.retryFirst, limits.retryMax, log)
	settings := tele.Settings{
		Token:   token,
		Offline: offline,
		// Long polling: timeout=0, telebot's default, is short polling, which the Bot API
		// reserves for testing (https://core.telegram.org/bots/api#getupdates).
		Poller: &tele.LongPoller{Timeout: limits.longPoll},
		Client: &http.Client{Timeout: limits.call, Transport: retry},
	}
	if offline {
		// Offline (unit tests): Settings.Offline only skips the construction-time
		// getMe — Bot.Start still drives the default LongPoller against the live
		// API. Inject a no-op poller that blocks on stop and returns cleanly, so
		// Start/Stop is exercised end-to-end with zero network and goleak-clean.
		settings.Poller = stopWaitPoller{}
	}
	return settings, retry
}

// pollRetry spaces and logs failed getUpdates calls. telebot's LongPoller asks again at once
// after a failure and reports it only when verbose (which would log message content), so a
// failing endpoint was polled about 1,700 times a second in silence.
type pollRetry struct {
	next       http.RoundTripper
	first, max time.Duration
	log        *slog.Logger
	// stop ends a retry wait at Stop: telebot does not cancel a request it sent after Stop
	// cleared its own stop channel, so the request's context alone can hold Stop for up to max.
	stop     chan struct{}
	stopOnce sync.Once

	mu   sync.Mutex
	wait time.Duration
}

func newPollRetry(next http.RoundTripper, first, maxWait time.Duration, log *slog.Logger) *pollRetry {
	return &pollRetry{next: next, first: first, max: maxWait, log: log, stop: make(chan struct{})}
}

// halt ends any retry wait now and every later one at once. It is idempotent, and a no-op on a
// bot built without one.
func (p *pollRetry) halt() {
	if p != nil {
		p.stopOnce.Do(func() { close(p.stop) })
	}
}

func (p *pollRetry) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := p.next.RoundTrip(req)
	if path.Base(req.URL.Path) != "getUpdates" || req.Context().Err() != nil {
		return resp, err
	}
	if err == nil && resp.StatusCode < http.StatusBadRequest {
		resp, err = checkedUpdates(resp)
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
	case <-p.stop:
	}
	return resp, err
}

// errNotUpdates is a getUpdates answered 200 with a body that is not the Bot API's: telebot then
// fails to decode it and asks again at once, measured at about 4,000 requests a second with
// nothing logged (a captive portal, a proxy page).
var errNotUpdates = errors.New("the answer is not the Bot API's answer")

// checkedUpdates reads a 200 getUpdates body whole and gives it back, or turns a body that is not
// an ok answer with an updates list into an error the retry spaces and logs. A getUpdates answer
// holds at most 100 updates, so reading it whole costs what telebot's own read does.
func checkedUpdates(resp *http.Response) (*http.Response, error) {
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	var answer struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(data, &answer) != nil || !answer.OK || !bytes.HasPrefix(bytes.TrimSpace(answer.Result), []byte("[")) {
		return nil, errNotUpdates
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	return resp, nil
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
