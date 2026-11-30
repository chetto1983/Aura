package telegram

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tele "gopkg.in/telebot.v4"
)

// Measured 2026-11-29: one getUpdates whose answer never came left the bot deaf for
// 4h38m. The poller must give that request up and ask again.
func TestThePollerRecoversFromAGetUpdatesThatIsNeverAnswered(t *testing.T) {
	var polls atomic.Int32
	longPoll := make(chan string, 1)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/getUpdates") {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		switch polls.Add(1) {
		case 1:
			longPoll <- string(body)
			<-r.Context().Done() // never answered: only the client can end it
		case 2:
			_, _ = io.WriteString(w, `{"ok":true,"result":[{"update_id":1,"message":`+
				`{"message_id":1,"date":0,"text":"ciao","chat":{"id":7,"type":"private"},"from":{"id":7}}}]}`)
		default:
			time.Sleep(20 * time.Millisecond)
			_, _ = io.WriteString(w, `{"ok":true,"result":[]}`)
		}
	}))
	defer api.Close()

	settings, _ := botSettings("123:test", false, testPollLimits, slog.Default())
	settings.URL = api.URL
	settings.Offline = true // skips getMe only; the poller still runs
	bot, err := tele.NewBot(settings)
	if err != nil {
		t.Fatalf("construct bot: %v", err)
	}
	got := make(chan string, 1)
	bot.Handle(tele.OnText, func(c tele.Context) error {
		got <- c.Text()
		return nil
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		bot.Start()
	}()
	defer func() {
		bot.Stop()
		<-done
	}()

	select {
	case text := <-got:
		if text != "ciao" {
			t.Fatalf("handled text = %q, want ciao", text)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("no message after %d getUpdates: the unanswered one still holds the poller", polls.Load())
	}
	// timeout=0 is short polling, which the Bot API reserves for testing:
	// https://core.telegram.org/bots/api#getupdates
	if body := <-longPoll; !strings.Contains(body, `"timeout":"1"`) {
		t.Fatalf("getUpdates params = %s, want long polling of 1s", body)
	}
}

// telebot's LongPoller asks again at once after a failed getUpdates and reports it only when
// verbose: measured at about 1,700 requests a second against a 500, all silent, and at about
// 4,000 a second against a 200 whose body is not the Bot API's (rereview-fw2a m7).
func TestAFailingPollSlowsDownAndIsLoggedWithoutTheToken(t *testing.T) {
	for name, tc := range map[string]struct {
		answer  func(w http.ResponseWriter)
		wantLog string
	}{
		"a 500": {
			answer: func(w http.ResponseWriter) {
				http.Error(w, `{"ok":false,"error_code":500,"description":"down"}`, http.StatusInternalServerError)
			},
			wantLog: "status 500",
		},
		"a 200 that is not the Bot API's": {
			answer:  func(w http.ResponseWriter) { _, _ = io.WriteString(w, "<html>portale di accesso</html>") },
			wantLog: "not the Bot API's answer",
		},
		"a 200 with no updates list": {
			answer:  func(w http.ResponseWriter) { _, _ = io.WriteString(w, `{"ok":true}`) },
			wantLog: "not the Bot API's answer",
		},
	} {
		t.Run(name, func(t *testing.T) { pollFailingEndpoint(t, tc.answer, tc.wantLog) })
	}
}

// pollFailingEndpoint polls an endpoint that answers every getUpdates with answer for 500 ms, and
// checks the retries were spaced and logged with wantLog and without the token.
func pollFailingEndpoint(t *testing.T, answer func(w http.ResponseWriter), wantLog string) {
	t.Helper()
	var polls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		polls.Add(1)
		answer(w)
	}))
	defer api.Close()

	var logged strings.Builder
	var mu sync.Mutex
	log := slog.New(slog.NewTextHandler(lockedWriter{&mu, &logged}, nil))
	limits := testPollLimits
	limits.retryFirst, limits.retryMax = 50*time.Millisecond, 100*time.Millisecond
	settings, _ := botSettings("123:secret-token", false, limits, log)
	settings.URL = api.URL
	settings.Offline = true
	bot, err := tele.NewBot(settings)
	if err != nil {
		t.Fatalf("construct bot: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		bot.Start()
	}()
	time.Sleep(500 * time.Millisecond)
	bot.Stop()
	<-done

	if n := polls.Load(); n < 2 || n > 10 {
		t.Fatalf("getUpdates in 500ms = %d, want a retry every 50-100ms", n)
	}
	mu.Lock()
	out := logged.String()
	mu.Unlock()
	if !strings.Contains(out, "telegram: getUpdates failed") || !strings.Contains(out, wantLog) {
		t.Fatalf("log = %q, want the failed poll and %q", out, wantLog)
	}
	if strings.Contains(out, "secret-token") {
		t.Fatalf("log carries the bot token: %q", out)
	}
}

// failingTrip fails every request at once.
type failingTrip struct{}

func (failingTrip) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("connection refused")
}

// A Stop that lands while a getUpdates waits out its retry ends the wait: telebot does not cancel
// a request it sent after Stop cleared its stop channel, so the wait alone could hold Stop for up
// to retryMax (rereview-fw2a m7).
func TestAHaltEndsTheRetryWait(t *testing.T) {
	retry := newPollRetry(failingTrip{}, time.Hour, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
	req := httptest.NewRequest(http.MethodPost, "https://api.telegram.org/bot123:x/getUpdates", nil)
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		_, _ = retry.RoundTrip(req) //nolint:bodyclose // a failed trip has no body
	}()
	time.Sleep(50 * time.Millisecond)
	retry.halt()
	retry.halt()
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("the retry wait outlived the halt")
	}
	start := time.Now()
	if _, err := retry.RoundTrip(req); err == nil || time.Since(start) > time.Second { //nolint:bodyclose // a failed trip has no body
		t.Fatalf("after the halt a failing trip = %v in %s, want its error at once", err, time.Since(start))
	}
}

func TestDefaultPollLimitsLeaveRoomForTheLongPoll(t *testing.T) {
	l := defaultPollLimits
	if l.longPoll < time.Second || l.headers <= l.longPoll || l.call <= l.headers {
		t.Fatalf("limits = %+v, want 1s <= longPoll < headers < call", l)
	}
	if l.retryFirst <= 0 || l.retryMax < l.retryFirst {
		t.Fatalf("limits = %+v, want 0 < retryFirst <= retryMax", l)
	}
	// A 50 MB video, the cap Aura sends, must fit on a 1 Mbit/s uplink.
	if l.call < 400*time.Second {
		t.Fatalf("call = %s, want room for 50 MB at 1 Mbit/s", l.call)
	}
}

var testPollLimits = pollLimits{
	longPoll: time.Second, headers: 200 * time.Millisecond, call: 5 * time.Second,
	retryFirst: 10 * time.Millisecond, retryMax: 20 * time.Millisecond,
}

type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
