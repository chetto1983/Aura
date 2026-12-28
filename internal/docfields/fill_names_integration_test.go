//go:build arcadedb_integration

package docfields

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/docfields/rules"
)

const valdorsa = "Legnami Valdorsa S.r.l."

func foundSender(name string) Value {
	v := Proposed(FieldCounterparty, name)
	v.SetBy, v.Evidence = SetByClassifier, "0.91"
	return v
}

// filledFrom indexes and fills one paper of type Fattura, from name.
func filledFrom(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client, key, name string) {
	t.Helper()
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, key), []Value{foundType("Fattura"), foundSender(name)}, nil)
}

func labelNamesOf(t *testing.T, s *Store, ctx context.Context, id string) string {
	t.Helper()
	var all []string
	for _, kind := range []Kind{KindType, KindCounterparty} {
		labels, err := s.Labels(ctx, id, kind)
		if err != nil {
			t.Fatal(err)
		}
		for _, label := range labels {
			all = append(all, label.Name)
		}
	}
	return strings.Join(all, ", ")
}

func senderOf(t *testing.T, c *arcadedb.Client, key string) Value {
	t.Helper()
	f, _ := recordOf(t, c, key)
	return f.value(FieldCounterparty)
}

// Two papers of one new sender, written in two ways, make one label, and the default filter finds both.
func TestACorrespondentIsOneLabelHoweverItIsWritten(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	filledFrom(t, s, ctx, id, c, "chat/1.pdf", valdorsa)
	filledFrom(t, s, ctx, id, c, "chat/2.pdf", "LEGNAMI VALDORSA SRL")
	filledFrom(t, s, ctx, id, c, "chat/3.pdf", "Legnami Valdorsa")
	labels, err := s.Labels(ctx, id, KindCounterparty)
	if err != nil || len(labels) != 1 || labels[0].Name != valdorsa {
		t.Fatalf("labels = %+v, %v", labels, err)
	}
	filter := arcadedb.FieldFilter{Counterparties: []string{labels[0].ID}, IncludeUnreviewed: true}
	if got := listedKeys(t, s, ctx, id, ListQuery{Fields: filter, Sort: "file_name"}); len(got) != 3 {
		t.Fatalf("the filter finds %v", got)
	}
	if v := senderOf(t, c, "chat/2.pdf"); v.Display != nil || v.Accepted || v.SetBy != SetByClassifier {
		t.Fatalf("value = %+v", v)
	}
	if !labels[0].AddedByAura {
		t.Fatal("a name nobody confirmed reads as the person's")
	}
	// A guess of a name on the list is that label; taken later, it makes no second one.
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/4.pdf"), nil, []Value{foundSender("VALDORSA NORD"), foundSender("legnami valdorsa s.r.l.")})
	if f, _ := recordOf(t, c, "chat/4.pdf"); len(f.Guesses) != 2 || f.Guesses[1].ValueKey != labels[0].ID {
		t.Fatalf("guesses = %+v", f.Guesses)
	}
	filledFrom(t, s, ctx, id, c, "chat/5.pdf", "Valdorsa Nord S.p.A.")
	if err := s.ApplyToDocuments(ctx, id, []string{docID("chat/4.pdf")}, Diff{Set: []Value{{Field: FieldCounterparty, ValueKey: "new:VALDORSA NORD"}}}); err != nil {
		t.Fatal(err)
	}
	if got := labelNamesOf(t, s, ctx, id); got != "Fattura, Legnami Valdorsa S.r.l., Valdorsa Nord S.p.A." {
		t.Fatalf("labels = %s", got)
	}
}

