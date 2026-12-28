package docfill

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/locale"
)

// scripted answers each question by its instructions and keeps what it was asked.
type scripted struct {
	answers map[string]map[string]float64
	err     error
	states  []string
	asked   []decide.Question
}

func (s *scripted) Ask(_ context.Context, state string, qs []decide.Question) ([]decide.Answer, error) {
	s.states, s.asked = append(s.states, state), append(s.asked, qs...)
	if s.err != nil {
		return nil, s.err
	}
	out := make([]decide.Answer, 0, len(qs))
	for _, q := range qs {
		out = append(out, decide.Answer{Probabilities: s.answers[q.Instructions]})
	}
	return out, nil
}

func italian() Lists { return Lists{Types: Types(nil, nil, locale.LangIT), Language: locale.LangIT} }

func namesOf(types []Name) []string {
	out := make([]string, 0, len(types))
	for _, t := range types {
		out = append(out, t.Name)
	}
	return out
}

func datesOf(found []Found) []string {
	var out []string
	for _, f := range of(found, docfields.FieldDocumentDate) {
		out = append(out, f.Date)
	}
	return out
}

func TestAPaperWithNoTextAsksNothing(t *testing.T) {
	for _, text := range []string{"", " \n\t ", "\u00a0\u00a0", strings.Repeat(" ", 5000) + "Fattura"} {
		asker := &scripted{}

		got, err := Recognise(t.Context(), asker, Measured, Paper{Text: text}, italian())

		require.NoError(t, err)
		assert.Empty(t, asker.states)
		assert.Empty(t, append(got.Values, got.Guesses...))
	}
}

func TestAVeryLongPaperSendsItsFirstFourThousandCharacters(t *testing.T) {
	asker := &scripted{err: errors.New("down")}

	_, err := Recognise(t.Context(), asker, Measured, Paper{Text: strings.Repeat("è", 300_000)}, italian())

	require.Error(t, err)
	require.Len(t, asker.states, 1)
	assert.Equal(t, 4000, utf8.RuneCountInString(asker.states[0]))
	assert.True(t, utf8.ValidString(asker.states[0]))
}

func TestTheThresholdsAreTheMeasuredOnes(t *testing.T) {
	for name, c := range map[string]struct {
		kind, date           float64
		typeSure, dateIsSure bool
	}{
		"just sure":     {0.8, 0.5, true, true},
		"just not sure": {0.7999, 0.4999, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			asker := &scripted{answers: map[string]map[string]float64{
				typeInstructions: {"Polizza": c.kind, "Contratto": 1 - c.kind, "Nessuno di questi": 0},
				dateInstructions: {"2026-01-15": c.date, "2027-01-15": 1 - c.date - 0.01, "none": 0.01},
			}}

			got, err := Recognise(t.Context(), asker, Measured,
				Paper{Text: "Polizza dal 15/01/2026 al 15/01/2027"}, italian())

			require.NoError(t, err)
			assert.Len(t, of(got.Values, docfields.FieldType), map[bool]int{true: 1}[c.typeSure])
			assert.Len(t, of(got.Values, docfields.FieldDocumentDate), map[bool]int{true: 1}[c.dateIsSure])
			assert.Len(t, of(got.Guesses, docfields.FieldType), map[bool]int{false: 1}[c.typeSure])
			assert.Len(t, of(got.Guesses, docfields.FieldDocumentDate), map[bool]int{false: 2}[c.dateIsSure])
		})
	}
}

// The first choice is wrong on payslips (the day of hiring), so the dates are offered, the likeliest
// first and at most three.
func TestAnUnsureDateOffersTheLikeliestThree(t *testing.T) {
	asker := &scripted{answers: map[string]map[string]float64{
		typeInstructions: {"Busta paga": 0.9},
		dateInstructions: {"2021-03-01": 0.1, "2026-02-10": 0.3, "2026-01-31": 0.2, "2026-02-01": 0.05, "none": 0.35},
	}}

	got, err := Recognise(t.Context(), asker, Measured,
		Paper{Text: "Assunto il 01/03/2021\nPagato il 10/02/2026\nal 31/01/2026\ndal 01/02/2026"}, italian())

	require.NoError(t, err)
	assert.Equal(t, []string{"2026-02-10", "2026-01-31", "2021-03-01"}, datesOf(got.Guesses))
}

