package mailfollow

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Outcome is what one sweep tells. Notice is the words a channel sends, empty when there is nothing,
// and Buttons the answers it offers. Record is the same words as the conversation keeps them, and Told
// what they say, from which the cockpit draws them. Summary is the counts for the run's ledger, never
// a sender, a subject or an address.
type Outcome struct {
	Notice, Record, Summary string
	Buttons                 []Button
	Told                    []Told
}

// Button is one answer a notice offers: its label, and the data its press carries back.
type Button struct{ Text, Data string }

var actionLabels = map[Action]string{
	ActionPrepare:  "Prepara il sollecito",
	ActionLater:    "Ricordamelo tra 3 giorni",
	ActionDrop:     "Non serve più",
	ActionContinue: "Continua a seguirla",
}

// offered is the answers to each case, in the order they show.
var offered = map[Case][]Action{
	CaseExpired:     {ActionPrepare, ActionLater, ActionDrop},
	CaseAnswered:    {ActionContinue},
	CaseUndelivered: {ActionContinue},
}

// told is what one sweep has to say: the follow-ups with news, the mail it could not read, and the
// counts.
type told struct {
	items, outages                                []Told
	unread                                        []string
	open, answered, undelivered, expired, removed int
}

// full is a tick that has said all it can.
func (t told) full() bool { return len(t.items) >= noticeItems }

// outcome numbers a notice's follow-ups when there is more than one, and their buttons with them: a
// channel shows every button under the whole text. The record needs no numbers.
func (t told) outcome(now time.Time) Outcome {
	out := Outcome{Summary: t.summary(), Told: slices.Concat(t.items, t.outages)}
	var notice, record []string
	for i, it := range out.Told {
		text, number, mark := it.text(now), "", ""
		if len(t.items) > 1 && i < len(t.items) {
			n := strconv.Itoa(i + 1)
			number, mark = n+". ", n+" · "
		}
		notice, record = append(notice, number+text), append(record, text)
		for _, a := range offered[it.Case] {
			out.Buttons = append(out.Buttons, Button{Text: mark + actionLabels[a], Data: AnswerData(it.ID, a)})
		}
	}
	out.Notice, out.Record = strings.Join(notice, "\n\n"), strings.Join(record, "\n\n")
	return out
}

func (t told) summary() string {
	unread := "none"
	if len(t.unread) > 0 {
		slices.Sort(t.unread)
		unread = strings.Join(slices.Compact(t.unread), ",")
	}
	s := fmt.Sprintf("open=%d answered=%d removed=%d", t.open, t.answered, t.removed)
	if t.expired > 0 {
		s += fmt.Sprintf(" expired=%d", t.expired)
	}
	if t.undelivered > 0 {
		s += fmt.Sprintf(" undelivered=%d", t.undelivered)
	}
	return s + " unread=" + unread
}