// A name Aura added and nobody confirmed goes with the last document that held it, a starting type too,
// which is offered again: the person did not take it off their list.
func TestANameNobodyConfirmedGoesWithItsLastDocument(t *testing.T) {
	documents := []string{docID("chat/1.pdf")}
	for name, drop := range map[string]func(*Store, context.Context, string) error{
		"corrected": func(s *Store, ctx context.Context, id string) error {
			altro, err := s.SaveLabel(ctx, id, Label{Kind: KindType, Name: "Altro"})
			if err != nil {
				return err
			}
			bianchi, err := s.SaveLabel(ctx, id, Label{Kind: KindCounterparty, Name: "Bianchi"})
			if err != nil {
				return err
			}
			return s.ApplyToDocuments(ctx, id, documents, Diff{Set: []Value{{Field: FieldType, ValueKey: altro.ID}, {Field: FieldCounterparty, ValueKey: bianchi.ID}}})
		},
		"refused": func(s *Store, ctx context.Context, id string) error {
			f, err := s.Record(ctx, id, "chat/1.pdf")
			if err != nil {
				return err
			}
			return s.ApplyToDocuments(ctx, id, documents, Diff{Remove: []ValueRef{f.value(FieldType).ref(), f.value(FieldCounterparty).ref()}})
		},
		"deleted for good": func(s *Store, ctx context.Context, id string) error { return s.Remove(ctx, id, "chat/1.pdf") },
		"written over": func(s *Store, ctx context.Context, id string) error {
			return s.Move(ctx, id, "chat/x.pdf", "chat/1.pdf")
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx, id, c := indexedLibrary(t)
			for _, key := range []string{"chat/1.pdf", "chat/2.pdf"} {
				filledFrom(t, s, ctx, id, c, key, valdorsa)
			}
			gone := func() bool {
				names := labelNamesOf(t, s, ctx, id)
				return !strings.Contains(names, "Fattura") && !strings.Contains(names, "Valdorsa")
			}
			if err := drop(s, ctx, id); err != nil {
				t.Fatal(err)
			}
			if gone() {
				t.Fatal("the names went while a document held them")
			}
			// In the trash it holds them still, and goes back with them.
			trash := trashKey("r", "chat/2.pdf")
			if err := s.Move(ctx, id, "chat/2.pdf", trash); err != nil {
				t.Fatal(err)
			}
			if gone() {
				t.Fatal("the names went with a document in the trash")
			}
			if err := s.Remove(ctx, id, trash); err != nil {
				t.Fatal(err)
			}
			if !gone() {
				t.Fatalf("still on the lists: %s", labelNamesOf(t, s, ctx, id))
			}
			if _, left, err := s.FillTypes(ctx, id); err != nil || len(left) != 0 {
				t.Fatalf("the type is remembered as removed by the person: %v, %v", left, err)
			}
			filledFrom(t, s, ctx, id, c, "chat/3.pdf", "LEGNAMI VALDORSA")
			if got := labelNamesOf(t, s, ctx, id); !strings.Contains(got, "Fattura") || !strings.Contains(got, "LEGNAMI VALDORSA") {
				t.Fatalf("a later paper gives %s", got)
			}
		})
	}
}