func TestTheCueWordWinsAndAsksNothingAboutTheDate(t *testing.T) {
	asker := &scripted{answers: map[string]map[string]float64{typeInstructions: {"Fattura": 0.9}}}

	got, err := Recognise(t.Context(), asker, Measured,
		Paper{Text: "Scadenza 30/06/2026\nData fattura: 14/04/2026"}, italian())

	require.NoError(t, err)
	require.Len(t, asker.asked, 1)
	assert.Equal(t, typeInstructions, asker.asked[0].Instructions)
	assert.Equal(t, []string{"2026-04-14"}, datesOf(got.Values))
	assert.False(t, of(got.Values, docfields.FieldDocumentDate)[0].ByModel)
}

func TestAPersonWithoutTypesIsAskedTheDateAlone(t *testing.T) {
	asker := &scripted{answers: map[string]map[string]float64{dateInstructions: {"2026-04-22": 0.9, "none": 0.1}}}

	got, err := Recognise(t.Context(), asker, Measured, Paper{Text: "D.D.T. n. 31 del 22/04/2026"}, Lists{})
	require.NoError(t, err)
	assert.Len(t, asker.asked, 1)
	assert.Equal(t, []string{"2026-04-22"}, datesOf(got.Values))

	nothing := &scripted{}
	got, err = Recognise(t.Context(), nothing, Measured, Paper{Text: "due vasi nuovi"}, Lists{})
	require.NoError(t, err)
	assert.Empty(t, nothing.states, "with nothing to ask there is no request")
	assert.Empty(t, got)
}

// Without the model the cue word still counts, and what stands in the text is offered: the type
// written first, and the dates in their order.
func TestWithoutTheModelTheTextAloneIsRead(t *testing.T) {
	text := "Ricevute di Marzo\nBUSTA  PAGA e fattura allegata\nal 31/01/2026, dal 01/01/2026, il 5/2/2026 e il 6/2/2026"
	down := errors.New("connection refused")
	for name, asker := range map[string]Asker{"off": nil, "down": &scripted{err: down}} {
		t.Run(name, func(t *testing.T) {
			got, err := Recognise(t.Context(), asker, Measured, Paper{Text: text}, italian())

			if asker == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, down)
			}
			assert.Empty(t, got.Values)
			types := of(got.Guesses, docfields.FieldType)
			require.Len(t, types, 1)
			assert.Equal(t, "Busta paga", types[0].Name.Name)
			assert.False(t, types[0].ByModel)
			assert.Equal(t, []string{"2026-01-31", "2026-01-01", "2026-02-05"}, datesOf(got.Guesses))
		})
	}
	got, err := Recognise(t.Context(), nil, Measured, Paper{Text: "Borgosile, 8 aprile 2026"}, italian())
	require.NoError(t, err)
	assert.Equal(t, []string{"2026-04-08"}, datesOf(got.Values))
	assert.Empty(t, got.Guesses)
}

// What a rule or the person has already given is not asked again.
func TestAHeldFieldIsNotAsked(t *testing.T) {
	text := "Fattura\nD.D.T. n. 31 del 22/04/2026"
	for name, c := range map[string]struct {
		text  string
		held  []string
		asked []string
	}{
		"the type":           {text, []string{docfields.FieldType}, []string{dateInstructions}},
		"the date":           {text, []string{docfields.FieldDocumentDate, docfields.FieldTag}, []string{typeInstructions}},
		"both":               {text, []string{docfields.FieldType, docfields.FieldDocumentDate}, nil},
		"both, with its cue": {"Data: 22/04/2026", []string{docfields.FieldType, docfields.FieldDocumentDate}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			asker := &scripted{}

			got, err := Recognise(t.Context(), asker, Measured, Paper{Text: c.text, Held: c.held}, italian())

			require.NoError(t, err)
			var asked []string
			for _, q := range asker.asked {
				asked = append(asked, q.Instructions)
			}
			assert.Equal(t, c.asked, asked)
			for _, field := range c.held {
				assert.Empty(t, of(append(got.Values, got.Guesses...), field))
			}
		})
	}
}

