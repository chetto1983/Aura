//go:build arcadedb_integration

package docfields

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/docfields/rules"
)

const laterAt = "2026-12-28 10:00:00.000"

func saved(t *testing.T, s *Store, ctx context.Context, id string, in Label) Label {
	t.Helper()
	label, err := s.SaveLabel(ctx, id, in)
	if err != nil {
		t.Fatal(err)
	}
	return label
}

// readAgain indexes the paper of key again and returns it as the fill pass reads it.
func readAgain(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client, key string) DocumentText {
	t.Helper()
	if _, err := c.Command(ctx, "UPDATE IndexedDocument SET indexed_at = :at WHERE source_key = :k", map[string]any{"at": laterAt, "k": key}); err != nil {
		t.Fatal(err)
	}
	runPass(t, s, ctx, id)
	docs, err := s.FillDue(ctx, id, 10, both)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(docs, func(d DocumentText) bool { return d.SourceKey == key })
	if i < 0 {
		t.Fatalf("%s is not due after it was indexed again", key)
	}
	return docs[i]
}

// A sender from a spreadsheet's header is a label at once, in the filters, and Aura's until confirmed. A
// sheet that names two parties gives one of them, and the other is on no list.
func TestAHeadersSenderIsALabelAtOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		pairs []string
		want  string
	}{
		"one party":            {[]string{"Fornitore: LEGNAMI VALDORSA"}, "LEGNAMI VALDORSA"},
		"two parties":          {[]string{"Cliente: Bianchi SRL", "Fornitore: LEGNAMI VALDORSA"}, "Bianchi SRL"},
		"the same party twice": {[]string{"Cliente: Bianchi SRL", "Fornitore: BIANCHI S.r.l."}, "Bianchi SRL"},
		"a number":             {[]string{"Cliente: 12345"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx, id, c := indexedLibrary(t)
			indexDocument(t, c, "chat/1.xlsx", paperAt, "una nota", tc.pairs...)
			if got := runPass(t, s, ctx, id); (got.Suggested == 1) != (tc.want != "") {
				t.Fatalf("pass = %+v", got)
			}
			if got := labelNamesOf(t, s, ctx, id); got != tc.want {
				t.Fatalf("lists = %q, want %q", got, tc.want)
			}
			if tc.want == "" {
				return
			}
			label := counterpartyNamed(t, s, id, tc.want)[0]
			filter := ListQuery{Fields: arcadedb.FieldFilter{Counterparties: []string{label.ID}, IncludeUnreviewed: true}}
			if got := listedKeys(t, s, ctx, id, filter); !slices.Equal(got, []string{"chat/1.xlsx"}) {
				t.Fatalf("the filter finds %v", got)
			}
			if err := s.Remove(ctx, id, "chat/1.xlsx"); err != nil {
				t.Fatal(err)
			}
			if got := labelNamesOf(t, s, ctx, id); got != "" {
				t.Fatalf("a name nobody confirmed stays on the list: %q", got)
			}
		})
	}
}

// The person's rule gives the sender, so the header's makes no label.
func TestAHeaderAfterARuleMakesNoLabel(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	rossi := saved(t, s, ctx, id, Label{Kind: KindCounterparty, Name: "Rossi", Algorithm: rules.Any, Pattern: "commessa", CaseInsensitive: true})
	indexDocument(t, c, "chat/1.xlsx", paperAt, "commessa 7", "Fornitore: Bianchi SRL")
	runPass(t, s, ctx, id)
	if v := senderOf(t, c, "chat/1.xlsx"); v.ValueKey != rossi.ID || labelNamesOf(t, s, ctx, id) != "Rossi" {
		t.Fatalf("value = %+v, lists = %s", v, labelNamesOf(t, s, ctx, id))
	}
}

