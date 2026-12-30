//go:build arcadedb_integration

package docfields

import (
	"context"
	"slices"
	"testing"
)

// byChat is a value as the chat model's answer gives it.
func byChat(v Value) Value {
	v.SetBy, v.Evidence = SetByLLM, ""
	return v
}

func fillWaiting(t *testing.T, s *Store, ctx context.Context, id string, doc DocumentText, found Filling) {
	t.Helper()
	if err := s.Fill(ctx, id, doc, found); err != nil {
		t.Fatal(err)
	}
}

func byHand(t *testing.T, s *Store, ctx context.Context, id string, d Diff) {
	t.Helper()
	d.OwnPage = true
	if err := s.ApplyToDocuments(ctx, id, []string{docID("chat/a.pdf")}, d); err != nil {
		t.Fatal(err)
	}
}

// onlyDue is the one paper due with these models, as a daemon that has just started reads it.
func onlyDue(t *testing.T, s *Store, ctx context.Context, id string, there Models) (DocumentText, bool) {
	t.Helper()
	docs, err := New(s.tenants).FillDue(ctx, id, 10, there)
	if err != nil || len(docs) > 1 {
		t.Fatalf("due = %+v, %v", docs, err)
	}
	if len(docs) == 0 {
		return DocumentText{}, false
	}
	return docs[0], true
}

// What was asked stands on the row: a paper waits for the chat model, or for the decision model, alone,
// and no more once it answered. One indexed again waits for both.
func TestThePaperSaysWhichModelItWaitsFor(t *testing.T) {
	decision, chat := Models{Decision: true}, Models{Chat: true}
	for name, waits := range map[string]Models{"the chat model": chat, "the decision model": decision, "both": both, "neither": {}} {
		t.Run(name, func(t *testing.T) {
			s, ctx, id, c := indexedLibrary(t)
			doc := duePaper(t, s, ctx, id, c, "chat/a.pdf")
			if doc.Filled || doc.Waits != both {
				t.Fatalf("a new paper = filled %v, waits %+v", doc.Filled, doc.Waits)
			}
			fillWaiting(t, s, ctx, id, doc, Filling{Guesses: []Value{foundType("Lettera")}, Waits: waits})
			for there, want := range map[Models]bool{{}: false, decision: waits.Decision, chat: waits.Chat, both: waits != Models{}} {
				got, due := onlyDue(t, s, ctx, id, there)
				if due != want || due && (!got.Filled || got.Waits != waits) {
					t.Fatalf("with %+v: due %v, filled %v, waits %+v", there, due, got.Filled, got.Waits)
				}
			}
			// The ingest keeps the properties it does not know.
			if _, err := c.Command(ctx, "UPDATE IndexedDocument SET indexed_at = :at", map[string]any{"at": laterAt}); err != nil {
				t.Fatal(err)
			}
			runPass(t, s, ctx, id)
			if again, due := onlyDue(t, s, ctx, id, Models{}); !due || again.Filled || again.Waits != both {
				t.Fatalf("indexed again: due %v, filled %v, waits %+v", due, again.Filled, again.Waits)
			}
		})
	}
}

// A paper filled before the chat model was asked at all is left as it is.
func TestAPaperFilledByAnEarlierBuildDoesNotWaitForTheChatModel(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	duePaper(t, s, ctx, id, c, "chat/a.pdf")
	markFilled(t, c)
	if doc, due := onlyDue(t, s, ctx, id, both); due {
		t.Fatalf("due = %+v", doc)
	}
}

