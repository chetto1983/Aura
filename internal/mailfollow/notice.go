package mailfollow

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Outcome is what one sweep tells: Notice is what the person reads, empty when there is nothing,
// Buttons the answers it offers and Typed the same choices for a person whom no button reaches.
// Summary is the counts for the run's ledger, never a sender, a subject or an address.
type Outcome struct {
	Notice, Summary, Typed string
	Buttons                []Button
}

// Button is one answer a notice offers: its label, and the data its press carries back.
type Button struct{ Text, Data string }

// typedChoices answers a deadline notice where no button reaches: the person types the choice.
const typedChoices = "Rispondi «prepara il sollecito», «non serve più» o «rimandami tra 3 giorni»."

var actionLabels = map[Action]string{
	ActionPrepare:  "Prepara il sollecito",
	ActionDrop:     "Non serve più",
	ActionLater:    "Rimandami tra 3 giorni",
	ActionContinue: "Continua a seguirla",
}

// item is one follow-up's line in a notice, with the answers it offers.
type item struct {
	id      int64
	line    string
	actions []Action
}

// told is what one sweep has to say: an item per follow-up with news, a sentence per account it
// could not read, and the counts.
type told struct {
	items                                         []item
	outages, unread                               []string
	open, answered, undelivered, expired, removed int
}

// full is a tick that has said all it can.
func (t told) full() bool { return len(t.items) >= noticeItems }

// outcome numbers the lines when there is more than one, and each line's buttons with it.
func (t told) outcome() Outcome {
	out := Outcome{Summary: t.summary()}
	var lines []string
	for i, it := range t.items {
		line, mark := it.line, ""
		if len(t.items) > 1 {
			n := strconv.Itoa(i + 1)
			line, mark = n+". "+line, n+" · "
		}
		lines = append(lines, line)
		for _, a := range it.actions {
			out.Buttons = append(out.Buttons, Button{Text: mark + actionLabels[a], Data: AnswerData(it.id, a)})
		}
	}
	var parts []string
	for _, part := range [][]string{lines, t.outages} {
		if len(part) > 0 {
			parts = append(parts, strings.Join(part, "\n"))
		}
	}
	out.Notice = strings.Join(parts, "\n\n")
	if t.expired > 0 {
		out.Typed = typedChoices
	}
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