// The sample stands for a paper when a service is tried again, so it asks what a paper asks.
func TestTheSampleAsksBothQuestions(t *testing.T) {
	asker := &scripted{}

	require.NoError(t, TryService(t.Context(), asker))
	assert.Len(t, asker.asked, 2)
	assert.Equal(t, []string{Sample}, asker.states)

	down := errors.New("down")
	assert.ErrorIs(t, TryService(t.Context(), &scripted{err: down}), down)
}

func TestTypesAreTheStartingOnesAndThePersonsOwn(t *testing.T) {
	assert.Equal(t, []string{"Fattura", "Ricevuta", "Preventivo", //nolint:misspell // Italian "preventivo" (quote), not "prevention".
		"Documento di trasporto", "Contratto", "Busta paga",
		"Estratto conto", "Polizza", "Lettera", "Manuale", "Referto medico", "Modulo fiscale"}, namesOf(Types(nil, nil, locale.LangIT)))
	assert.Equal(t, "Invoice", Types(nil, nil, locale.LangEN)[0].Name)
	assert.Len(t, Types(nil, nil, locale.LangEN), 12)

	own := []Name{{ID: "1", Name: "bolletta"}, {ID: "2", Name: "FATTURA"}, {ID: "3", Name: "Nessuno di questi"}}
	got := Types(own, []string{"polizza"}, locale.LangIT)
	assert.Equal(t, Name{ID: "2", Name: "FATTURA"}, got[0], "a starting type the person has is theirs, spelled their way")
	assert.Equal(t, Name{ID: "1", Name: "bolletta"}, got[len(got)-1])
	assert.Len(t, got, 12, "one more of theirs, one they removed")
	assert.NotContains(t, namesOf(got), "Polizza")
	assert.NotContains(t, namesOf(got), "Nessuno di questi", "it is the answer for none")
	assert.Empty(t, got[1].ID, "a starting type on no list yet has no label")
}

// The person changed the language of their profile: what they have, or removed, under the other
// name is the same type.
func TestAStartingTypeIsOneInBothLanguages(t *testing.T) {
	got := Types([]Name{{ID: "1", Name: "Fattura"}}, []string{"polizza"}, locale.LangEN)

	assert.Equal(t, Name{ID: "1", Name: "Fattura"}, got[0])
	assert.NotContains(t, namesOf(got), "Invoice")
	assert.NotContains(t, namesOf(got), "Insurance policy")
	assert.Len(t, got, 11)
}

func TestAnEnglishPersonIsAskedInEnglish(t *testing.T) {
	asker := &scripted{answers: map[string]map[string]float64{typeInstructions: {"Invoice": 0.95, "None of these": 0.05}}}

	got, err := Recognise(t.Context(), asker, Measured, Paper{Text: "Invoice no. 7"},
		Lists{Types: Types(nil, nil, locale.LangEN), Language: locale.LangEN})

	require.NoError(t, err)
	options := asker.asked[0].Options
	assert.Equal(t, decide.Option{Name: "None of these", Description: "A different kind of document."}, options[len(options)-1])
	assert.Equal(t, "Invoice", of(got.Values, docfields.FieldType)[0].Name.Name)
}

func TestAPaperWithFortyDatesOffersTwenty(t *testing.T) {
	var text strings.Builder
	for i := range 40 {
		fmt.Fprintf(&text, "riga %d del %02d/%02d/2026\n", i, i%28+1, i/28+1)
	}
	asker := &scripted{err: errors.New("down")}

	_, err := Recognise(t.Context(), asker, Measured, Paper{Text: text.String()}, italian())

	require.Error(t, err)
	require.Len(t, asker.asked, 2)
	options := asker.asked[1].Options
	assert.Len(t, options, 21)
	assert.Equal(t, "2026-01-01", options[0].Name)
	assert.Equal(t, decide.Option{Name: "none", Description: "None of these is the date of the document itself."}, options[20])
}
