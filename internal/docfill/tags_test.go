package docfill

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/docfields"
)

// yesTo answers each tag's question with its probability, and no other question.
type yesTo struct {
	tags     map[string]float64
	err      error
	requests [][]decide.Question
	states   []string
}

func (y *yesTo) Ask(_ context.Context, state string, qs []decide.Question) ([]decide.Answer, error) {
	y.requests, y.states = append(y.requests, qs), append(y.states, state)
	if y.err != nil {
		return nil, y.err
	}
	out := make([]decide.Answer, len(qs))
	for i, q := range qs {
		for tag, p := range y.tags {
			if q.Instructions == fmt.Sprintf("Should this document carry the tag '%s'?", tag) && q.YesNo && q.Options == nil {
				out[i] = decide.Answer{Yes: p}
			}
		}
	}
	return out, nil
}

func tagged(names ...string) []Name {
	out := make([]Name, 0, len(names))
	for _, name := range names {
		out = append(out, Name{ID: "id-" + name, Name: name})
	}
	return out
}

// Sure from 0.8, a guess when more likely than not, three guesses at most and the likeliest first.
func TestATagIsPutWhenItsAnswerIsSure(t *testing.T) {
	asker := &yesTo{tags: map[string]float64{"Furgone": 0.8, "Urgente": 0.93, "Casa": 0.03, "Mare": 0.5, "Banca": 0.51, "Auto": 0.7999, "Figli": 0.6, "Orto": 0.55}}

	got, err := Recognise(t.Context(), asker, Measured, Paper{Text: "Officina"},
		Lists{Tags: tagged("Furgone", "Urgente", "Casa", "Mare", "Banca", "Auto", "Figli", "Orto")})

	require.NoError(t, err)
	require.Len(t, asker.requests, 1)
	assert.Equal(t, []string{"Urgente", "Furgone"}, namesFound(got.Values))
	assert.Equal(t, []string{"Auto", "Figli", "Orto"}, namesFound(got.Guesses))
	assert.Equal(t, Found{Field: docfields.FieldTag, Name: Name{ID: "id-Urgente", Name: "Urgente"}, ByModel: true, Evidence: "0.93"}, got.Values[0])
	assert.Equal(t, []string{docfields.FieldTag}, got.Answered)
}

func TestTheTagsGoWithTheQuestionsOfTheSameText(t *testing.T) {
	asker, lists := answeringAll(), italian()
	lists.Own, lists.Tags = theOwner, tagged("Furgone", "Urgente")
	got, err := Recognise(t.Context(), asker, Measured, Paper{Text: twoOwnNames}, lists)
	require.NoError(t, err)
	require.Len(t, asker.states, 2, "no request more than without tags")
	assert.Equal(t, twoOwnNames, asker.states[1])
	assert.Len(t, asker.asked, 6)
	assert.Len(t, got.Values, 3)

	nothing := &yesTo{}
	_, err = Recognise(t.Context(), nothing, Measured, Paper{Text: "due vasi"}, Lists{})
	require.NoError(t, err)
	assert.Empty(t, nothing.requests, "no tags, no question")
}

// What was asked and what could not be is said apart: it decides what becomes of what was known before.
func TestAResultSaysWhatWasAnswered(t *testing.T) {
	kind, sender, date, tag := docfields.FieldType, docfields.FieldCounterparty, docfields.FieldDocumentDate, docfields.FieldTag
	lists := italian()
	lists.Own, lists.Tags = theOwner, tagged("Furgone")
	for name, c := range map[string]struct {
		text              string
		asker             Asker
		own               Own
		answered, unasked []string
	}{
		"all":                  {twoOwnNames, answeringAll(), theOwner, []string{sender, kind, date, tag, sender}, nil},
		"off":                  {twoOwnNames, nil, theOwner, nil, []string{sender, kind, date, tag}},
		"down":                 {twoOwnNames, &scripted{err: errDown}, theOwner, nil, []string{sender, kind, date, tag}},
		"down at the second":   {twoOwnNames, &failingAt{answeringAll(), 2}, theOwner, []string{sender}, []string{kind, date, tag, sender}},
		"no own name":          {"Ferrobruno Utensili S.r.l.", nil, Own{}, nil, []string{kind, tag, sender}},
		"no date and no piece": {"~~ 11", &scripted{}, theOwner, []string{kind, tag}, nil},
		"a cue word":           {"Data: 22/04/2026", nil, theOwner, nil, []string{kind, tag, sender}},
		"no text":              {" ", nil, theOwner, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			l := lists
			l.Own = c.own
			got, err := Recognise(t.Context(), c.asker, Measured, Paper{Text: c.text}, l)
			if err != nil {
				require.ErrorIs(t, err, errDown)
			}
			assert.ElementsMatch(t, c.answered, got.Answered)
			assert.ElementsMatch(t, c.unasked, got.Unasked)
		})
	}
}

