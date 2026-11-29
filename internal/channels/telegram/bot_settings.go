package telegram

import (
	"net/http"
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
	// call bounds a whole call, file transfers included.
	call time.Duration
}

var defaultPollLimits = pollLimits{longPoll: 10 * time.Second, headers: time.Minute, call: 5 * time.Minute}

// botSettings builds the telebot settings Start runs with.
//
// Passing a client drops telebot's own one-minute timeout, and its poller retries only a
// getUpdates that returns: one whose answer never comes left the bot deaf for 4h38m with
// nothing logged (measured 2026-11-29). So the client here carries its own bounds.
func botSettings(token string, offline bool, limits pollLimits) tele.Settings {
	settings := tele.Settings{
		Token:   token,
		Offline: offline,
		// Long polling: timeout=0, telebot's default, is short polling, which the Bot API
		// reserves for testing (https://core.telegram.org/bots/api#getupdates).
		Poller: &tele.LongPoller{Timeout: limits.longPoll},
		Client: &http.Client{
			Timeout: limits.call,
			Transport: &http.Transport{
				// DisableKeepAlives so a getUpdates connection does not linger in the idle
				// pool past Stop (the openai_compat goleak discipline).
				DisableKeepAlives:     true,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: limits.headers,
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
