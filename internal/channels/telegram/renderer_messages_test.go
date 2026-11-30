package telegram

import (
	"strings"
	"testing"
	"time"

	"github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
)

// A run whose model answers twice, as after a steered second message, sends each answer as its own
// message, whole: measured on Telegram 2026-11-29, the second was glued to the first with no
// separator ("...vuoi fare.Ciao Davide!..."), and with a throttle its tail could be lost because
// the first answer's final flush had already been taken.
func TestEachAnswerOfARunIsItsOwnMessage(t *testing.T) {
	for name, throttle := range map[string]time.Duration{"every delta": 0, "throttled": time.Hour} {
		t.Run(name, func(t *testing.T) {
			bot := newFakeBot()
			r := newTestRenderer(bot)
			r.throttle = throttle
			driveRenderer(r, []events.Event{
				events.NewTextMessageStartEvent("m1"),
				events.NewTextMessageContentEvent("m1", "Ecco cosa puoi fare."),
				events.NewTextMessageEndEvent("m1"),
				events.NewTextMessageStartEvent("m2"),
				events.NewTextMessageContentEvent("m2", "Ciao "),
				events.NewTextMessageContentEvent("m2", "Davide!"),
				events.NewTextMessageEndEvent("m2"),
				events.NewRunFinishedEvent("t", "r"),
			})
			calls := bot.recorded()
			var fresh []string
			for _, c := range calls {
				if strings.Contains(c.text, "fare.Ciao") || strings.Contains(c.text, "fare.\n\nCiao") {
					t.Fatalf("a message carries both answers: %q", c.text)
				}
				if !c.edit {
					fresh = append(fresh, c.text)
				}
			}
			if len(fresh) != 2 || !strings.Contains(fresh[0], "Ecco cosa puoi fare.") {
				t.Fatalf("new messages = %q, want one per answer", fresh)
			}
			if last := calls[len(calls)-1]; last.text != "Ciao Davide!" {
				t.Fatalf("last send = %q, want the second answer whole", last.text)
			}
			if got := r.finalText(); got != "Ecco cosa puoi fare.\n\nCiao Davide!" {
				t.Fatalf("finalText = %q, want both answers for TTS", got)
			}
		})
	}
}
