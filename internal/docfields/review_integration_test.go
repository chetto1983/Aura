//go:build arcadedb_integration

package docfields

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// reviewAll confirms documents as they stand.
func reviewAll(s *Store, ctx context.Context, id string, documentIDs ...string) error {
	recordIDs, err := s.documentRecords(ctx, id, documentIDs)
	for _, recordID := range recordIDs {
		err = errors.Join(err, reviewRecord(s, ctx, id, recordID))
	}
	return err
}

func reviewRecord(s *Store, ctx context.Context, id, recordID string) error {
	c, err := s.client(ctx, id)
	if err != nil {
		return err
	}
	records, err := load(ctx, c, []string{recordID})
	if err != nil {
		return err
	}
	var shown []ValueRef
	for _, v := range records[0].Values {
		shown = append(shown, v.ref())
	}
	_, err = s.confirm(ctx, id, recordID, shown)
	return err
}

// "Va bene" confirms what the person saw. A value that changed since is not confirmed by it, and the
// document stays to be checked with those they saw taken.
func TestAReviewConfirmsWhatWasShown(t *testing.T) {
	date, other := ValueRef{FieldDocumentDate, "2026-04-14"}, ValueRef{FieldDocumentDate, "2026-05-05"}
	number := ValueRef{"custom:cf-1", "7"}
	for name, tc := range map[string]struct {
		shown     []ValueRef
		confirmed bool
		taken     []string
	}{
		"all of it":                   {[]ValueRef{number, date}, true, []string{"2026-04-14", "7"}},
		"twice the same":              {[]ValueRef{date, number, date}, true, []string{"2026-04-14", "7"}},
		"another date":                {[]ValueRef{other, number}, false, []string{"7"}},
		"a value it has no more":      {[]ValueRef{date, number, {FieldTag, "gone"}}, false, []string{"2026-04-14", "7"}},
		"without one that came":       {[]ValueRef{date}, false, []string{"2026-04-14"}},
		"nothing, on an empty page":   {nil, false, nil},
		"nothing it has, all changed": {[]ValueRef{other}, false, nil},
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx, id, c := indexedLibrary(t)
			fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/a.pdf"),
				[]Value{foundDate("2026-04-14"), {Field: "custom:cf-1", ValueKey: "7", SetBy: SetByExtractor}}, []Value{foundType("Lettera")})
			confirmed, err := s.ReviewDocument(ctx, id, docID("chat/a.pdf"), tc.shown)
			f, _ := recordOf(t, c, "chat/a.pdf")
			var taken []string
			for _, v := range f.Values {
				if v.reviewed() {
					taken = append(taken, v.ValueKey)
				}
			}
			if err != nil || confirmed != tc.confirmed || (f.ReviewedAt != nil) != tc.confirmed || !slices.Equal(taken, tc.taken) || len(f.Values) != 2 {
				t.Fatalf("confirmed %v, %v, %+v", confirmed, err, f)
			}
			if inbox := listedKeys(t, s, ctx, id, ListQuery{Inbox: true}); (len(inbox) == 0) != tc.confirmed {
				t.Fatalf("to check = %v", inbox)
			}
		})
	}
}

// The page saved a guess under its name, and shows that name still: the label it became is what it saw.
func TestAReviewKnowsANameByItsLabel(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/a.pdf"), []Value{foundSender(valdorsa)}, []Value{foundType("Lettera")})
	byHand(t, s, ctx, id, Diff{Set: []Value{{Field: FieldType, ValueKey: "new:Lettera"}}})
	shown := []ValueRef{{FieldType, "new:Lettera"}, {FieldCounterparty, senderOf(t, c, "chat/a.pdf").ValueKey}}
	if confirmed, err := s.ReviewDocument(ctx, id, docID("chat/a.pdf"), shown); err != nil || !confirmed {
		t.Fatalf("confirmed %v, %v", confirmed, err)
	}
	labels, err := s.Labels(ctx, id, KindCounterparty)
	if err != nil || len(labels) != 1 || labels[0].AddedByAura {
		t.Fatalf("the name they confirmed is theirs: %+v, %v", labels, err)
	}
	// A name the document does not hold makes no label.
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/b.pdf"), nil, nil)
	if confirmed, err := s.ReviewDocument(ctx, id, docID("chat/b.pdf"), []ValueRef{{FieldType, "new:Polizza"}}); err != nil || confirmed {
		t.Fatalf("confirmed %v, %v", confirmed, err)
	}
	if names := typeNames(t, s, ctx, id); !slices.Equal(names, []string{"Lettera"}) {
		t.Fatalf("types = %v", names)
	}
}