// Deleting a label takes it off the documents that hold it, one in the trash and one confirmed included.
// It is refused on those: indexed again they do not take the name back, and a new paper may bring it.
func TestDeletingALabelTakesItOffItsDocuments(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	label := saved(t, s, ctx, id, Label{Kind: KindCounterparty, Name: valdorsa})
	for _, key := range []string{"chat/1.pdf", "chat/2.pdf", "chat/3.pdf"} {
		filledFrom(t, s, ctx, id, c, key, valdorsa)
	}
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/guess.pdf"), nil, []Value{foundSender(valdorsa), foundSender("Bianchi")})
	trashed := trashKey("r", "chat/2.pdf")
	if err := s.Move(ctx, id, "chat/2.pdf", trashed); err != nil {
		t.Fatal(err)
	}
	if err := s.ReviewDocuments(ctx, id, []string{docID("chat/3.pdf")}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteLabel(ctx, id, label.ID); err != nil {
		t.Fatal(err)
	}
	refused := []ValueRef{{Field: FieldCounterparty, ValueKey: label.ID}, {Field: FieldCounterparty, ValueKey: "new:" + valdorsa}}
	for _, key := range []string{"chat/1.pdf", trashed, "chat/3.pdf"} {
		f, _ := recordOf(t, c, key)
		if len(f.Values) != 1 || f.value(FieldType).Field == "" || !slices.Equal(f.Rejections, refused) {
			t.Fatalf("%s = %+v, want the type alone and %v refused", key, f, refused)
		}
	}
	if f, _ := recordOf(t, c, "chat/guess.pdf"); !slices.Equal(guessKeys(f), []string{"new:Bianchi"}) || len(f.Rejections) != 0 {
		t.Fatalf("the paper that may be of the sender = %+v", f)
	}
	filter := ListQuery{Fields: arcadedb.FieldFilter{Counterparties: []string{label.ID}, IncludeUnreviewed: true}}
	if got := listedKeys(t, s, ctx, id, filter); len(got) != 0 {
		t.Fatalf("the filter still finds %v", got)
	}
	want := []string{"set new:" + valdorsa, "removed new:" + valdorsa, "rejected new:" + valdorsa}
	if got := senderEvents(t, s, ctx, id, "chat/1.pdf"); !slices.Equal(got, want) {
		t.Fatalf("history = %q, want %q", got, want)
	}

	fill(t, s, ctx, id, readAgain(t, s, ctx, id, c, "chat/1.pdf"), []Value{foundSender("LEGNAMI VALDORSA SRL")}, []Value{foundSender(valdorsa)})
	if f, _ := recordOf(t, c, "chat/1.pdf"); f.value(FieldCounterparty).Field != "" || len(f.Guesses) != 0 {
		t.Fatalf("the deleted name came back on its paper: %+v", f)
	}
	filledFrom(t, s, ctx, id, c, "chat/4.pdf", valdorsa)
	if v := senderOf(t, c, "chat/4.pdf"); v.Field == "" || labelNamesOf(t, s, ctx, id) != "Fattura, "+valdorsa {
		t.Fatalf("a new paper gives %+v, lists %s", v, labelNamesOf(t, s, ctx, id))
	}
}

// The papers of a label the person renamed and then deleted may still write its first name.
func TestARenamedLabelIsRefusedByBothNames(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	filledFrom(t, s, ctx, id, c, "chat/1.pdf", valdorsa)
	label := counterpartyNamed(t, s, id, valdorsa)[0]
	label.Name = "Il legnaiolo"
	saved(t, s, ctx, id, label)
	if err := s.DeleteLabel(ctx, id, label.ID); err != nil {
		t.Fatal(err)
	}
	doc := readAgain(t, s, ctx, id, c, "chat/1.pdf")
	fill(t, s, ctx, id, doc, []Value{foundSender(valdorsa)}, []Value{foundSender("il legnaiolo")})
	if f, _ := recordOf(t, c, "chat/1.pdf"); f.value(FieldCounterparty).Field != "" || len(f.Guesses) != 0 {
		t.Fatalf("came back: %+v", f)
	}
}

// A tag and a type go the same way, and a type is remembered as taken off the list.
func TestDeletingATagAndAType(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	tag, other := saved(t, s, ctx, id, Label{Kind: KindTag, Name: "Urgente"}), saved(t, s, ctx, id, Label{Kind: KindTag, Name: "Cantiere"})
	filledFrom(t, s, ctx, id, c, "chat/1.pdf", valdorsa)
	set := Diff{Set: []Value{{Field: FieldTag, ValueKey: tag.ID}, {Field: FieldTag, ValueKey: other.ID}}}
	if err := s.ApplyToDocuments(ctx, id, []string{docID("chat/1.pdf")}, set); err != nil {
		t.Fatal(err)
	}
	f, _ := recordOf(t, c, "chat/1.pdf")
	for _, label := range []string{tag.ID, f.value(FieldType).ValueKey} {
		if err := s.DeleteLabel(ctx, id, label); err != nil {
			t.Fatal(err)
		}
	}
	f, _ = recordOf(t, c, "chat/1.pdf")
	if !slices.Equal(f.keys(FieldTag), []string{other.ID}) || f.value(FieldType).Field != "" || f.value(FieldCounterparty).Field == "" {
		t.Fatalf("fields = %+v", f)
	}
	if _, left, err := s.FillTypes(ctx, id); err != nil || !slices.Equal(left, []string{"fattura"}) {
		t.Fatalf("left = %v, %v", left, err)
	}
}

// Another paper that may be of a name keeps the name when its label is cleaned up, a copy made in the
// same change too, and the person can still take it. One change may free two labels a paper guesses.
func TestAGuessKeepsANameThatWent(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	filledFrom(t, s, ctx, id, c, "chat/1.pdf", valdorsa)
	guesses := []Value{foundType("Fattura"), foundSender("LEGNAMI VALDORSA")}
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/2.pdf"), nil, guesses)
	if err := s.CopyRecord(ctx, id, "chat/2.pdf", "chat/1.pdf"); err != nil {
		t.Fatal(err)
	}
	if got := labelNamesOf(t, s, ctx, id); got != "" {
		t.Fatalf("lists = %q", got)
	}
	for _, key := range []string{"chat/1.pdf", "chat/2.pdf"} {
		f, _ := recordOf(t, c, key)
		if want := []string{"new:Fattura", "new:" + valdorsa}; !slices.Equal(guessKeys(f), want) || f.Guesses[1].Display != valdorsa {
			t.Fatalf("%s: guesses = %+v, want %v", key, f.Guesses, want)
		}
	}
	taken := Diff{Set: []Value{{Field: FieldCounterparty, ValueKey: "new:" + valdorsa}}}
	if err := s.ApplyToDocuments(ctx, id, []string{docID("chat/2.pdf")}, taken); err != nil {
		t.Fatal(err)
	}
	if got := labelNamesOf(t, s, ctx, id); got != valdorsa {
		t.Fatalf("lists = %q", got)
	}
}

// A label whose id does not come from its name, because the person gave the first of that name another,
// is refused by its name too when it goes.
func TestARefusedNameWithAnotherIdStaysRefused(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	filledFrom(t, s, ctx, id, c, "chat/1.pdf", valdorsa)
	first := counterpartyNamed(t, s, id, valdorsa)[0]
	first.Name = "Il legnaiolo"
	saved(t, s, ctx, id, first)
	filledFrom(t, s, ctx, id, c, "chat/2.pdf", valdorsa)
	second := senderOf(t, c, "chat/2.pdf")
	if second.ValueKey == first.ID {
		t.Fatal("the name found again is the renamed label")
	}
	if err := s.ApplyToDocuments(ctx, id, []string{docID("chat/2.pdf")}, Diff{Remove: []ValueRef{second.ref()}}); err != nil {
		t.Fatal(err)
	}
	fill(t, s, ctx, id, readAgain(t, s, ctx, id, c, "chat/2.pdf"), []Value{foundSender(valdorsa)}, nil)
	if v := senderOf(t, c, "chat/2.pdf"); v.Field != "" || labelNamesOf(t, s, ctx, id) != "Fattura, Il legnaiolo" {
		t.Fatalf("came back as %+v, lists %s", v, labelNamesOf(t, s, ctx, id))
	}
}

// A name typed by hand that Aura had added is given to the person, as they typed it.
func TestANameTypedByHandThatAuraHadAdded(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	filledFrom(t, s, ctx, id, c, "chat/1.pdf", valdorsa)
	added := counterpartyNamed(t, s, id, valdorsa)[0]
	typed := Label{Kind: KindCounterparty, Name: strings.ToUpper(valdorsa), Algorithm: rules.Any, Pattern: "valdorsa"}
	if got := saved(t, s, ctx, id, typed); got.ID != added.ID || got.Name != typed.Name {
		t.Fatalf("given %+v, want the label %s as typed", got, added.ID)
	}
	if err := s.Remove(ctx, id, "chat/1.pdf"); err != nil {
		t.Fatal(err)
	}
	if got := labelNamesOf(t, s, ctx, id); got != typed.Name {
		t.Fatalf("lists = %q: the name the person typed went", got)
	}
	if _, err := s.SaveLabel(ctx, id, Label{Kind: KindCounterparty, Name: valdorsa}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("err = %v, want a name already theirs refused", err)
	}
}

// The mark an open page compares moves when a paper is filled, and not when nothing happens.
func TestFieldsChangedAtMovesWithAFill(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	at := func() string {
		t.Helper()
		changed, err := s.FieldsChangedAt(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return changed
	}
	if got := at(); got != "" {
		t.Fatalf("an empty library changed at %q", got)
	}
	doc := duePaper(t, s, ctx, id, c, "chat/1.pdf")
	before := at()
	fill(t, s, ctx, id, doc, []Value{foundSender(valdorsa)}, nil)
	if after := at(); after <= before || at() != after {
		t.Fatalf("before the fill %q, after it %q", before, after)
	}
}

func TestDeletingALabelManyDocumentsHold(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	label := saved(t, s, ctx, id, Label{Kind: KindTag, Name: "Urgente"})
	documents := make([]string, 0, 120)
	for i := range 120 {
		key := fmt.Sprintf("chat/%03d.pdf", i)
		indexDocument(t, c, key, paperAt, "una nota")
		documents = append(documents, docID(key))
	}
	if err := s.ApplyToDocuments(ctx, id, documents, Diff{Set: []Value{{Field: FieldTag, ValueKey: label.ID}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteLabel(ctx, id, label.ID); err != nil {
		t.Fatal(err)
	}
	left, err := c.Query(ctx, "SELECT record_id FROM DocumentFields WHERE values.size() > 0 OR tags.size() > 0", nil)
	if err != nil || len(left) != 0 {
		t.Fatalf("%d documents still hold it, %v", len(left), err)
	}
}