// Whatever the person did to a name makes it theirs: it stays when no document holds it.
func TestANameThePersonTouchedStays(t *testing.T) {
	first := []string{docID("chat/1.pdf")}
	label := func(t *testing.T, s *Store, ctx context.Context, id string) Label {
		t.Helper()
		labels, err := s.Labels(ctx, id, KindCounterparty)
		if err != nil || len(labels) == 0 {
			t.Fatalf("labels %v, %v", labels, err)
		}
		return labels[0]
	}
	for name, touch := range map[string]func(*testing.T, *Store, context.Context, string, *arcadedb.Client) error{
		"renamed": func(t *testing.T, s *Store, ctx context.Context, id string, _ *arcadedb.Client) error {
			l := label(t, s, ctx, id)
			l.Name = "Valdorsa"
			_, err := s.SaveLabel(ctx, id, l)
			return err
		},
		"given a rule": func(t *testing.T, s *Store, ctx context.Context, id string, _ *arcadedb.Client) error {
			l := label(t, s, ctx, id)
			l.Algorithm, l.Pattern = rules.Any, "valdorsa"
			_, err := s.SaveLabel(ctx, id, l)
			return err
		},
		"confirmed": func(_ *testing.T, s *Store, ctx context.Context, id string, _ *arcadedb.Client) error {
			return s.ReviewDocuments(ctx, id, first)
		},
		"set by hand on another": func(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client) error {
			indexDocument(t, c, "chat/hand.pdf", paperAt, "una nota")
			hand := []string{docID("chat/hand.pdf")}
			v := Value{Field: FieldCounterparty, ValueKey: label(t, s, ctx, id).ID}
			if err := s.ApplyToDocuments(ctx, id, hand, Diff{Set: []Value{v}}); err != nil {
				return err
			}
			return s.ApplyToDocuments(ctx, id, hand, Diff{Remove: []ValueRef{v.ref()}})
		},
		"accepted by hand": func(t *testing.T, s *Store, ctx context.Context, id string, _ *arcadedb.Client) error {
			return s.ApplyToDocuments(ctx, id, first, Diff{Set: []Value{{Field: FieldCounterparty, ValueKey: label(t, s, ctx, id).ID}}})
		},
		"taken from a guess": func(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client) error {
			fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/guess.pdf"), nil, []Value{foundSender("LEGNAMI VALDORSA")})
			f, _ := recordOf(t, c, "chat/guess.pdf")
			guess := []string{docID("chat/guess.pdf")}
			if err := s.ApplyToDocuments(ctx, id, guess, Diff{Set: []Value{{Field: FieldCounterparty, ValueKey: f.Guesses[0].ValueKey}}}); err != nil {
				return err
			}
			return s.ApplyToDocuments(ctx, id, guess, Diff{Remove: []ValueRef{f.Guesses[0].ref()}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx, id, c := indexedLibrary(t)
			filledFrom(t, s, ctx, id, c, "chat/1.pdf", valdorsa)
			if err := touch(t, s, ctx, id, c); err != nil {
				t.Fatal(err)
			}
			if label(t, s, ctx, id).AddedByAura {
				t.Fatal("still reads as Aura's")
			}
			if err := s.Remove(ctx, id, "chat/1.pdf"); err != nil {
				t.Fatal(err)
			}
			if got := labelNamesOf(t, s, ctx, id); !strings.Contains(got, "Valdorsa") {
				t.Fatalf("lists = %q, want the person's name kept", got)
			}
		})
	}
}

// What the person made is theirs without a touch.
func TestALabelThePersonMadeStays(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	if _, err := s.SaveLabel(ctx, id, Label{Kind: KindCounterparty, Name: "Valdorsa Legnami"}); err != nil {
		t.Fatal(err)
	}
	filledFrom(t, s, ctx, id, c, "chat/1.pdf", "VALDORSA LEGNAMI SRL")
	if err := s.Remove(ctx, id, "chat/1.pdf"); err != nil {
		t.Fatal(err)
	}
	if got := labelNamesOf(t, s, ctx, id); got != "Valdorsa Legnami" {
		t.Fatalf("lists = %q", got)
	}
}

// A name refused on a document does not come back there, though its label went meanwhile and another
// paper brings it again.
func TestARefusedNameDoesNotComeBackWithANewLabel(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	filledFrom(t, s, ctx, id, c, "chat/1.pdf", valdorsa)
	f, _ := recordOf(t, c, "chat/1.pdf")
	refused := Diff{Remove: []ValueRef{f.value(FieldCounterparty).ref(), f.value(FieldType).ref()}}
	if err := s.ApplyToDocuments(ctx, id, []string{docID("chat/1.pdf")}, refused); err != nil {
		t.Fatal(err)
	}
	if got := labelNamesOf(t, s, ctx, id); got != "" {
		t.Fatalf("lists = %q", got)
	}
	again := func(values, guesses []Value) {
		t.Helper()
		if _, err := c.Command(ctx, "UPDATE IndexedDocument SET indexed_at = :at WHERE source_key = 'chat/1.pdf'",
			map[string]any{"at": time.Now().UTC().Format("2006-01-02 15:04:05.000")}); err != nil {
			t.Fatal(err)
		}
		runPass(t, s, ctx, id)
		docs, err := s.FillDue(ctx, id, 1, both)
		if err != nil || len(docs) != 1 || docs[0].SourceKey != "chat/1.pdf" {
			t.Fatalf("due = %+v, %v", docs, err)
		}
		fill(t, s, ctx, id, docs[0], values, guesses)
		if f, _ := recordOf(t, c, "chat/1.pdf"); len(f.Values)+len(f.Guesses) != 0 {
			t.Fatalf("what the person refused came back: %+v", f)
		}
	}
	again([]Value{foundSender("LEGNAMI VALDORSA SRL"), foundType("Fattura")}, nil)
	again(nil, []Value{foundSender("LEGNAMI VALDORSA SRL"), foundType("Fattura")})
	if got := labelNamesOf(t, s, ctx, id); got != "" {
		t.Fatalf("a refused name made a label: %q", got)
	}
	filledFrom(t, s, ctx, id, c, "chat/2.pdf", "LEGNAMI VALDORSA SRL")
	again([]Value{foundSender(valdorsa), foundType("Fattura")}, nil)
	if v := senderOf(t, c, "chat/2.pdf"); v.ValueKey != f.value(FieldCounterparty).ValueKey {
		t.Fatalf("the name has another id, %q, and a saved view would lose it", v.ValueKey)
	}
}

// A name refused where a header gave it is refused where the model does, and the other way round.
func TestARefusedNameIsRefusedWhoeverFindsIt(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	refuse := func(key string) {
		t.Helper()
		if err := s.ApplyToDocuments(ctx, id, []string{docID(key)}, Diff{Remove: []ValueRef{senderOf(t, c, key).ref()}}); err != nil {
			t.Fatal(err)
		}
	}
	indexDocument(t, c, "chat/header.xlsx", paperAt, "una nota", "Fornitore: LEGNAMI VALDORSA")
	runPass(t, s, ctx, id)
	refuse("chat/header.xlsx")
	docs, err := s.FillDue(ctx, id, 1, both)
	if err != nil || len(docs) != 1 {
		t.Fatalf("due = %+v, %v", docs, err)
	}
	fill(t, s, ctx, id, docs[0], []Value{foundSender(valdorsa)}, []Value{foundSender("Legnami Valdorsa")})

	filledFrom(t, s, ctx, id, c, "chat/model.xlsx", valdorsa)
	refuse("chat/model.xlsx")
	if _, err := c.Command(ctx, "UPDATE IndexedDocument SET header_pairs = ['Fornitore: LEGNAMI VALDORSA'], indexed_at = '2026-12-28 10:00:00.000' "+
		"WHERE source_key = 'chat/model.xlsx'", nil); err != nil {
		t.Fatal(err)
	}
	runPass(t, s, ctx, id)
	for _, key := range []string{"chat/header.xlsx", "chat/model.xlsx"} {
		if f, _ := recordOf(t, c, key); f.value(FieldCounterparty).Field != "" || len(f.Guesses) != 0 {
			t.Errorf("%s: the refused name came back: %+v", key, f)
		}
	}
}

// The history of a corrected document still says the name, though its label is gone.
func TestTheHistoryKeepsANameThatWent(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	filledFrom(t, s, ctx, id, c, "chat/1.pdf", valdorsa)
	f, _ := recordOf(t, c, "chat/1.pdf")
	if err := s.ApplyToDocuments(ctx, id, []string{docID("chat/1.pdf")}, Diff{Remove: []ValueRef{f.value(FieldCounterparty).ref()}}); err != nil {
		t.Fatal(err)
	}
	want := []string{"set new:" + valdorsa, "removed new:" + valdorsa, "rejected new:" + valdorsa}
	if said := senderEvents(t, s, ctx, id, "chat/1.pdf"); !slices.Equal(said, want) {
		t.Fatalf("history = %q, want %q", said, want)
	}
}

func senderEvents(t *testing.T, s *Store, ctx context.Context, id, key string) []string {
	t.Helper()
	f, err := s.Record(ctx, id, key)
	if err != nil {
		t.Fatal(err)
	}
	history, err := s.History(ctx, id, f.RecordID)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, e := range history {
		if e.Field == FieldCounterparty {
			said = append(said, string(e.Action)+" "+e.ValueKey)
		}
	}
	return said
}

// The last paper that held a name is corrected while another is being given it: whichever comes last,
// no paper is left with a name that is on no list.
func TestTheCleanupAndAFillAtOnce(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	for i := range 8 {
		held, arriving := fmt.Sprintf("chat/held-%d.pdf", i), fmt.Sprintf("chat/arriving-%d.pdf", i)
		name := fmt.Sprintf("Fornitore %d", i)
		filledFrom(t, s, ctx, id, c, held, name)
		doc, offered := duePaper(t, s, ctx, id, c, arriving), senderOf(t, c, held)
		// The label was on the list the model's answer was read against.
		value := found(FieldCounterparty, offered.ValueKey)
		value.Display = name
		errs := make(chan error, 2)
		go func() { errs <- s.Fill(ctx, id, doc, Filling{Values: []Value{value}}) }()
		go func() {
			errs <- s.ApplyToDocuments(ctx, id, []string{docID(held)}, Diff{Remove: []ValueRef{offered.ref()}})
		}()
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
		got := senderOf(t, c, arriving)
		if len(counterpartyNamed(t, s, id, name)) != 1 || got.ValueKey != offered.ValueKey || got.Display != nil {
			t.Fatalf("%d: %+v, and the lists are %s", i, got, labelNamesOf(t, s, ctx, id))
		}
	}
	// The same, one after the other: the label went before the fill.
	filledFrom(t, s, ctx, id, c, "chat/last.pdf", "Ultimo")
	offered, doc := senderOf(t, c, "chat/last.pdf"), duePaper(t, s, ctx, id, c, "chat/after.pdf")
	if err := s.Remove(ctx, id, "chat/last.pdf"); err != nil {
		t.Fatal(err)
	}
	value := found(FieldCounterparty, offered.ValueKey)
	value.Display = "Ultimo"
	fill(t, s, ctx, id, doc, []Value{value}, nil)
	if got := senderOf(t, c, "chat/after.pdf"); got.ValueKey == "" || len(counterpartyNamed(t, s, id, "Ultimo")) != 1 {
		t.Fatalf("the paper lost its sender: %+v", got)
	}
}

// A correspondent the person deletes while a paper is read may come back with that paper, as with the next.
func TestACorrespondentDeletedWhileAPaperIsRead(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	filledFrom(t, s, ctx, id, c, "chat/1.pdf", valdorsa)
	offered, doc := senderOf(t, c, "chat/1.pdf"), duePaper(t, s, ctx, id, c, "chat/2.pdf")
	if err := s.DeleteLabel(ctx, id, offered.ValueKey); err != nil {
		t.Fatal(err)
	}
	value := found(FieldCounterparty, offered.ValueKey)
	value.Display = valdorsa
	fill(t, s, ctx, id, doc, []Value{value}, []Value{value})
	if v := senderOf(t, c, "chat/2.pdf"); v.Field == "" || labelNamesOf(t, s, ctx, id) != "Fattura, "+valdorsa {
		t.Fatalf("given %+v, lists %s", v, labelNamesOf(t, s, ctx, id))
	}
	if v := senderOf(t, c, "chat/1.pdf"); v.Field != "" {
		t.Fatalf("the paper it was deleted from has it again: %+v", v)
	}
}

// The rules pass reads the lists before it writes: a header's name that went meanwhile is a label again.
func TestAHeadersNameThatWentIsMadeAgain(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	filledFrom(t, s, ctx, id, c, "chat/1.pdf", valdorsa)
	lists, err := s.passLists(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, id, "chat/1.pdf"); err != nil {
		t.Fatal(err)
	}
	indexDocument(t, c, "chat/2.xlsx", paperAt, "una nota", "Fornitore: LEGNAMI VALDORSA")
	docs, err := documentsDue(ctx, c, 10)
	if err != nil || len(docs) != 1 {
		t.Fatalf("due = %+v, %v", docs, err)
	}
	if _, err := s.suggestAll(ctx, id, docs, lists.suggestions); err != nil {
		t.Fatal(err)
	}
	if v := senderOf(t, c, "chat/2.xlsx"); v.Display != nil || labelNamesOf(t, s, ctx, id) != "LEGNAMI VALDORSA" ||
		v.ValueKey != counterpartyNamed(t, s, id, "LEGNAMI VALDORSA")[0].ID {
		t.Fatalf("value = %+v, lists = %s", v, labelNamesOf(t, s, ctx, id))
	}
}

// A name picked from a list read before it went is refused, not written as a name nobody can read.
func TestANameThatWentCannotBeSet(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	filledFrom(t, s, ctx, id, c, "chat/1.pdf", valdorsa)
	filledFrom(t, s, ctx, id, c, "chat/2.pdf", "Bianchi")
	went := senderOf(t, c, "chat/1.pdf")
	if err := s.Remove(ctx, id, "chat/1.pdf"); err != nil {
		t.Fatal(err)
	}
	for _, unknown := range []string{went.ValueKey, uuid.NewString()} {
		err := s.ApplyToDocuments(ctx, id, []string{docID("chat/2.pdf")}, Diff{Set: []Value{{Field: FieldCounterparty, ValueKey: unknown}}})
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: err = %v, want ErrNotFound", unknown, err)
		}
	}
	if v := senderOf(t, c, "chat/2.pdf"); len(counterpartyNamed(t, s, id, "Bianchi")) != 1 || v.Field == "" {
		t.Fatalf("the paper lost what it had: %+v", v)
	}
}

