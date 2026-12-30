package mailfollow

import (
	"cmp"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/chetto1983/aura/internal/gofermail"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// Case is what a sweep tells of a mail, or of the mail it could not read.
type Case string

// Nobody answered in time; someone did; the mail came back; its account, or the mail itself, is no
// longer there; an account, or every one, cannot be read.
const (
	CaseExpired     Case = "expired"
	CaseAnswered    Case = "answered"
	CaseUndelivered Case = "undelivered"
	CaseAccountGone Case = "account_gone"
	CaseMailGone    Case = "mail_gone"
	CaseUnread      Case = "unread"
	CaseUnreadAll   Case = "unread_all"
)

// Told is one thing a sweep told, as its record keeps it: the cockpit draws it, and the model finds
// the follow-up's number in it. Who and Subject are other people's words, on one bounded line.
type Told struct {
	ID   int64 `json:"id,omitempty"`
	Case Case  `json:"case"`
	// Own is a mail the person is known to have sent.
	Own bool `json:"own,omitempty"`
	// Who is "" for an undelivered mail that others may have received, and Several says it had more than
	// one recipient.
	Who     string `json:"who,omitempty"`
	Several bool   `json:"several,omitempty"`
	Subject string `json:"subject,omitempty"`
	// Sent is when the mail that waits was sent, in the person's zone.
	Sent time.Time `json:"sent,omitzero"`
	// Open is the mail client's page of the message that arrived, under the client's base path.
	Open string `json:"open,omitempty"`
	// Provider is the unread account's, when it has a name people know.
	Provider string `json:"provider,omitempty"`
}

const (
	// lineRunes is how much of a line a locked screen shows (internal/push).
	lineRunes    = 120
	subjectRunes = 70
	senderRunes  = 40
)

// A question follows the line of a passed deadline, on a line of its own: no subject can write one.
const (
	askReminder = "\nVuoi che prepari un sollecito?"
	askMessage  = "\nVuoi che prepari un messaggio?"
)

var noQuestions = strings.NewReplacer(askReminder, "", askMessage, "")

// Headline is a record's words for a locked screen, where there is nothing to answer with.
func Headline(record string) string { return noQuestions.Replace(record) }

func tell(f Follow, c Case) Told {
	return Told{ID: f.ID, Case: c, Who: Name(f.Counterpart), Subject: Title(f.Subject)}
}

// about takes from the followed mail, as the server answers it, whose it is and whether a person can be
// named for not having received it. The zero message, one that could not be read, says neither.
func (t *Told) about(anchor gofermail.Message, own map[string]bool) {
	t.Own = own[gofermail.BareAddress(anchor.From.Email)]
	if t.Case != CaseUndelivered {
		return
	}
	// The report does not say which address failed.
	recipients := len(anchor.To) + len(anchor.CC) + len(anchor.BCC)
	t.Several = recipients > 1
	if !t.Own || recipients != 1 {
		t.Who = ""
	}
}

// Name is a person's name, or their address, as a message about their mail shows it.
func Name(name string) string { return short(name, senderRunes) }

// Title is a mail's subject as a message about it shows it, "" when it has none.
func Title(subject string) string { return short(subject, subjectRunes) }

// text is t in Aura's words. An account's or a mail's end leaves out who it was for: the reason needs
// the room. A mail not known to be the person's is told in words that are true whoever sent it.
func (t Told) text(now time.Time) string {
	who := cmp.Or(t.Who, "Qualcuno")
	switch t.Case {
	case CaseExpired:
		if t.Own {
			return t.line(who+" non ha ancora risposto alla tua mail ", " "+dated(t.Sent, now)+".") + askReminder
		}
		return t.line(who+" non ti ha ancora scritto dopo la mail ", " "+dated(t.Sent, now)+".") + askMessage
	case CaseAnswered:
		if t.Own {
			return t.line(who+" ha risposto alla tua mail ", ".")
		}
		if t.Subject == "" {
			return who + " ti ha scritto."
		}
		return t.line(who+" ti ha scritto: ", ".")
	case CaseUndelivered:
		if t.Several {
			return t.line("La tua mail ", " non risulta consegnata a tutti.")
		}
		if t.Who == "" {
			return t.line("La tua mail ", " non risulta consegnata.")
		}
		return t.line("La tua mail ", " a "+who+" non risulta consegnata.")
	case CaseAccountGone:
		return t.line("Non seguo più la mail ", ": il suo account di posta è stato rimosso.")
	case CaseMailGone:
		return t.line("Non trovo più la mail ", " nella posta: smetto di seguirla.")
	default:
		return "Non riesco a leggere " + t.unread() + ". Continuo a provare, ma per ora non so se qualcuno ti ha risposto."
	}
}

func (t Told) unread() string {
	switch {
	case t.Case == CaseUnreadAll:
		return "la tua posta"
	case t.Provider == "":
		return "uno dei tuoi account di posta"
	default:
		return "la tua posta " + t.Provider
	}
}

// label is what the button of a says: the first one prepares what the question offered.
func (t Told) label(a Action) string {
	if a == ActionPrepare && !t.Own {
		return "Prepara il messaggio"
	}
	return actionLabels[a]
}

// line puts the subject between before and after, in the room they leave: the cut at the end of a line
// would take what happened.
func (t Told) line(before, after string) string {
	subject := "senza oggetto"
	if t.Subject != "" {
		// The chat keeps the line under NFKC (agent.EscapePromptText), which writes "…" as three points.
		fixed := utf8.RuneCountInString(norm.NFKC.String(before + "«…»" + after))
		subject = "«" + short(t.Subject, min(subjectRunes, lineRunes-fixed+1)) + "»"
	}
	return before + subject + after
}

// short is someone else's text on one line of n characters at most, in the form the chat keeps it in:
// a ligature is counted as what it becomes there.
func short(text string, n int) string {
	return utf8cut.EllipsizeRunes(utf8cut.OneLine(norm.NFKC.String(text)), n)
}

// dated is "del 28 dicembre", with the year once that day has come round again. The text is written
// once and read at any time: "ieri" or "di lunedì" would become another day's.
func dated(sent, now time.Time) string {
	of := "del "
	if sent.Day() == 8 || sent.Day() == 11 {
		of = "dell'"
	}
	if !sent.After(now.AddDate(-1, 0, 0)) {
		return fmt.Sprintf("%s%s %d", of, dayMonth(sent), sent.Year())
	}
	return of + dayMonth(sent)
}

// pageOf is the mail client's page that opens m, "" when m does not say where it is.
func pageOf(m Message) string {
	if m.Folder == "" || m.ID == "" {
		return ""
	}
	return "/folder/" + url.PathEscape(m.Folder) + "/" + url.PathEscape(m.ID)
}
