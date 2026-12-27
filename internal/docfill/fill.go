// Package docfill says what a paper is from its text: values it is sure of, and guesses for a person
// to take. It asks the decision model only what the text does not settle, with the questions and
// thresholds measured in spikes/documents-fill/FINDINGS.md, "To build". It reads and writes nothing.
package docfill

import (
	"context"
	"slices"
	"strings"

	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/locale"
)

// stateRunes is how much of a paper's beginning is read, and sent when the model is a hosted one.
const stateRunes = 4000

// maxGuesses is how many guesses a field shows.
const maxGuesses = 3

// Asker puts questions about one state to the decision model, in one request, and answers them in order.
type Asker interface {
	Ask(ctx context.Context, state string, qs []decide.Question) ([]decide.Answer, error)
}

// Paper is what is known of a document before it is filled.
type Paper struct {
	FileName    string
	Text        string
	HeaderPairs []string
	// Held are the fields that have a value already: nothing is asked or said about them.
	Held []string
}

// Name is an entry of a person's list. Without an ID it is on no list yet.
type Name struct{ ID, Name string }

// Lists are the person's own: Types as Types gives them, and Own the names papers are made out to.
type Lists struct {
	Types          []Name
	Correspondents []Name
	Tags           []Name
	Own            []string
	Language       locale.Lang
}

// Thresholds are the probabilities from which an answer is a value. Below, it is a guess.
type Thresholds struct{ Type, Date float64 }

// Measured are the spike's thresholds, the same for every decision model.
var Measured = Thresholds{Type: 0.8, Date: 0.5}

// Found is what a paper says about one field: Name for a label field, Date for the date.
type Found struct {
	Field    string
	Name     Name
	Date     string
	ByModel  bool
	Evidence string
}

// Result holds the fields that are sure, and for the others the guesses, best first.
type Result struct{ Values, Guesses []Found }

// step is one question about a paper: what its answer gives, and what the text alone gives when the
// model does not answer.
type step struct {
	question decide.Question
	answered func(decide.Answer) Result
	unasked  func() Result
}

func (r *Result) add(found Result) {
	r.Values = append(r.Values, found.Values...)
	r.Guesses = append(r.Guesses, found.Guesses...)
}

// Recognise reads one paper. asker is nil when the model is off. An error is the asker's, and comes
// with what the text gives without a model.
func Recognise(ctx context.Context, asker Asker, th Thresholds, p Paper, l Lists) (Result, error) {
	cut := stateEnd(p.Text)
	state := p.Text[:cut]
	if strings.TrimSpace(state) == "" {
		return Result{}, nil
	}
	var out Result
	var steps []step
	if len(l.Types) > 0 && !slices.Contains(p.Held, docfields.FieldType) {
		steps = append(steps, typeStep(state, l, th.Type))
	}
	var dates []writtenDate
	if !slices.Contains(p.Held, docfields.FieldDocumentDate) {
		dates = datesIn(p.Text, cut)
	}
	if date, cued := cuedDate(dates); cued {
		out.Values = append(out.Values, date.found())
	} else if len(dates) > 0 {
		steps = append(steps, dateStep(dates, th.Date))
	}
	if len(steps) == 0 {
		return out, nil
	}
	answers, err := ask(ctx, asker, state, steps)
	for i, s := range steps {
		if answers == nil {
			out.add(s.unasked())
		} else {
			out.add(s.answered(answers[i]))
		}
	}
	return out, err
}

// Sample is an invented paper that asks both questions, for trying a service again without anybody's.
const Sample = "Falegnameria Brentasole S.r.l.\nDocumento di trasporto\nD.D.T. n. 31 del 22/04/2026\n\n" +
	"Destinatario: Agriturismo Valle Fonda\n\nSedia in faggio pz 6\nTavolo in rovere pz 1"

// TryService asks about Sample and returns the asker's error: only whether it answers matters.
func TryService(ctx context.Context, asker Asker) error {
	_, err := Recognise(ctx, asker, Measured, Paper{Text: Sample},
		Lists{Types: Types(nil, nil, locale.LangIT), Language: locale.LangIT})
	return err
}

// ask puts the steps' questions in one request. No answers and no error is a model that is off.
func ask(ctx context.Context, asker Asker, state string, steps []step) ([]decide.Answer, error) {
	if asker == nil {
		return nil, nil
	}
	questions := make([]decide.Question, 0, len(steps))
	for _, s := range steps {
		questions = append(questions, s.question)
	}
	answers, err := asker.Ask(ctx, state, questions)
	if err != nil {
		return nil, err
	}
	return answers, nil
}

// stateEnd is where the first stateRunes characters of text end, in bytes.
func stateEnd(text string) int {
	n := 0
	for i := range text {
		if n == stateRunes {
			return i
		}
		n++
	}
	return len(text)
}