func TestTheSameSenderInTwoLibraries(t *testing.T) {
	s, ctx, first, c := indexedLibrary(t)
	filledFrom(t, s, ctx, first, c, "chat/1.pdf", valdorsa)
	second := uuid.NewString()
	labels, err := s.Labels(ctx, second, KindCounterparty)
	if err != nil || len(labels) != 0 {
		t.Fatalf("the second person sees %+v, %v", labels, err)
	}
	theirs, err := s.SaveLabel(ctx, second, Label{Kind: KindCounterparty, Name: valdorsa})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, first, "chat/1.pdf"); err != nil {
		t.Fatal(err)
	}
	if labels, err = s.Labels(ctx, second, KindCounterparty); err != nil || len(labels) != 1 || labels[0].ID != theirs.ID {
		t.Fatalf("the first person's cleanup left the second %+v, %v", labels, err)
	}
}

// An own name in a spreadsheet's header is the person's, not the other party; a known name is known
// however it is written; and the person's rule comes first.
func TestThePassReadsHeadersAfterTheRules(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	asked := 0
	s.WithOwnNames(func(_ context.Context, identityID string) (func(string) bool, error) {
		if asked++; identityID != id {
			t.Errorf("own names of %s", identityID)
		}
		return func(name string) bool { return NameKey(name) == "impianti sorgente" }, nil
	})
	officeLabels(t, s, ctx, id, c)
	rossi, err := s.SaveLabel(ctx, id, Label{Kind: KindCounterparty, Name: "Rossi", Algorithm: rules.Any, Pattern: "commessa", CaseInsensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	indexDocument(t, c, "chat/own.xlsx", paperAt, "una nota", "Cliente: Impianti Sorgente", "Fornitore: ACME S.p.A.")
	indexDocument(t, c, "chat/rule.xlsx", paperAt, "commessa 7", "Cliente: ACME SpA")
	runPass(t, s, ctx, id)
	acme := counterpartyNamed(t, s, id, "ACME SpA")[0].ID
	if own, rule := senderOf(t, c, "chat/own.xlsx"), senderOf(t, c, "chat/rule.xlsx"); own.ValueKey != acme || rule.ValueKey != rossi.ID {
		t.Fatalf("own = %+v, rule = %+v", own, rule)
	}
	runPass(t, s, ctx, id)
	if asked != 1 {
		t.Fatalf("the profile was read %d times for one batch of papers", asked)
	}
	// Saving a rule runs the rule alone.
	indexDocument(t, c, "chat/later.xlsx", paperAt, "una nota", "Cliente: Impianti Sorgente")
	if _, err := s.RunRule(ctx, id, rossi.ID); err != nil {
		t.Fatal(err)
	}
	if v := senderOf(t, c, "chat/later.xlsx"); v.Field != "" {
		t.Fatalf("the rule gave %+v", v)
	}
	down := errors.New("the profile cannot be read")
	s.WithOwnNames(func(context.Context, string) (func(string) bool, error) { return nil, down })
	indexDocument(t, c, "chat/down.xlsx", paperAt, "una nota", "Cliente: Impianti Sorgente")
	if _, err := s.RunPass(ctx, id); !errors.Is(err, down) {
		t.Fatalf("err = %v", err)
	}
	if v := senderOf(t, c, "chat/down.xlsx"); v.Field != "" {
		t.Fatalf("taken without knowing the own names: %+v", v)
	}
}
