package mailfollow

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// The lock screen shows a followed mail's first 120 characters (internal/push), as the chat keeps them
// (agent.EscapePromptText): whatever the subject and the name, each sentence is whole in them, its number
// included, and says who and what.
func TestEverySentenceOfTheSweepFitsTheLockScreen(t *testing.T) {
	who := "Società " + strings.Repeat("Agricola ", 20)
	passed := tickNow.Add(-time.Minute)
	for sentence, c := range map[string]struct {
		happens func(f *Follow, mail *fakeGofer)
		ends    string
		named   bool
	}{
		"answered": {func(_ *Follow, mail *fakeGofer) { replyFrom(mail, "a1", "t-1", who, passed) }, ".", true},
		"not delivered": {func(_ *Follow, mail *fakeGofer) {
			mail.put("a1", "inbox", mailRow("2", "t-1", who, "postmaster@example.net", passed))
		}, "»: non risulta consegnata.", false},
		"no answer": {func(f *Follow, _ *fakeGofer) { f.Counterpart, f.Deadline = who, passed }, " entro mar 22 dic.", true},
		"conversation gone": {func(f *Follow, mail *fakeGofer) {
			f.Deadline, mail.threads["a1/t-1"] = passed, ""
		}, strings.TrimPrefix(lost, "«uno"), false},
		"account gone": {func(f *Follow, _ *fakeGofer) {
			f.Account, f.FailingSince = "a9", tickNow.Add(-2*time.Hour)
		}, "»" + removed, false},
	} {
		for name, subject := range map[string]string{
			"300 characters": strings.Repeat("è", 300), "emoji": strings.Repeat("🎂", 300),
			"ellipses": strings.Repeat("…", 300), "ligatures": strings.Repeat("\ufdfa", 300),
		} {
			w, store, mail := world(watched(1, "a1", "t-1", subject))
			c.happens(&store.rows[0], mail)
			line := tick(t, w).Notice
			kept := norm.NFKC.String(line)
			if n := utf8.RuneCountInString("10. " + kept); n > 120 || !utf8.ValidString(line) {
				t.Errorf("%s, %s: %d characters: %q", sentence, name, n, line)
			}
			quoted, _, _ := strings.Cut(strings.TrimPrefix(line, "«"), "»")
			if n := utf8.RuneCountInString(quoted); n < 30 || n > 70 || !strings.HasSuffix(quoted, "…") {
				t.Errorf("%s, %s: the subject is %d characters: %q", sentence, name, n, quoted)
			}
			if !strings.HasSuffix(line, c.ends) || c.named != strings.Contains(line, " Società Agricola Agricola Agricola Agri…") {
				t.Errorf("%s, %s: %q", sentence, name, line)
			}
		}
	}
	for _, sentence := range []string{outage, wholeOutage} {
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
		if got := tick(t, w).Notice; got != "«"+want+"»: ha scritto Ada." {
			t.Errorf("notice %q", got)
		}
	}
}
