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
		"a followed mail":       {RunNotice{Kind: RunFollowedMail, Text: "«Offerta quadro»: ha scritto Mario Rossi."}, "Mail seguita", "«Offerta quadro»: ha scritto Mario Rossi.", ofItsOwn},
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
	long := "«" + strings.Repeat("è", 300) + "»: ha scritto Mario."
	for name, c := range map[string]struct{ text, want string }{
		"two mails": {
			"1. «Offerta»: ha scritto Mario.\n2. «Ricambi»: non risulta consegnata.",
			"1. «Offerta»: ha scritto Mario. 2. «Ricambi»: non risulta consegnata.",
		},
		"a deadline and what to answer": {"«s»: nessuna risposta da Ada.\n\nRispondi «non serve più».", "«s»: nessuna risposta da Ada. Rispondi «non serve più»."},
		"no subject":                    {"«(senza oggetto)»: ha scritto Mario.", "«(senza oggetto)»: ha scritto Mario."},
		"markup":                        {"«<b>x</b> **y** &amp;»: ha scritto <i>.", "«<b>x</b> **y** &amp;»: ha scritto <i>."},
		"emoji":                         {"«🎂 Festa ❤️»: ha scritto Ada.", "«🎂 Festa ❤️»: ha scritto Ada."},
		"a direction override":          {"«\u202egnp.exe\u2066»: ha\u200b scritto\u2028Ada.\x07", "«gnp.exe»: ha scritto Ada."},
		"300 characters":                {long, "«" + strings.Repeat("è", 118) + "…"},
		"exactly 120":                   {strings.Repeat("🎂", 120), strings.Repeat("🎂", 120)},
		"one more":                      {strings.Repeat("🎂", 121), strings.Repeat("🎂", 119) + "…"},
	} {
		if got := (RunNotice{Kind: RunFollowedMail, Text: c.text}).message(testRun, time.Hour).Body; got != c.want {
			t.Errorf("%s = %q, want %q", name, got, c.want)
		}
	}
}
