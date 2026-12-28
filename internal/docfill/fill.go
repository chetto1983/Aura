// Package docfill says what a paper is from its text: values it is sure of, and guesses for a person
// to take. It asks the decision model only what the text does not settle, with the questions and
// thresholds measured in spikes/documents-fill/FINDINGS.md, "To build", and the person's chat model what
// is empty after it. It reads and writes nothing.
package docfill

import (
	"context"
	"fmt"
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

// read is the paper's text and where the beginning that is read of it ends, in bytes.
func (p Paper) read() (text string, cut int) {
	text = composed(p.Text)
	return text, stateEnd(text)
}

func (p Paper) open(field string) bool { return !slices.Contains(p.Held, field) }

// Name is an entry of a person's list. Without an ID it is on no list yet.
type Name struct{ ID, Name string }

// Lists are the person's own: Types as Types gives them, and Own the names papers are made out to, as
// OwnNames gives them.
type Lists struct {
	Types []Name
	// Correspondents are the ones the person made or confirmed: a paper that names one is not asked about.
	Correspondents []Name
	// Tags are the ones to ask this paper about, each a question of its own.
	Tags     []Name
	Own      Own
	Language locale.Lang
}

// Thresholds are the probabilities from which an answer is a value. Below, it is a guess.
//
// Sender is for the piece of text that names the other party, Issuer for who issued a paper that
// writes two own names.
type Thresholds struct{ Type, Sender, Issuer, Date, Tag float64 }

// Measured are the spike's thresholds, the same for every decision model.
var Measured = Thresholds{Type: 0.8, Sender: 0.4, Issuer: 0.5, Date: 0.5, Tag: 0.8}

// Found is what a paper says about one field: Name for a label field, Date for the date.
type Found struct {
	Field    string
	Name     Name
	Date     string
	ByModel  bool
	Evidence string
}

// Result holds the fields that are sure, and for the others the guesses, best first.
type Result struct {
	Values, Guesses []Found
	// Answered are the fields a model answered about, and Unasked those it could not be asked about: what
	// was known of them stands. The text alone settles any other.
	Answered, Unasked []string
	// OnlyTagsLeft says that the fields were answered, and that a request about the tags failed.
	OnlyTagsLeft bool
}

// step is one question about a field of a paper: what its answer gives, and what the text alone gives when
// the model does not answer.
type step struct {
	field    string
	question decide.Question
	answered func(decide.Answer) Result
	unasked  func() Result
}

func (r *Result) add(found Result) {
	r.Values = append(r.Values, found.Values...)
	r.Guesses = append(r.Guesses, found.Guesses...)
}

// Recognise reads one paper: its fields first, then its tags apart, so that a slow model that does not get
// through many tags has answered for the fields. asker is nil when the model is off. An error is the
// asker's, and comes with what the text gives without a model.
func Recognise(ctx context.Context, asker Asker, th Thresholds, p Paper, l Lists) (Result, error) {
	text, cut := p.read()
	state := text[:cut]
	if strings.TrimSpace(state) == "" {
		// There is nothing to ask about, and nothing to take back.
		return Result{Unasked: []string{docfields.FieldType, docfields.FieldCounterparty, docfields.FieldDocumentDate, docfields.FieldTag}}, nil
	}
	var out Result
	var steps []step
	if len(l.Types) > 0 && p.open(docfields.FieldType) {
		steps = append(steps, typeStep(state, l, th.Type))
	}
	var dates []writtenDate
	if p.open(docfields.FieldDocumentDate) {
		dates = datesIn(text, cut)
	}
	if date, cued := cuedDate(dates); cued {
		out.Values = append(out.Values, date.found())
	} else if len(dates) > 0 {
		steps = append(steps, dateStep(dates, th.Date))
	}
	// A request carries one text, and the sender's question has its own when an own name is written in
	// more than one way: it goes first then, because what it answers may need one question more.
	first, later := state, []step(nil)
	if p.open(docfields.FieldCounterparty) {
		from := readSender(state, l.Own)
		if known, found := from.known(l.Correspondents, l.Own); found {
			out.Values = append(out.Values, known)
		} else if from.asks() {
			if from.state != state {
				first, steps, later = from.state, nil, steps
			}
			steps = append(steps, from.step(th, func(next step) { later = append(later, next) }))
		} else if len(from.pieces) > 0 {
			// Without an own name there is no other party to tell.
			out.Unasked = append(out.Unasked, docfields.FieldCounterparty)
		}
	}
	// Nothing more is asked about a paper whose request failed.
	err := out.ask(ctx, asker, first, steps)
	if err != nil {
		asker = nil
	}
	if failed := out.ask(ctx, asker, state, later); failed != nil {
		err, asker = failed, nil
	}
	if failed := out.askTags(ctx, asker, state, l.Tags, th.Tag); failed != nil {
		err, out.OnlyTagsLeft = failed, true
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

// ask puts the steps' questions in one request and adds what they give. asker is nil when there is no
// model to ask.
func (r *Result) ask(ctx context.Context, asker Asker, state string, steps []step) error {
	var answers []decide.Answer
	var err error
	if asker != nil && len(steps) > 0 {
		questions := make([]decide.Question, 0, len(steps))
		for _, s := range steps {
			questions = append(questions, s.question)
		}
		answers, err = asker.Ask(ctx, state, questions)
	}
	for i, s := range steps {
		if asker == nil || err != nil {
			r.Unasked = append(r.Unasked, s.field)
			r.add(s.unasked())
			continue
		}
		r.Answered = append(r.Answered, s.field)
		r.add(s.answered(answers[i]))
	}
	return err
}

// tagsPerRequest keeps a request about tags within what a slow model answers in time: on four threads of
// a laptop one tag takes 6.7 s (spikes/documents-fill/FINDINGS.md, "Time and calls").
const tagsPerRequest = 10

// askTags asks about each tag by its name, yes or no. Without a model the text alone says nothing of them,
// and when a request fails nothing is said of any.
func (r *Result) askTags(ctx context.Context, asker Asker, state string, tags []Name, sure float64) error {
	if len(tags) == 0 {
		return nil
	}
	said := make([]scored, 0, len(tags))
	for some := range slices.Chunk(tags, tagsPerRequest) {
		if asker == nil {
			r.Unasked = append(r.Unasked, docfields.FieldTag)
			return nil
		}
		questions := make([]decide.Question, 0, len(some))
		for _, tag := range some {
			questions = append(questions, decide.Question{Instructions: fmt.Sprintf(tagInstructions, tag.Name), YesNo: true})
		}
		answers, err := asker.Ask(ctx, state, questions)
		if err != nil {
			r.Unasked = append(r.Unasked, docfields.FieldTag)
			return err
		}
		for _, answer := range answers {
			said = append(said, scored{at: len(said), p: answer.Yes})
		}
	}
	r.Answered = append(r.Answered, docfields.FieldTag)
	bestFirst(said)
	guesses := 0
	for _, s := range said {
		found := Found{Field: docfields.FieldTag, Name: tags[s.at], ByModel: true, Evidence: s.evidence()}
		if s.p >= sure {
			r.Values = append(r.Values, found)
		} else if s.p > likely && guesses < maxGuesses {
			r.Guesses, guesses = append(r.Guesses, found), guesses+1
		}
	}
	return nil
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
