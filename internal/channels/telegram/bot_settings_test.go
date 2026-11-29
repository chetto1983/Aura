package telegram

import (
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

	settings := botSettings("123:test", false, testPollLimits, slog.Default())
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
// verbose: measured at about 1,700 requests a second against a 500, all silent.
func TestAFailingPollSlowsDownAndIsLoggedWithoutTheToken(t *testing.T) {
	var polls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		polls.Add(1)
		http.Error(w, `{"ok":false,"error_code":500,"description":"down"}`, http.StatusInternalServerError)
	}))
	defer api.Close()

	var logged strings.Builder
	var mu sync.Mutex
	log := slog.New(slog.NewTextHandler(lockedWriter{&mu, &logged}, nil))
	limits := testPollLimits
	limits.retryFirst, limits.retryMax = 50*time.Millisecond, 100*time.Millisecond
	settings := botSettings("123:secret-token", false, limits, log)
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
	if !strings.Contains(out, "telegram: getUpdates failed") || !strings.Contains(out, "status 500") {
		t.Fatalf("log = %q, want the failed poll and its status", out)
	}
	if strings.Contains(out, "secret-token") {
		t.Fatalf("log carries the bot token: %q", out)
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
