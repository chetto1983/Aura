package mailalert

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	// noticeAlerts is how many alerts one notice lists; the rest are counted.
	noticeAlerts = 10
	// lateAfter is how old a mail is when its alert says when it arrived: after an outage, an alert
	// for an old mail tells its age (spec, Calls made).
	lateAfter = 15 * time.Minute
)

// providerNames is how a notice names an account: by its kind, never its address.
var providerNames = map[string]string{"gmail": "Gmail", "microsoft": "Microsoft", "imap": "IMAP"}

// notice is the Italian alert for a tick's alerted mail, newest first: one line naming the account
// kind, the sender and the subject, then the reason. Several alerts are numbered, as their answer
// buttons are. It goes out as plain text, so a subject's markup reaches the person as written
// (Review Focus 3).
func notice(alerts []alert, now time.Time, loc *time.Location) string {
	if len(alerts) == 0 {
		return ""
	}
	shown := shownAlerts(alerts)
	lines := make([]string, 0, len(shown)+1)
	for i, a := range shown {
		line := alertText(a, now, loc)
		if len(shown) > 1 {
			line = strconv.Itoa(i+1) + ". " + line
		}
		lines = append(lines, line)
	}
	if rest := len(alerts) - len(shown); rest > 0 {
		lines = append(lines, fmt.Sprintf("e altre %d", rest))
	}
	return strings.Join(lines, "\n\n")
}

func alertText(a alert, now time.Time, loc *time.Location) string {
	subject := a.row.Text.Subject
	if subject == "" {
		subject = "(senza oggetto)"
	}
	why := a.row.Reason
	if age := arrival(a.row.Received, now, loc); age != "" {
		why = strings.TrimPrefix(why+" · "+age, " · ")
	}
	return fmt.Sprintf("📬 %s · %s — %s\n%s", providerName(a.kind), a.row.Text.From, subject, why)
}

func providerName(kind string) string {
	if name, ok := providerNames[kind]; ok {
		return name
	}
	if kind == "" {
		return "Posta"
	}
	return kind
}

// arrival is when a late mail arrived, in the identity's zone: the time alone on the tick's day,
// else the day and the time. A mail younger than lateAfter needs none.
func arrival(received, now time.Time, loc *time.Location) string {
	if now.Sub(received) <= lateAfter {
		return ""
	}
	at, today := received.In(loc), now.In(loc)
	if at.Year() == today.Year() && at.YearDay() == today.YearDay() {
		return "arrivata alle " + at.Format("15:04")
	}
	return "arrivata il " + at.Format("02/01") + " alle " + at.Format("15:04")
}

// reasonLine is the context facts that held, as the alert's reason (plan, "The reason line").
func reasonLine(x Context) string {
	var facts []string
	for _, f := range []struct {
		held bool
		text string
	}{
		{x.InCRM, "è nel tuo CRM"},
		{x.OpenDeal, "trattativa aperta"},
		{x.WroteBefore, "le hai già scritto"},
		{x.OwnThread, "risponde a un tuo thread"},
	} {
		if f.held {
			facts = append(facts, f.text)
		}
	}
	return strings.Join(facts, ", ")
}

// shownAlerts is the alerts a notice lists; the rest are counted.
func shownAlerts(alerts []alert) []alert {
	return alerts[:min(len(alerts), noticeAlerts)]
}

// answers is the buttons of the alerts a notice lists: "Utile" and "Non utile" for one, and a pair
// numbered as its line for each of several. An alert only counted gets none.
func answers(alerts []alert) []Button {
	shown := shownAlerts(alerts)
	buttons := make([]Button, 0, 2*len(shown))
	for i, a := range shown {
		yes, no := "Utile", "Non utile"
		if len(shown) > 1 {
			n := strconv.Itoa(i + 1)
			yes, no = n+" utile", n+" non utile"
		}
		buttons = append(buttons, Button{Text: yes, Data: AnswerData(a.ref, true)}, Button{Text: no, Data: AnswerData(a.ref, false)})
	}
	return buttons
}
