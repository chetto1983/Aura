package push

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

const testRun = "01a221d9-2502-7170-afd4-b4ae70dbd81c"

// The words of a reminder, and of a followed mail, are its content, so no other result takes its place.
// The other two say the same thing twice.
func TestSweepSaysWhatARunDid(t *testing.T) {
	const ofTheConversation, ofItsOwn = "run-" + testConversation, "run-" + testConversation + "-" + testRun
	for name, c := range map[string]struct {
		run              RunNotice
		title, body, tag string
	}{
		"a reminder":            {RunNotice{Kind: RunReminder, Text: "Chiama Mario"}, "Promemoria", "Chiama Mario", ofItsOwn},
		"an empty reminder":     {RunNotice{Kind: RunReminder, Text: " \n\t "}, "Promemoria", "", ofItsOwn},
		"a finished task":       {RunNotice{Kind: RunFinished, Text: "obiettivo segreto"}, "Attività finita", "", ofTheConversation},
		"a failed task":         {RunNotice{Kind: RunFailed, Text: "obiettivo segreto"}, "Attività non riuscita", "", ofTheConversation},
		"a followed mail":       {RunNotice{Kind: RunFollowedMail, Text: "Mario Rossi ha risposto alla tua mail «Offerta quadro»."}, "Mail seguita", "Mario Rossi ha risposto alla tua mail «Offerta quadro».", ofItsOwn},
		"a finished job":        {RunNotice{Kind: JobFinished, Text: "obiettivo segreto"}, "Lavoro finito", "", "job-" + testConversation},
		"a failed job":          {RunNotice{Kind: JobFailed, Text: "obiettivo segreto"}, "Lavoro non riuscito", "", "job-" + testConversation},
		"a kind not known here": {RunNotice{Kind: 42, Text: "obiettivo segreto"}, "Attività finita", "", ofTheConversation},
	} {
		c.run.ConversationID = testConversation
		want := Message{
			Title: c.title, Body: c.body, Path: "/c/" + testConversation, Tag: c.tag,
			Urgent: true, TTL: 23 * time.Hour,
		}
		if got := c.run.message(testRun, 23*time.Hour); got != want {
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
		got := RunNotice{Kind: RunReminder, Text: c.text}.message(testRun, time.Hour).Body
		if got != c.want || !utf8.ValidString(got) || utf8.RuneCountInString(got) > 120 {
			t.Errorf("%s = %q, want %q", name, got, c.want)
		}
	}
}

// Who wrote and the subject are other people's words: one line, as text, with nothing in it that hides
// or turns the rest.
func TestAFollowedMailIsOneShortLine(t *testing.T) {
	long := "Mario ha risposto alla tua mail «" + strings.Repeat("è", 300) + "»."
	for name, c := range map[string]struct{ text, want string }{
		"two mails": {
			"Mario ha risposto alla tua mail «Offerta».\n\nLa tua mail «Ricambi» a Ada non risulta consegnata.",
			"Mario ha risposto alla tua mail «Offerta». La tua mail «Ricambi» a Ada non risulta consegnata.",
		},
		"no subject":           {"Mario ha risposto alla tua mail senza oggetto.", "Mario ha risposto alla tua mail senza oggetto."},
		"markup":               {"<i> ha risposto alla tua mail «<b>x</b> **y** &amp;».", "<i> ha risposto alla tua mail «<b>x</b> **y** &amp;»."},
		"emoji":                {"Ada ha risposto alla tua mail «🎂 Festa ❤️».", "Ada ha risposto alla tua mail «🎂 Festa ❤️»."},
		"a direction override": {"Ada\u2028ha risposto\u200b alla tua mail «\u202egnp.exe\u2066».\x07", "Ada ha risposto alla tua mail «gnp.exe»."},
		"300 characters":       {long, "Mario ha risposto alla tua mail «" + strings.Repeat("è", 86) + "…"},
		"exactly 120":          {strings.Repeat("🎂", 120), strings.Repeat("🎂", 120)},
		"one more":             {strings.Repeat("🎂", 121), strings.Repeat("🎂", 119) + "…"},
	} {
		if got := (RunNotice{Kind: RunFollowedMail, Text: c.text}).message(testRun, time.Hour).Body; got != c.want {
			t.Errorf("%s = %q, want %q", name, got, c.want)
		}
	}
}
