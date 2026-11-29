package telegram

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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

	settings := botSettings("123:test", false, pollLimits{
		longPoll: time.Second, headers: 200 * time.Millisecond, call: 5 * time.Second,
	})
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

func TestDefaultPollLimitsLeaveRoomForTheLongPoll(t *testing.T) {
	l := defaultPollLimits
	if l.longPoll < time.Second || l.headers <= l.longPoll || l.call <= l.headers {
		t.Fatalf("limits = %+v, want 1s <= longPoll < headers < call", l)
	}
}