// A label deleted before its documents were let go of left an id that names nothing: it holds back no
// confirmation, and goes with it.
func TestAReviewDropsAValueThatNamesNothing(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/a.pdf"), []Value{foundType("Fattura"), foundDate("2026-04-14")}, nil)
	f, _ := recordOf(t, c, "chat/a.pdf")
	dead := Value{Field: FieldCounterparty, ValueKey: "lbl-dead", SetBy: SetByClassifier}
	f.Values = append(f.Values, dead, Value{Field: FieldTag, ValueKey: "tag-dead", SetBy: SetByOperator})
	sc := newScript()
	sc.writeFields(&f, s.now())
	if _, err := c.Script(ctx, sc.text(), sc.params); err != nil {
		t.Fatal(err)
	}
	var shown []ValueRef
	for _, v := range f.Values {
		shown = append(shown, v.ref())
	}
	if confirmed, err := s.ReviewDocument(ctx, id, docID("chat/a.pdf"), shown); err != nil || !confirmed {
		t.Fatalf("confirmed %v, %v", confirmed, err)
	}
	if f, _ = recordOf(t, c, "chat/a.pdf"); len(f.Values) != 2 || !f.Values[0].Accepted || !f.Values[1].Accepted {
		t.Fatalf("record = %+v", f)
	}
}

func TestAReviewOfNothingKnown(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	duePaper(t, s, ctx, id, c, "chat/a.pdf")
	if _, err := s.ReviewDocument(ctx, id, "doc:elsewhere", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.ReviewDocument(ctx, id, docID("chat/a.pdf"), []ValueRef{{"title", "x"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
}

// Aura withdrew what the person saw before they took it off: it is refused all the same, and does not come
// back. In an edit of several documents, one that does not hold a value refuses nothing.
func TestWhatThePersonTookOffIsRefusedAlsoWhenItWentBefore(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	furgone := saved(t, s, ctx, id, Label{Kind: KindTag, Name: "Furgone"})
	date, tag := ValueRef{FieldDocumentDate, "2026-04-14"}, ValueRef{FieldTag, furgone.ID}
	for _, key := range []string{"chat/a.pdf", "chat/b.pdf"} {
		fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, key), []Value{foundType("Fattura")}, nil)
	}
	byHand(t, s, ctx, id, Diff{Remove: []ValueRef{date, tag}})
	f, _ := recordOf(t, c, "chat/a.pdf")
	if !f.rejected(date) || !f.rejected(tag) || len(f.Rejections) != 2 || len(f.Values) != 1 {
		t.Fatalf("record = %+v", f)
	}
	if err := s.ApplyToDocuments(ctx, id, []string{docID("chat/a.pdf"), docID("chat/b.pdf")}, Diff{Remove: []ValueRef{date, tag}}); err != nil {
		t.Fatal(err)
	}
	if f, _ = recordOf(t, c, "chat/b.pdf"); len(f.Rejections) != 0 {
		t.Fatalf("refused %+v", f.Rejections)
	}
	// A bulk edit whose selection came down to one document names what the whole filter showed.
	if err := s.ApplyToDocuments(ctx, id, []string{docID("chat/b.pdf")}, Diff{Remove: []ValueRef{date, tag}}); err != nil {
		t.Fatal(err)
	}
	if f, _ = recordOf(t, c, "chat/b.pdf"); len(f.Rejections) != 0 {
		t.Fatalf("a bulk edit of one refused %+v", f.Rejections)
	}
}

// The person cleared the date they saw while Aura put another: the field is empty, and neither date comes
// back. One field set and another cleared are each what they say.
func TestAClearedFieldIsClearWhateverItHolds(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/a.pdf"), []Value{foundDate("2026-04-14"), foundType("Fattura")}, nil)
	byHand(t, s, ctx, id, Diff{Remove: []ValueRef{{Field: FieldDocumentDate, ValueKey: "2026-01-01"}}})
	f, _ := recordOf(t, c, "chat/a.pdf")
	if f.value(FieldDocumentDate).Field != "" || f.value(FieldType).Field == "" ||
		!f.rejected(ValueRef{FieldDocumentDate, "2026-04-14"}) || !f.rejected(ValueRef{FieldDocumentDate, "2026-01-01"}) {
		t.Fatalf("record = %+v", f)
	}
	byHand(t, s, ctx, id, Diff{Set: []Value{{Field: FieldDocumentDate, ValueKey: "2026-06-06"}}, Remove: []ValueRef{{Field: FieldDocumentDate, ValueKey: "2026-02-02"}}})
	if f, _ = recordOf(t, c, "chat/a.pdf"); f.value(FieldDocumentDate).ValueKey != "2026-06-06" {
		t.Fatalf("set, and cleared at once: %+v", f)
	}
}

// A bulk edit clears a field naming every value the selection held: a document refuses its own alone.
func TestClearingAFieldInBulkRefusesEachItsOwn(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	f := Fields{Values: []Value{{Field: FieldDocumentDate, ValueKey: "2026-02-02", SetBy: SetByClassifier}}}
	f.apply(Diff{Remove: []ValueRef{{FieldDocumentDate, "2026-01-01"}, {FieldDocumentDate, "2026-02-02"}}}, SetByOperator, now)
	if len(f.Values) != 0 || !slices.Equal(f.Rejections, []ValueRef{{FieldDocumentDate, "2026-02-02"}}) {
		t.Fatalf("fields = %+v", f)
	}
	f = Fields{}
	f.apply(Diff{Remove: []ValueRef{{FieldDocumentDate, "2026-01-01"}}}, SetByOperator, now)
	if len(f.Rejections) != 0 {
		t.Fatalf("an empty field refused %+v", f.Rejections)
	}
}
