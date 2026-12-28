package docfill

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/docfields/names"
)

// sender is what a paper's text says about who it is from, before anything is asked. The other
// party is the correspondent: who issued the paper or, when the person did, who it is addressed to.
type sender struct {
	pieces []string
	// firms are the own firms the paper writes, in order, and sides counts them and the person.
	firms []string
	sides int
	// owner is the one own name the question names, and state the text with every own name written so.
	// Told of several, the model names the wrong party.
	owner, state string
}

func readSender(text string, own Own) sender {
	patterns := own.patterns()
	s := sender{pieces: piecesOf(text, patterns), firms: own.firmsIn(text, patterns), state: text}
	s.sides = len(s.firms)
	if patterns.person != nil {
		if at, _ := patterns.person.Next(text, 0); at >= 0 {
			s.sides++
		}
	}
	switch {
	case len(s.firms) > 0:
		s.owner = s.firms[0]
	case own.Person != "":
		s.owner = own.Person
	case len(own.Firms) > 0:
		s.owner = own.Firms[0]
	}
	if patterns.any != nil {
		s.state = strings.Join(patterns.any.Split(text), s.owner)
	}
	return s
}

// known is the correspondent of the person's list written first in the pieces, the longer one when
// two start together. An own firm on the list is not looked for.
func (s sender) known(correspondents []Name, own Own) (Found, bool) {
	top := names.Core(strings.Join(s.pieces, "\n"))
	best, at, length := -1, 0, 0
	for i, c := range correspondents {
		core := names.Core(c.Name)
		where := names.Index(top, core)
		if where >= 0 && (best < 0 || where < at || where == at && len(core) > length) && !own.isFirm(c.Name) {
			best, at, length = i, where, len(core)
		}
	}
	if best < 0 {
		return Found{}, false
	}
	return Found{Field: docfields.FieldCounterparty, Name: correspondents[best]}, true
}

// asks reports whether there is a question: a piece to choose, and an own name to tell apart.
func (s sender) asks() bool { return len(s.pieces) > 0 && s.owner != "" }

func correspondent(name string, sure float64) []Found {
	return []Found{{Field: docfields.FieldCounterparty, Name: Name{Name: name}, ByModel: true, Evidence: scored{p: sure}.evidence()}}
}

// step asks which piece is the other party. then receives the second question, who issued the paper,
// of a paper that writes two own names and may be between them.
func (s sender) step(th Thresholds, then func(step)) step {
	options := make([]decide.Option, 0, len(s.pieces)+1)
	for i, piece := range s.pieces {
		options = append(options, decide.Option{Name: strconv.Itoa(i + 1), Description: piece})
	}
	return step{
		field: docfields.FieldCounterparty,
		questions: []decide.Question{{Instructions: fmt.Sprintf(senderInstructions, s.owner, s.owner),
			Options: append(slices.Clone(options), senderNone)}},
		answered: func(answers []decide.Answer) Result {
			best, none := ranked(options, answers[0])[0], answers[0].Probabilities[senderNone.Name]
			name, ok := cleanName(s.pieces[best.at])
			switch {
			case len(s.firms) > 0 && none > best.p && s.sides > 1:
				return Result{Values: correspondent(s.firms[0], none)}
			case len(s.firms) > 0 && none > best.p:
				// One own name and nobody else: a notice of that firm, or a sender who is only a logo.
				return Result{Guesses: correspondent(s.firms[0], none)}
			case !ok:
				return Result{}
			case len(s.firms) > 0 && s.sides > 1:
				then(s.issuerStep(name, best.p, th.Issuer))
				return Result{}
			case best.p >= th.Sender:
				return Result{Values: correspondent(name, best.p)}
			case none > best.p:
				return Result{}
			}
			return Result{Guesses: correspondent(name, best.p)}
		},
		unasked: func() Result { return Result{} },
	}
}

// issuerStep asks whether name, the piece chosen with probability p, issued the paper or an own firm did.
func (s sender) issuerStep(name string, p, sure float64) step {
	options := []decide.Option{{Name: name}}
	for _, firm := range s.firms {
		options = append(options, decide.Option{Name: firm})
	}
	guess := func() Result { return Result{Guesses: correspondent(name, p)} }
	return step{
		field:     docfields.FieldCounterparty,
		questions: []decide.Question{{Instructions: issuerInstructions, Options: append(slices.Clone(options), issuerNone)}},
		answered: func(answers []decide.Answer) Result {
			best := ranked(options, answers[0])[0]
			switch {
			case best.p < sure:
				return guess()
			case best.at == 0:
				return Result{Values: correspondent(name, best.p)}
			}
			return Result{Values: correspondent(s.firms[0], best.p)}
		},
		unasked: guess,
	}
}
