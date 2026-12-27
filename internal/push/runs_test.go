package push

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestSweepSaysWhatARunDid(t *testing.T) {
	for name, c := range map[string]struct {
		run         RunNotice
		title, body string
	}{
		"a reminder":            {RunNotice{Kind: RunReminder, Text: "Chiama Mario"}, "Promemoria", "Chiama Mario"},
		"an empty reminder":     {RunNotice{Kind: RunReminder, Text: " \n\t "}, "Promemoria", ""},
		"a finished task":       {RunNotice{Kind: RunFinished, Text: "obiettivo segreto"}, "Attività finita", ""},
		"a failed task":         {RunNotice{Kind: RunFailed, Text: "obiettivo segreto"}, "Attività non riuscita", ""},
		"a kind not known here": {RunNotice{Kind: 42, Text: "obiettivo segreto"}, "Attività finita", ""},
	} {
		c.run.ConversationID = testConversation
		want := Message{
			Title: c.title, Body: c.body, Path: "/c/" + testConversation, Tag: "run-" + testConversation,
			Urgent: true, TTL: 23 * time.Hour,
		}
		if got := c.run.message(23 * time.Hour); got != want {
			t.Errorf("%s = %+v, want %+v", name, got, want)
		}
	}
}

func TestAReminderIsOneShortLine(t *testing.T) {
	exact := strings.Repeat("à", 120)
	for name, c := range map[string]struct{ text, want string }{
		"lines, tabs and a line separator": {"  Chiama\r\n\n Mario\t alle\u2028 8 ", "Chiama Mario alle 8"},
		"emoji":                            {"🎂 Compleanno\n👨‍👩‍👧 🤷‍♂️", "🎂 Compleanno 👨‍👩‍👧 🤷‍♂️"},
		"exactly 120 characters":           {exact, exact},
		"one more":                         {exact + "x", strings.Repeat("à", 119) + "…"},
		"emoji at the cut":                 {strings.Repeat("🎂", 121), strings.Repeat("🎂", 119) + "…"},
		"10 KB":                            {strings.Repeat("due parole\n", 1000), strings.Repeat("due parole ", 11)[:119] + "…"},
	} {
		got := RunNotice{Kind: RunReminder, Text: c.text}.message(time.Hour).Body
		if got != c.want || !utf8.ValidString(got) || utf8.RuneCountInString(got) > 120 {
			t.Errorf("%s = %q, want %q", name, got, c.want)
		}
	}
}
