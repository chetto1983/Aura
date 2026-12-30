package mailfollow

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// The lock screen shows a followed mail's first 120 characters (internal/push), as the chat keeps them
// (agent.EscapePromptText): whatever the subject and the name, each sentence is whole in them, and says
// what happened to which mail. The question under it is for who can answer.
func TestEverySentenceOfTheSweepFitsTheLockScreen(t *testing.T) {
	who := "Società " + strings.Repeat("Agricola ", 20)
	passed := tickNow.Add(-time.Minute)
	for sentence, c := range map[string]struct {
		happens func(f *Follow, mail *fakeGofer)
		ends    string
		named   bool
	}{
		"answered": {func(_ *Follow, mail *fakeGofer) { replyFrom(mail, "a1", "t-1", who, passed) }, "».", true},
		"not delivered": {func(f *Follow, mail *fakeGofer) {
			f.Counterpart = who
			mail.put("a1", "inbox", mailRow("2", "t-1", "Postmaster", "postmaster@example.net", passed))
		}, " non risulta consegnata.", true},
		"no answer": {func(f *Follow, _ *fakeGofer) { f.Counterpart, f.Deadline = who, passed }, "» del 21 dicembre.", true},
		"no answer to an old mail": {func(f *Follow, _ *fakeGofer) {
			f.Counterpart, f.Deadline, f.AnchorAt = who, passed, time.Date(2024, 9, 8, 12, 0, 0, 0, time.UTC)
		}, "» dell'8 settembre 2024.", true},
		"no word after a mail of theirs": {func(f *Follow, mail *fakeGofer) {
			f.Counterpart, f.Deadline, f.AnchorAt = who, passed, time.Date(2024, 9, 11, 12, 0, 0, 0, time.UTC)
			mail.anchors["a1/t-1"] = fromAda
		}, "» dell'11 settembre 2024.", true},
		"a word after a mail of theirs": {func(_ *Follow, mail *fakeGofer) {
			replyFrom(mail, "a1", "t-1", who, passed)
			mail.anchors["a1/t-1"] = fromAda
		}, "».", true},
		"mail gone": {func(f *Follow, mail *fakeGofer) {
			f.Deadline, mail.threads["a1/t-1"] = passed, ""
		}, "» nella posta: smetto di seguirla.", false},
		"account gone": {func(f *Follow, _ *fakeGofer) {
			f.Account, f.FailingSince = "a9", tickNow.Add(-2*time.Hour)
		}, "»: il suo account di posta è stato rimosso.", false},
	} {
		for name, subject := range map[string]string{
			"300 characters": strings.Repeat("è", 300), "emoji": strings.Repeat("🎂", 300),
			"ellipses": strings.Repeat("…", 300), "ligatures": strings.Repeat("\ufdfa", 300),
		} {
			w, store, mail := world(watched(1, "a1", "t-1", subject))
			c.happens(&store.rows[0], mail)
			line := Headline(tick(t, w).Record)
			if n := utf8.RuneCountInString(norm.NFKC.String(line)); n > 120 || !utf8.ValidString(line) {
				t.Errorf("%s, %s: %d characters: %q", sentence, name, n, line)
			}
			_, quoted, _ := strings.Cut(line, "«")
			quoted, _, _ = strings.Cut(quoted, "»")
			if n := utf8.RuneCountInString(quoted); n < 11 || n > 70 || !strings.HasSuffix(quoted, "…") {
				t.Errorf("%s, %s: the subject is %d characters: %q", sentence, name, n, quoted)
			}
			if !strings.HasSuffix(line, c.ends) || c.named != strings.Contains(line, "Società Agricola Agricola Agricola Agri…") {
				t.Errorf("%s, %s: %q", sentence, name, line)
			}
		}
	}
	for _, sentence := range []string{outage, wholeOutage, oneOutage} {
		if n := utf8.RuneCountInString(sentence); n > 120 {
			t.Errorf("%d characters: %q", n, sentence)
		}
	}
}

// What fits is not cut: a short name leaves its room to the subject, up to 70.
func TestTheSubjectHasTheRoomTheSentenceLeaves(t *testing.T) {
	exact := strings.Repeat("è", 70)
	for subject, want := range map[string]string{exact: exact, exact + "x": strings.Repeat("è", 69) + "…"} {
		w, _, mail := world(watched(1, "a1", "t-1", subject))
		replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-time.Hour))
		if got := tick(t, w).Notice; got != "Ada ha risposto alla tua mail «"+want+"»." {
			t.Errorf("notice %q", got)
		}
	}
}

// Text written once is read at any time, so it says the day of the month and never "di lunedì".
func TestTheDayAMailWasSentStaysTrue(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	for want, sent := range map[string]time.Time{
		"del 30 dicembre":      now,
		"del 28 dicembre":      time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC),
		"dell'8 dicembre":      time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
		"dell'11 dicembre":     time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC),
		"del 1° dicembre":      time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
		"del 31 dicembre":      time.Date(2025, 12, 31, 12, 0, 0, 0, time.UTC),
		"del 30 dicembre 2025": time.Date(2025, 12, 30, 12, 0, 0, 0, time.UTC),
	} {
		if got := dated(sent, now); got != want {
			t.Errorf("%s: %q, want %q", sent, got, want)
		}
	}
}

// What was told, for the cockpit to draw: the follow-up, the names cut as the message shows them, and
// the page of the message that arrived.
func TestTheSweepSaysWhatItToldAsData(t *testing.T) {
	late := due(7, "a1", "t-2", strings.Repeat("x", 80))
	gone := due(9, "a2", "t-3", "tre")
	w, _, mail := world(watched(3, "a1", "t-1", "uno"), late, gone, watched(5, "a1", "t-5", "cinque"))
	loc := inRome(t, w)
	replyFrom(mail, "a1", "t-1", "Bob\n**x**", tickNow.Add(-time.Minute))
	mail.put("a1", "inbox", mailRow("b/1", "t-5", "Postmaster", "postmaster@example.net", tickNow.Add(-time.Minute)))
	mail.threads["a2/t-3"] = ""
	out := tick(t, w)
	want := []Told{
		{ID: 3, Case: CaseAnswered, Own: true, Who: "Bob **x**", Subject: "uno", Open: "/folder/a1%2Finbox/r-t-1"},
		{ID: 5, Case: CaseUndelivered, Own: true, Who: "Ada Rossi", Subject: "cinque", Open: "/folder/a1%2Finbox/b%2F1"},
		{ID: 7, Case: CaseExpired, Own: true, Who: "Ada Rossi", Subject: strings.Repeat("x", 69) + "…", Sent: late.AnchorAt.In(loc)},
		{ID: 9, Case: CaseMailGone, Who: "Ada Rossi", Subject: "tre"},
	}
	if len(out.Told) != len(want) {
		t.Fatalf("told %+v", out.Told)
	}
	for i, got := range out.Told {
		if got != want[i] {
			t.Errorf("told %+v, want %+v", got, want[i])
		}
	}
	// The record reads as paragraphs: the numbers are for the buttons under a channel's one message.
	if strings.Contains(out.Record, "1. ") || strings.Count(out.Record, "\n\n") != 3 || !strings.HasPrefix(out.Notice, "1. Bob") {
		t.Errorf("record %q, notice %q", out.Record, out.Notice)
	}
}

func TestAMessageThatDoesNotSayWhereItIsHasNoPage(t *testing.T) {
	for _, m := range []Message{{ID: "1"}, {Folder: "f"}} {
		if got := pageOf(m); got != "" {
			t.Errorf("%+v opens %q", m, got)
		}
	}
}