// The chat model's answer fills the field; under one it leaves empty stands what the decision model had
// said.
func TestTheChatModelsAnswerLeavesTheOtherGuesses(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	doc := duePaper(t, s, ctx, id, c, "chat/a.pdf")
	fillWaiting(t, s, ctx, id, doc, Filling{Guesses: []Value{foundType("Lettera"), foundDate("2026-02-10"), foundDate("2026-01-31")}, Waits: Models{Chat: true}})
	doc, _ = onlyDue(t, s, ctx, id, both)
	fillWaiting(t, s, ctx, id, doc, Filling{Values: []Value{byChat(foundDate("2026-01-31"))}, SameGuesses: []string{FieldType, FieldDocumentDate}})

	f, _ := recordOf(t, c, "chat/a.pdf")
	if date := f.value(FieldDocumentDate); len(f.Values) != 1 || date.ValueKey != "2026-01-31" || date.SetBy != SetByLLM || date.Accepted ||
		!slices.Equal(guessKeys(f), []string{"new:Lettera"}) || f.Guesses[0].SetBy != SetByClassifier {
		t.Fatalf("record = %+v", f)
	}
	detail, err := s.Document(ctx, id, docID("chat/a.pdf"))
	if err != nil || len(detail.History) != 1 || detail.History[0].Actor != SetByLLM || detail.History[0].Action != ActionSet {
		t.Fatalf("history = %+v, %v", detail.History, err)
	}
	if doc, due := onlyDue(t, s, ctx, id, both); due {
		t.Fatalf("answered, and due again: %+v", doc)
	}
}

// The call can take a minute, and the person does not wait for it.
func TestThePersonsHandDuringTheCallWins(t *testing.T) {
	for name, c := range map[string]struct {
		hand  func(t *testing.T, s *Store, ctx context.Context, id string, guess Value)
		check func(f Fields) bool
	}{
		"they fill the field": {
			func(t *testing.T, s *Store, ctx context.Context, id string, _ Value) {
				byHand(t, s, ctx, id, Diff{Set: []Value{{Field: FieldDocumentDate, ValueKey: "2026-03-03"}}})
			},
			func(f Fields) bool { return f.value(FieldDocumentDate).ValueKey == "2026-03-03" },
		},
		"they take the guess": {
			func(t *testing.T, s *Store, ctx context.Context, id string, guess Value) {
				byHand(t, s, ctx, id, Diff{Set: []Value{{Field: FieldDocumentDate, ValueKey: guess.ValueKey}}})
			},
			func(f Fields) bool {
				date := f.value(FieldDocumentDate)
				return date.ValueKey == "2026-02-10" && date.reviewed() && len(f.Guesses) == 0
			},
		},
		"they confirm it empty": {
			func(t *testing.T, s *Store, ctx context.Context, id string, _ Value) {
				if err := reviewAll(s, ctx, id, docID("chat/a.pdf")); err != nil {
					t.Fatal(err)
				}
			},
			func(f Fields) bool { return len(f.Values) == 0 && len(f.Guesses) == 0 },
		},
		"they refuse what it says": {
			func(t *testing.T, s *Store, ctx context.Context, id string, _ Value) {
				byHand(t, s, ctx, id, Diff{Set: []Value{{Field: FieldDocumentDate, ValueKey: "2026-01-31"}}})
				byHand(t, s, ctx, id, Diff{Remove: []ValueRef{{Field: FieldDocumentDate, ValueKey: "2026-01-31"}}})
			},
			func(f Fields) bool { return len(f.Values) == 0 },
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx, id, client := indexedLibrary(t)
			guess := foundDate("2026-02-10")
			fillWaiting(t, s, ctx, id, duePaper(t, s, ctx, id, client, "chat/a.pdf"), Filling{Guesses: []Value{guess}, Waits: Models{Chat: true}})
			doc, _ := onlyDue(t, s, ctx, id, both)
			c.hand(t, s, ctx, id, guess)
			fillWaiting(t, s, ctx, id, doc, Filling{Values: []Value{byChat(foundDate("2026-01-31"))}, SameGuesses: []string{FieldType, FieldDocumentDate}})
			if f, _ := recordOf(t, client, "chat/a.pdf"); !c.check(f) {
				t.Fatalf("record = %+v", f)
			}
		})
	}
}