// Thirty tags, forty dates and a long text: what one request carries.
func TestTheLargestRequest(t *testing.T) {
	var text strings.Builder
	for i := range 40 {
		fmt.Fprintf(&text, "riga %d di una descrizione qualunque, del %02d/%02d/2026, con altre parole\n", i, i%28+1, i/28+1)
	}
	text.WriteString(strings.Repeat("voce di dettaglio ", 2000))
	lists := italian()
	for i := range 30 {
		lists.Tags = append(lists.Tags, Name{ID: fmt.Sprint(i), Name: fmt.Sprintf("etichetta numero %d", i)})
	}
	asker := &yesTo{err: errors.New("down")}
	_, err := Recognise(t.Context(), asker, Measured, Paper{Text: text.String()}, lists)
	require.Error(t, err)
	require.Len(t, asker.requests, 1)
	size := len(asker.states[0])
	for _, q := range asker.requests[0] {
		size += len(q.Instructions)
		for _, o := range q.Options {
			size += len(o.Name) + len(o.Description)
		}
	}
	t.Logf("%d questions, %d characters", len(asker.requests[0]), size)
	assert.Len(t, asker.requests[0], 32)
	assert.Less(t, size, 10_000)
}

// The chat model's tags are guesses, copied from the list, three at most, in one call with the rest.
func TestTheChatModelsTagsAreGuesses(t *testing.T) {
	lists := ownersLists()
	lists.Tags = tagged("Furgone", "Urgente", "Casa", "Mare")
	for name, c := range map[string]struct {
		said string
		want []string
	}{
		"two":             {`["Urgente", "Furgone"]`, []string{"Urgente", "Furgone"}},
		"four":            {`["Mare", "Urgente", "Furgone", "Casa"]`, []string{"Mare", "Urgente", "Furgone"}},
		"off the list":    {`["Inventata", "urgente", "Casa", 7, null, ["Mare"]]`, []string{"Casa"}},
		"twice":           {`["Casa", "Casa"]`, []string{"Casa"}},
		"none":            {`[]`, nil},
		"null":            {`null`, nil},
		"a word, no list": {`"Casa"`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			chat := &scriptedChat{answer: `{"type": "Fattura", "tags": ` + c.said + `}`}
			got, err := AskChat(t.Context(), chat, Paper{Text: chatPaperText}, lists)
			require.NoError(t, err)
			assert.Equal(t, c.want, namesFound(got.Guesses))
			assert.Equal(t, []string{"Fattura"}, namesFound(got.Values))
			assert.Equal(t, []string{docfields.FieldType, docfields.FieldTag}, got.Answered)
			require.Len(t, chat.prompts, 1)
			assert.Contains(t, chat.prompts[0], "at the end: type, correspondent, date, tags.\n")
			assert.Contains(t, chat.prompts[0], "the surest first: Furgone, Urgente, Casa, Mare. An empty list")
			assert.True(t, strings.HasSuffix(chat.prompts[0], `exactly these keys: "type", "correspondent", "date", "tags".`))
		})
	}
	full := Paper{Text: chatPaperText, Held: heldBut()}
	assert.True(t, OpenToChat(full, lists))
	lists.Tags = nil
	assert.False(t, OpenToChat(full, lists))
}

// An answer that cannot be read says nothing of any field.
func TestAnUnreadableAnswerAnswersNothing(t *testing.T) {
	for answer, want := range map[string][]string{
		"an invoice, I think": nil, `{"type": "Lett`: nil, `{"date": null}`: {docfields.FieldDocumentDate},
	} {
		got, err := AskChat(t.Context(), &scriptedChat{answer: answer}, Paper{Text: chatPaperText}, ownersLists())
		require.NoError(t, err)
		assert.Equal(t, want, got.Answered, answer)
		assert.Empty(t, got.Values)
	}
}
