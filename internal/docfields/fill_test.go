package docfields

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func guessKeys(f Fields) []string {
	var out []string
	for _, g := range f.Guesses {
		out = append(out, g.ValueKey)
	}
	return out
}

// A record written by an older Aura has no guesses column, and one with none has an empty list: both
// read as no guess, and none reaches the page's JSON.
func TestGuessesSurviveTheTripThroughTheRecord(t *testing.T) {
	f := Fields{RecordID: "r", Guesses: []Value{
		{Field: FieldType, ValueKey: "new:Lettera", Display: "Lettera", SetBy: SetByClassifier, Evidence: "0.39", SetAt: at},
		{Field: FieldDocumentDate, ValueKey: "2026-02-10", SetBy: SetByExtractor, SetAt: at},
	}}
	written := newScript()
	written.writeFields(&f, at)
	if !strings.Contains(written.text(), "guesses = :") {
		t.Fatalf("the record is written without its guesses: %s", written.text())
	}
	read := func(raw any) Fields {
		t.Helper()
		encoded, err := json.Marshal(map[string]any{"record_id": "r", "guesses": raw})
		if err != nil {
			t.Fatal(err)
		}
		var row map[string]any
		if err := json.Unmarshal(encoded, &row); err != nil {
			t.Fatal(err)
		}
		return decodeFields(row)
	}
	if got := read(encodeValues(f.Guesses)); !slices.Equal(got.Guesses, f.Guesses) {
		t.Fatalf("read back %+v", got.Guesses)
	}
	for name, raw := range map[string]any{"absent": nil, "empty": encodeValues(nil)} {
		got := read(raw)
		page, err := json.Marshal(DocumentRow{Guesses: got.Guesses})
		if err != nil || len(got.Guesses) != 0 || strings.Contains(string(page), "guesses") {
			t.Fatalf("%s: %+v, %s, %v", name, got.Guesses, page, err)
		}
	}
}

func TestAGuessStaysWhileItsFieldIsOpen(t *testing.T) {
	urgente, casa := suggestion(FieldTag, "lbl-urgente", SetByClassifier), suggestion(FieldTag, "lbl-casa", SetByClassifier)
	f := Fields{
		Guesses:    []Value{suggestion(FieldType, "lbl-a", SetByClassifier), suggestion(FieldType, "lbl-b", SetByClassifier), urgente, casa},
		Rejections: []ValueRef{casa.ref()},
	}
	f.settleGuesses()
	if got := guessKeys(f); !slices.Equal(got, []string{"lbl-a", "lbl-b", "lbl-urgente"}) {
		t.Fatalf("a refused guess stays: %v", got)
	}
	f.apply(Diff{Set: []Value{operator(FieldType, "lbl-z"), operator(FieldTag, "lbl-altro")}}, SetByOperator, at)
	f.settleGuesses()
	if got := guessKeys(f); !slices.Equal(got, []string{"lbl-urgente"}) {
		t.Fatalf("guesses = %v: a type was chosen, and another tag does not answer for this one", got)
	}
	f.markReviewed(at)
	if len(f.Guesses) != 0 {
		t.Fatalf("a confirmed document guesses %v", guessKeys(f))
	}
}

func TestTheProjectionHoldsNoGuess(t *testing.T) {
	f := Fields{Guesses: []Value{suggestion(FieldType, "lbl-a", SetByClassifier)}}
	if p := f.projection(); p.Type != "" || p.NeedsReview {
		t.Fatalf("projection = %+v", p)
	}
}
