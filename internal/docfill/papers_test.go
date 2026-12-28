package docfill

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/locale"
)

// recordedQuestion is one question of testdata/papers.json with what d1-3B answered on 2026-12-27.
type recordedQuestion struct {
	State         string             `json:"state"`
	Type          string             `json:"type"`
	Instructions  string             `json:"instructions"`
	Options       [][2]*string       `json:"options"`
	Probabilities map[string]float64 `json:"probabilities"`
}

type expectedField struct {
	Value *string `json:"value"`
	By    string  `json:"by"`
	Guess string  `json:"guess"`
}

type recordedPaper struct {
	File      string             `json:"file"`
	Text      string             `json:"text"`
	Known     []string           `json:"known_correspondents"`
	Pieces    []string           `json:"pieces"`
	Questions []recordedQuestion `json:"questions"`
	Expect    struct {
		Type          expectedField `json:"type"`
		Correspondent expectedField `json:"correspondent"`
		Date          expectedField `json:"date"`
	} `json:"expect"`
}

// theOwner is the person of the recorded papers, as their profile has them.
var theOwner = OwnNames("Davide Prova", "Falegnameria Brentasole S.r.l., Impianti Sorgente S.p.A.")

func recordedPapers(t *testing.T) []recordedPaper {
	t.Helper()
	raw, err := os.ReadFile("testdata/papers.json")
	require.NoError(t, err)
	var recorded struct {
		Papers []recordedPaper `json:"papers"`
	}
	require.NoError(t, json.Unmarshal(raw, &recorded))
	require.Len(t, recorded.Papers, 10)
	return recorded.Papers
}

// criteria is the question's options as they must stand on the wire, order and nulls included.
func (q recordedQuestion) criteria(t *testing.T) string {
	t.Helper()
	parts := make([]string, 0, len(q.Options))
	for _, option := range q.Options {
		name, err := json.Marshal(option[0])
		require.NoError(t, err)
		description, err := json.Marshal(option[1])
		require.NoError(t, err)
		parts = append(parts, string(name)+":"+string(description))
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// recordedModel serves /v1/systemone from a paper's recorded questions. A question the paper does
// not have, or one asked with another state or other options, fails the test.
func recordedModel(t *testing.T, recorded []recordedQuestion) (Asker, *atomic.Int32) {
	t.Helper()
	requests := &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var body struct {
			State     string `json:"state"`
			Questions map[string]struct {
				Type         string          `json:"type"`
				Instructions string          `json:"instructions"`
				Criteria     json.RawMessage `json:"criteria"`
			} `json:"questions"`
		}
		raw, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.NoError(t, json.Unmarshal(raw, &body))
		answers := map[string]any{}
		for id, asked := range body.Questions {
			for _, q := range recorded {
				if q.Instructions != asked.Instructions {
					continue
				}
				assert.Equal(t, q.Type, asked.Type)
				assert.Equal(t, q.State, body.State)
				assert.Equal(t, q.criteria(t), string(bytes.TrimSpace(asked.Criteria)))
				choice := ""
				for name, p := range q.Probabilities {
					if choice == "" || p > q.Probabilities[choice] {
						choice = name
					}
				}
				answers[id] = map[string]any{"type": "choice", "choice": choice, "probabilities": q.Probabilities}
			}
			assert.Contains(t, answers, id, "asked what was not recorded: %s", asked.Instructions)
		}
		assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{"answers": answers}))
	}))
	t.Cleanup(srv.Close)
	return routed{decide.Client{HTTP: srv.Client()}, decide.Route{BaseURL: srv.URL}}, requests
}

type routed struct {
	client decide.Client
	route  decide.Route
}

func (r routed) Ask(ctx context.Context, state string, qs []decide.Question) ([]decide.Answer, error) {
	return r.client.Ask(ctx, r.route, state, qs)
}

// of returns what a list holds for a field.
func of(found []Found, field string) []Found {
	var out []Found
	for _, f := range found {
		if f.Field == field {
			out = append(out, f)
		}
	}
	return out
}

func assertField(t *testing.T, r Result, field string, want expectedField, read func(Found) string) {
	t.Helper()
	values, guesses := of(r.Values, field), of(r.Guesses, field)
	if want.Value != nil {
		require.Len(t, values, 1, field)
		assert.Empty(t, guesses, "a field with its value has no guess")
		assert.Equal(t, *want.Value, read(values[0]))
		assert.Equal(t, want.By != "cue word" && want.By != "known name", values[0].ByModel)
		return
	}
	assert.Empty(t, values, field)
	if want.Guess == "" {
		assert.Empty(t, guesses, field)
		return
	}
	require.NotEmpty(t, guesses, field)
	assert.Equal(t, want.Guess, read(guesses[0]))
	assert.True(t, guesses[0].ByModel)
}

func TestTheRecordedPapersGetTheirTypeAndDate(t *testing.T) {
	for _, paper := range recordedPapers(t) {
		t.Run(paper.File, func(t *testing.T) {
			asker, requests := recordedModel(t, paper.Questions)

			got, err := Recognise(t.Context(), asker, Measured, Paper{FileName: paper.File, Text: paper.Text},
				Lists{Types: Types(nil, nil, locale.LangIT), Language: locale.LangIT})

			require.NoError(t, err)
			assert.EqualValues(t, 1, requests.Load(), "one paper is one request")
			assertField(t, got, docfields.FieldType, paper.Expect.Type, nameOf)
			assertField(t, got, docfields.FieldDocumentDate, paper.Expect.Date, func(f Found) string { return f.Date })
		})
	}
}

func nameOf(f Found) string { return f.Name.Name }

// With the person's names in the profile the ten papers have their three fields.
func TestTheRecordedPapersSayWhoTheyAreFrom(t *testing.T) {
	for _, paper := range recordedPapers(t) {
		t.Run(paper.File, func(t *testing.T) {
			asker, requests := recordedModel(t, paper.Questions)
			lists := Lists{Types: Types(nil, nil, locale.LangIT), Own: theOwner, Language: locale.LangIT}
			for i, name := range paper.Known {
				lists.Correspondents = append(lists.Correspondents, Name{ID: strconv.Itoa(i), Name: name})
			}

			got, err := Recognise(t.Context(), asker, Measured, Paper{FileName: paper.File, Text: paper.Text}, lists)

			require.NoError(t, err)
			assert.EqualValues(t, requestsFor(paper.Questions), requests.Load())
			assertField(t, got, docfields.FieldType, paper.Expect.Type, nameOf)
			assertField(t, got, docfields.FieldCounterparty, paper.Expect.Correspondent, nameOf)
			assertField(t, got, docfields.FieldDocumentDate, paper.Expect.Date, func(f Found) string { return f.Date })
			if len(paper.Known) > 0 {
				assert.Equal(t, "0", of(got.Values, docfields.FieldCounterparty)[0].Name.ID, "a known name keeps its label")
			}
		})
	}
}

// requestsFor is one request for each text the questions were asked on: a request carries one, and
// the sender's question has every own name written as one.
func requestsFor(questions []recordedQuestion) int {
	states := map[string]bool{}
	for _, q := range questions {
		if q.Type == "choice" {
			states[q.State] = true
		}
	}
	return len(states)
}
