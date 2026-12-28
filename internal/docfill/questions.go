package docfill

import (
	"slices"
	"strconv"

	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/locale"
)

// The questions are the spike's, word for word: a changed word is another measurement
// (spikes/documents-fill/FINDINGS.md, "To build"). The English option for none was not measured.
const (
	typeInstructions   = "Which kind of document is this? Choose the option whose description fits the document as a whole."
	senderInstructions = "The archive belongs to «%s». Each option is a piece of text taken from the top of this document. Which one " +
		"names the other party: the firm, office or person that issued the document or, when «%s» issued it, the one " +
		"it is addressed to?"
	issuerInstructions = "Who issued this document?"
	dateInstructions   = "Each option is a date written in this document, with the words around it. Which one is the date of the document " +
		"itself: the day it was issued, written or signed or, for an account statement, the day its period closes? A due " +
		"date, the start of a period and the date of another document it cites are not."
	tagInstructions = "Should this document carry the tag '%s'?"
)

// likely is the probability a tag needs to be a guess: more likely than not. The other fields show their
// best option whatever it has, but a tag is asked about alone, and most papers carry none.
const likely = 0.5

var (
	senderNone = decide.Option{Name: "none", Description: "The other party is not named."}
	issuerNone = decide.Option{Name: "none", Description: "Somebody else."}
	dateNone   = decide.Option{Name: "none", Description: "None of these is the date of the document itself."}
	typeNone   = map[locale.Lang]decide.Option{
		locale.LangIT: {Name: "Nessuno di questi", Description: "Un altro tipo di documento."},
		locale.LangEN: {Name: "None of these", Description: "A different kind of document."},
	}
)

// scored is one of the options with the probability the model gave it.
type scored struct {
	at int
	p  float64
}

// evidence is how sure the model was, as the history keeps it.
func (s scored) evidence() string { return strconv.FormatFloat(s.p, 'f', 2, 64) }

// ranked orders the options by their probability, as the server gave it and not rescaled without
// "none". A tie keeps the order asked.
func ranked(options []decide.Option, answer decide.Answer) []scored {
	out := make([]scored, 0, len(options))
	for i, option := range options {
		out = append(out, scored{at: i, p: answer.Probabilities[option.Name]})
	}
	bestFirst(out)
	return out
}

func bestFirst(out []scored) {
	slices.SortStableFunc(out, func(a, b scored) int {
		switch {
		case a.p > b.p:
			return -1
		case a.p < b.p:
			return 1
		}
		return 0
	})
}

func typeStep(state string, l Lists, sure float64) step {
	options := make([]decide.Option, 0, len(l.Types)+1)
	for _, t := range l.Types {
		options = append(options, decide.Option{Name: t.Name})
	}
	return step{
		field:    docfields.FieldType,
		question: decide.Question{Instructions: typeInstructions, Options: append(slices.Clone(options), noneOfTypes(l.Language))},
		answered: func(answer decide.Answer) Result {
			best := ranked(options, answer)[0]
			found := []Found{{Field: docfields.FieldType, Name: l.Types[best.at], ByModel: true, Evidence: best.evidence()}}
			if best.p >= sure {
				return Result{Values: found}
			}
			return Result{Guesses: found}
		},
		unasked: func() Result {
			name, written := typeInText(l.Types, state)
			if !written {
				return Result{}
			}
			return Result{Guesses: []Found{{Field: docfields.FieldType, Name: name}}}
		},
	}
}

func dateStep(dates []writtenDate, sure float64) step {
	options := dateOptions(dates)
	return step{
		field:    docfields.FieldDocumentDate,
		question: decide.Question{Instructions: dateInstructions, Options: append(slices.Clone(options), dateNone)},
		answered: func(answer decide.Answer) Result {
			best := ranked(options, answer)
			found := make([]Found, 0, maxGuesses)
			for _, s := range best[:min(maxGuesses, len(best))] {
				found = append(found, Found{Field: docfields.FieldDocumentDate, Date: options[s.at].Name, ByModel: true, Evidence: s.evidence()})
			}
			if best[0].p >= sure {
				return Result{Values: found[:1]}
			}
			return Result{Guesses: found}
		},
		unasked: func() Result {
			var out Result
			for _, option := range options[:min(maxGuesses, len(options))] {
				out.Guesses = append(out.Guesses, Found{Field: docfields.FieldDocumentDate, Date: option.Name, Evidence: option.Description})
			}
			return out
		},
	}
}
