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

func lookAgain(t *testing.T, s *Store, ctx context.Context, id string, changes ...Change) {
	t.Helper()
	for _, changed := range changes {
		if err := s.LookAgain(ctx, id, changed); err != nil {
			t.Fatal(err)
		}
	}
}

// indexedAgain gives the paper of key other bytes, or the same, at a later time, and runs the rules.
func indexedAgain(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client, key, at, sha string) {
	t.Helper()
	if _, err := c.Command(ctx, "UPDATE IndexedDocument SET indexed_at = :at, raw_sha256 = :sha WHERE source_key = :k",
		map[string]any{"at": at, "sha": sha, "k": key}); err != nil {
		t.Fatal(err)
	}
	runPass(t, s, ctx, id)
}

func staleRefs(f Fields) []ValueRef {
	var refs []ValueRef
	for _, v := range f.Values {
		if v.ByAura() {
			refs = append(refs, v.ref())
		}
	}
	return refs
}

func valueKeys(f Fields) []string {
	keys := []string{}
	for _, v := range f.Values {
		keys = append(keys, v.Field+"="+v.ValueKey)
	}
	slices.Sort(keys)
	return keys
}

// Every paper filled and not confirmed is due once more, whatever model there is, and no other: ten
// changes in a row are one more reading, and a daemon started meanwhile knows of them.
func TestAChangeMakesTheWaitingPapersDueOnce(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	for _, key := range []string{"chat/a.pdf", "chat/b.pdf", "chat/confirmed.pdf", "chat/skipped.pdf", "chat/before.pdf"} {
		fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, key), nil, nil)
	}
	if err := reviewAll(s, ctx, id, docID("chat/confirmed.pdf")); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"skipped", "before"} {
		if _, err := c.Command(ctx, "UPDATE IndexedDocument SET df_fill = :s WHERE source_key = :k", map[string]any{"s": state, "k": "chat/" + state + ".pdf"}); err != nil {
			t.Fatal(err)
		}
	}
	if due := dueKeys(t, s, ctx, id, both); len(due) != 0 {
		t.Fatalf("due before any change: %v", due)
	}
	for range 5 {
		lookAgain(t, s, ctx, id, ChangedTags, ChangedTypes)
	}
	restarted := New(s.tenants)
	if due := dueKeys(t, restarted, ctx, id, Models{}); !slices.Equal(due, []string{"chat/a.pdf", "chat/b.pdf"}) {
		t.Fatalf("due = %v, want the two that wait", due)
	}
	if inbox := listedKeys(t, s, ctx, id, ListQuery{Inbox: true}); len(inbox) != 2 {
		t.Fatalf("to check = %v: a paper left the list while it is read again", inbox)
	}
	docs, err := restarted.FillDue(ctx, id, 10, both)
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range docs {
		fill(t, restarted, ctx, id, doc, nil, nil)
	}
	if due := dueKeys(t, s, ctx, id, both); len(due) != 0 {
		t.Fatalf("read again, and due still: %v", due)
	}
}

func TestTwoChangesAtOnceAreBothCounted(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	errs := make(chan error, 8)
	for range 8 {
		go func() { errs <- New(s.tenants).LookAgain(ctx, id, ChangedTags) }()
	}
	for range 8 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if seen, err := readLooks(ctx, c); err != nil || seen.last() != 8 {
		t.Fatalf("counted %v, %v", seen, err)
	}
}

// A change that comes while a paper is being read: it was read against the old list, so it stays due.
func TestAChangeDuringTheReadingLeavesThePaperDue(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/a.pdf"), nil, nil)
	lookAgain(t, s, ctx, id, ChangedTags)
	doc, _ := onlyDue(t, s, ctx, id, both)
	lookAgain(t, s, ctx, id, ChangedTypes)
	fill(t, s, ctx, id, doc, []Value{foundType("Fattura")}, nil)
	if f, _ := recordOf(t, c, "chat/a.pdf"); f.value(FieldType).Field == "" {
		t.Fatalf("what was found meanwhile was lost: %+v", f)
	}
	doc, due := onlyDue(t, s, ctx, id, both)
	if !due || doc.Filled || !slices.Equal(doc.ChatFor, []string{FieldType}) {
		t.Fatalf("due %v, %+v", due, doc)
	}
}

// The chat model is asked again for what a change opened, and a tag opens nothing. A paper it was never
// asked about waits for all, whatever changes.
func TestAChangeSaysWhatTheChatModelIsAskedAgain(t *testing.T) {
	profile := []string{FieldCounterparty, FieldDocumentDate}
	for name, tc := range map[string]struct {
		waits   Models
		changes []Change
		chat    bool
		fields  []string
	}{
		"a tag":                       {Models{}, []Change{ChangedTags}, false, nil},
		"a type":                      {Models{}, []Change{ChangedTypes}, true, []string{FieldType}},
		"the profile":                 {Models{}, []Change{ChangedProfile}, true, profile},
		"the profile, then a tag":     {Models{}, []Change{ChangedProfile, ChangedTags}, true, profile},
		"both":                        {Models{}, []Change{ChangedProfile, ChangedTypes}, true, []string{FieldCounterparty, FieldDocumentDate, FieldType}},
		"a tag, and never asked":      {Models{Chat: true}, []Change{ChangedTags}, true, nil},
		"a type, and never asked":     {Models{Chat: true}, []Change{ChangedTypes}, true, nil},
		"a tag, and none was there":   {both, []Change{ChangedTags}, true, nil},
		"nothing, and it still waits": {Models{Chat: true}, nil, true, nil},
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx, id, c := indexedLibrary(t)
			fillWaiting(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/a.pdf"), Filling{Waits: tc.waits})
			lookAgain(t, s, ctx, id, tc.changes...)
			doc, due := onlyDue(t, s, ctx, id, both)
			if !due || doc.Waits.Chat != tc.chat || !slices.Equal(doc.ChatFor, tc.fields) || doc.Waits.Decision != (len(tc.changes) > 0) {
				t.Fatalf("due %v, waits %+v for %v", due, doc.Waits, doc.ChatFor)
			}
			// The decision model has read it, and it waits for the chat model alone, for the same fields.
			fillWaiting(t, s, ctx, id, doc, Filling{Waits: Models{Chat: doc.Waits.Chat}, ChatFor: doc.ChatFor})
			if doc, due = onlyDue(t, s, ctx, id, both); due != tc.chat || !slices.Equal(doc.ChatFor, tc.fields) || due && !doc.Filled {
				t.Fatalf("read once: due %v, %+v", due, doc)
			}
			if !due {
				return
			}
			fillWaiting(t, s, ctx, id, doc, Filling{})
			if doc, due = onlyDue(t, s, ctx, id, both); due {
				t.Fatalf("answered, and due: %+v", doc)
			}
			lookAgain(t, s, ctx, id, ChangedTypes)
			if doc, _ = onlyDue(t, s, ctx, id, both); !slices.Equal(doc.ChatFor, []string{FieldType}) {
				t.Fatalf("a later type opens %v", doc.ChatFor)
			}
		})
	}
}

// The ingest reads a whole library again: the same bytes are not asked about again, and still wait for
// what they waited for. Other bytes are, and so is a change of the lists.
func TestTheSameBytesAreNotReadAgain(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	duePaper(t, s, ctx, id, c, "chat/a.pdf")
	indexedAgain(t, s, ctx, id, c, "chat/a.pdf", paperAt, "aa")
	doc, _ := onlyDue(t, s, ctx, id, both)
	fillWaiting(t, s, ctx, id, doc, Filling{Waits: Models{Chat: true}})

	indexedAgain(t, s, ctx, id, c, "chat/a.pdf", "2026-12-28 10:00:00.000", "aa")
	if _, due := onlyDue(t, s, ctx, id, Models{Decision: true}); due {
		t.Fatal("the same bytes are read again")
	}
	doc, due := onlyDue(t, s, ctx, id, both)
	if !due || !doc.Filled || doc.Waits != (Models{Chat: true}) {
		t.Fatalf("the same bytes wait for %+v, due %v", doc.Waits, due)
	}
	fillWaiting(t, s, ctx, id, doc, Filling{})
	lookAgain(t, s, ctx, id, ChangedTags)
	if doc, due = onlyDue(t, s, ctx, id, both); !due {
		t.Fatal("a change does not reach a paper indexed again")
	}
	fillWaiting(t, s, ctx, id, doc, Filling{})
	indexedAgain(t, s, ctx, id, c, "chat/a.pdf", "2026-12-28 11:00:00.000", "bb")
	if doc, due = onlyDue(t, s, ctx, id, Models{}); !due || doc.Filled || !doc.Again || doc.Waits != both || doc.ChatFor != nil {
		t.Fatalf("other bytes: due %v, %+v", due, doc)
	}
}

// The same bytes read better, by another version of the reader or of its OCR, are another text.
func TestTheSameBytesWithAnotherTextAreReadAgain(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	textIs := func(sha any) {
		t.Helper()
		if _, err := c.Command(ctx, "UPDATE IndexedDocument SET normalized_text_sha256 = :sha", map[string]any{"sha": sha}); err != nil {
			t.Fatal(err)
		}
	}
	duePaper(t, s, ctx, id, c, "chat/a.pdf")
	textIs("t1")
	indexedAgain(t, s, ctx, id, c, "chat/a.pdf", paperAt, "aa")
	doc, _ := onlyDue(t, s, ctx, id, both)
	fillWaiting(t, s, ctx, id, doc, Filling{})
	indexedAgain(t, s, ctx, id, c, "chat/a.pdf", "2026-12-28 10:00:00.000", "aa")
	if _, due := onlyDue(t, s, ctx, id, both); due {
		t.Fatal("the same text is read again")
	}
	textIs("t2")
	if doc, due := onlyDue(t, s, ctx, id, both); !due || doc.Filled {
		t.Fatalf("another text: due %v, %+v", due, doc)
	}
}

// Changes spread over an hour find the papers read at different counts: the one read longest ago is next,
// however old it is.
func TestThePaperReadLongestAgoIsNext(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/a-old.pdf"), nil, nil)
	lookAgain(t, s, ctx, id, ChangedTags)
	indexDocument(t, c, "chat/b-newer.pdf", "2026-12-28 09:00:00.000", "Fattura")
	runPass(t, s, ctx, id)
	docs, err := s.FillDue(ctx, id, 1, both)
	if err != nil || len(docs) != 1 || docs[0].SourceKey != "chat/b-newer.pdf" {
		t.Fatalf("due = %+v, %v", docs, err)
	}
	fill(t, s, ctx, id, docs[0], nil, nil)
	lookAgain(t, s, ctx, id, ChangedTags)
	if due := dueKeys(t, s, ctx, id, both); !slices.Equal(due, []string{"chat/a-old.pdf", "chat/b-newer.pdf"}) {
		t.Fatalf("due = %v", due)
	}
}

// Saving a rule puts it before what Aura had read of the papers there are.
func TestARuleSavedLaterReplacesWhatAuraRead(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/a.pdf"), []Value{foundType("Lettera"), foundDate("2026-04-14")}, nil)
	bolla := saved(t, s, ctx, id, Label{Kind: KindType, Name: "Bolla", Algorithm: rules.Any, Pattern: "fattura", CaseInsensitive: true})
	for _, want := range []int{1, 0} {
		if result, err := s.RunRule(ctx, id, bolla.ID); err != nil || result.Suggested != want {
			t.Fatalf("suggested %+v, %v, want %d", result, err, want)
		}
	}
	f, _ := recordOf(t, c, "chat/a.pdf")
	if kind := f.value(FieldType); kind.ValueKey != bolla.ID || kind.SetBy != "rule:"+bolla.ID || len(f.Values) != 2 {
		t.Fatalf("record = %+v", f)
	}
	if names := labelNamesOf(t, s, ctx, id); names != "Bolla" {
		t.Fatalf("on the lists: %s; Aura's type nobody has goes", names)
	}
}

// Two hundred papers to look at again do not hold a new one behind them, and those that only wait for the
// chat model come last.
func TestANewPaperComesFirst(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	put := func(key, at string, waits Models) {
		indexDocument(t, c, key, at, "Fattura")
		runPass(t, s, ctx, id)
		docs, err := s.FillDue(ctx, id, 1, both)
		if err != nil || len(docs) != 1 || docs[0].SourceKey != key {
			t.Fatalf("due = %+v, %v", docs, err)
		}
		fillWaiting(t, s, ctx, id, docs[0], Filling{Waits: waits})
	}
	put("chat/again.pdf", "2026-12-27 10:00:03.000", Models{})
	put("chat/chat.pdf", "2026-12-27 10:00:09.000", Models{Chat: true})
	put("chat/decision.pdf", "2026-12-27 10:00:02.000", Models{Decision: true})
	indexDocument(t, c, "chat/new-1.pdf", "2026-12-27 10:00:00.000", "Fattura")
	indexDocument(t, c, "chat/new-2.pdf", "2026-12-27 10:00:01.000", "Fattura")
	runPass(t, s, ctx, id)
	want := []string{"chat/new-2.pdf", "chat/new-1.pdf", "chat/decision.pdf", "chat/chat.pdf"}
	if due := dueKeys(t, s, ctx, id, both); !slices.Equal(due, want) {
		t.Fatalf("due = %v, want %v", due, want)
	}
	lookAgain(t, s, ctx, id, ChangedTags)
	want = []string{"chat/new-2.pdf", "chat/new-1.pdf", "chat/chat.pdf", "chat/again.pdf", "chat/decision.pdf"}
	if due := dueKeys(t, s, ctx, id, both); !slices.Equal(due, want) {
		t.Fatalf("after a change, due = %v, want %v", due, want)
	}
}

// What Aura put and nobody confirmed gives way to the new answer, or goes. What the person, a rule or a
// copy put does not, and what they refused does not come back.
func TestANewReadingReplacesWhatAuraPut(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	urgente, furgone := saved(t, s, ctx, id, Label{Kind: KindTag, Name: "Urgente"}), saved(t, s, ctx, id, Label{Kind: KindTag, Name: "Furgone"})
	first := duePaper(t, s, ctx, id, c, "chat/a.pdf")
	fill(t, s, ctx, id, first, []Value{foundType("Fattura"), foundSender(valdorsa), foundDate("2026-04-14"), found(FieldTag, urgente.ID)}, nil)
	held, _ := recordOf(t, c, "chat/a.pdf")
	lookAgain(t, s, ctx, id, ChangedTags)
	doc, _ := onlyDue(t, s, ctx, id, both)
	fillWaiting(t, s, ctx, id, doc, Filling{Values: []Value{foundType("FATTURA"), foundSender("Ferrobruno"), found(FieldTag, furgone.ID)},
		Guesses: []Value{foundDate("2026-05-01")}, Stale: staleRefs(doc.Record)})

	f, _ := recordOf(t, c, "chat/a.pdf")
	kind, sender := f.value(FieldType), f.value(FieldCounterparty)
	if kind.ValueKey != held.value(FieldType).ValueKey || !kind.SetAt.Equal(held.value(FieldType).SetAt) || f.value(FieldDocumentDate).Field != "" ||
		sender.ValueKey == held.value(FieldCounterparty).ValueKey || !slices.Equal(guessKeys(f), []string{"2026-05-01"}) ||
		f.index(ValueRef{FieldTag, urgente.ID}) >= 0 || f.index(ValueRef{FieldTag, furgone.ID}) < 0 {
		t.Fatalf("read again = %+v", f)
	}
	if names := labelNamesOf(t, s, ctx, id); names != "Fattura, Ferrobruno" {
		t.Fatalf("on the lists: %s; the sender nobody has went", names)
	}
	history, err := s.History(ctx, id, f.RecordID)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, e := range history[4:] {
		said = append(said, fmt.Sprintf("%s %s by %s, before %v", e.Action, e.Field, e.Actor, e.Before != nil))
	}
	slices.Sort(said)
	want := []string{"removed document_date by extractor, before true", "removed tag by classifier, before true",
		"set counterparty by classifier, before true", "set tag by classifier, before false"}
	if !slices.Equal(said, want) || len(f.Rejections) != 0 {
		t.Fatalf("history = %q, refused %v", said, f.Rejections)
	}
}

func TestANewReadingLeavesWhatIsNotAuras(t *testing.T) {
	for name, tc := range map[string]struct {
		put  func(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client)
		want string
	}{
		"the person's": {func(t *testing.T, s *Store, ctx context.Context, id string, _ *arcadedb.Client) {
			byHand(t, s, ctx, id, Diff{Set: []Value{{Field: FieldDocumentDate, ValueKey: "2026-03-03"}}})
		}, "2026-03-03"},
		"accepted": {func(t *testing.T, s *Store, ctx context.Context, id string, _ *arcadedb.Client) {
			byHand(t, s, ctx, id, Diff{Set: []Value{{Field: FieldDocumentDate, ValueKey: "2026-04-14"}}})
		}, "2026-04-14"},
		"a rule's": {func(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client) {
			setProvenance(t, s, ctx, c, "rule:lbl")
		}, "2026-04-14"},
		"a copy's": {func(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client) {
			setProvenance(t, s, ctx, c, SetByCopied)
		}, "2026-04-14"},
		"refused": {func(t *testing.T, s *Store, ctx context.Context, id string, _ *arcadedb.Client) {
			byHand(t, s, ctx, id, Diff{Set: []Value{{Field: FieldDocumentDate, ValueKey: "2026-05-05"}}})
			byHand(t, s, ctx, id, Diff{Remove: []ValueRef{{Field: FieldDocumentDate, ValueKey: "2026-05-05"}}})
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx, id, c := indexedLibrary(t)
			fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/a.pdf"), []Value{foundDate("2026-04-14")}, nil)
			lookAgain(t, s, ctx, id, ChangedTags)
			doc, _ := onlyDue(t, s, ctx, id, both)
			// The hand comes while the model reads.
			tc.put(t, s, ctx, id, c)
			fillWaiting(t, s, ctx, id, doc, Filling{Values: []Value{foundDate("2026-05-05")}, Stale: staleRefs(doc.Record)})
			if f, _ := recordOf(t, c, "chat/a.pdf"); f.value(FieldDocumentDate).ValueKey != tc.want {
				t.Fatalf("record = %+v, want %q", f, tc.want)
			}
		})
	}
}

// setProvenance says of what chat/a.pdf holds that by put it.
func setProvenance(t *testing.T, s *Store, ctx context.Context, c *arcadedb.Client, by string) {
	t.Helper()
	f, _ := recordOf(t, c, "chat/a.pdf")
	for i := range f.Values {
		f.Values[i].SetBy = by
	}
	sc := newScript()
	sc.writeFields(&f, s.now())
	if _, err := c.Script(ctx, sc.text(), sc.params); err != nil {
		t.Fatal(err)
	}
}

// The rules pass reads a header once. A paper read again has what it says now: an own firm among its
// parties is no sender.
func TestAPaperReadAgainHasItsHeader(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	officeLabels(t, s, ctx, id, c)
	var own []string
	s.WithOwnNames(func(context.Context, string) (func(string) bool, error) {
		return func(name string) bool { return slices.Contains(own, name) }, nil
	})
	indexDocument(t, c, "chat/a.pdf", paperAt, "una nota", "Cliente: Bianchi SRL", "Fornitore: Verdi SpA", "Data emissione: 12/01/2026", "Stato: pagata")
	runPass(t, s, ctx, id)
	docs, err := s.FillDue(ctx, id, 10, both)
	if err != nil || len(docs) != 1 || !docs[0].Again {
		t.Fatalf("due = %+v, %v", docs, err)
	}
	header := Fields{Values: docs[0].Header}
	if got := valueKeys(docs[0].Record); len(got) != 3 || header.value(FieldCounterparty).ref() != docs[0].Record.value(FieldCounterparty).ref() ||
		header.value("custom:cf-stato").ValueKey != "pagata" || header.value(FieldDocumentDate).ValueKey != "2026-01-12" {
		t.Fatalf("holds %v, header %+v", got, docs[0].Header)
	}
	fill(t, s, ctx, id, docs[0], nil, nil)
	own = []string{"Bianchi SRL"}
	lookAgain(t, s, ctx, id, ChangedProfile)
	if docs, err = s.FillDue(ctx, id, 10, both); err != nil || len(docs) != 1 {
		t.Fatalf("due = %+v, %v", docs, err)
	}
	if header = (Fields{Values: docs[0].Header}); header.value(FieldCounterparty).ValueKey != "new:Verdi SpA" {
		t.Fatalf("header = %+v", docs[0].Header)
	}
	// What the person refused says nothing any more: the field is asked.
	byHand(t, s, ctx, id, Diff{Remove: []ValueRef{{FieldCounterparty, "new:Verdi SpA"}, {FieldDocumentDate, "2026-01-12"}}})
	if docs, err = s.FillDue(ctx, id, 10, both); err != nil || len(docs) != 1 {
		t.Fatalf("due = %+v, %v", docs, err)
	}
	if header = (Fields{Values: docs[0].Header}); len(header.Values) != 1 || header.value("custom:cf-stato").ValueKey != "pagata" {
		t.Fatalf("header = %+v", docs[0].Header)
	}
}

// A tag is only the person's: one deleted while a paper is read is not made again, one renamed is given
// under its new name, and one taken off a paper does not come back on it.
func TestAuraMakesNoTag(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	tag := func(name string) (Label, Value) {
		label := saved(t, s, ctx, id, Label{Kind: KindTag, Name: name})
		v := found(FieldTag, label.ID)
		v.Display = name
		return label, v
	}
	deleted, asDeleted := tag("Deleted")
	renamed, asRenamed := tag("Renamed")
	refused, asRefused := tag("Refused")
	unsure, asUnsure := tag("Unsure")
	doc := duePaper(t, s, ctx, id, c, "chat/a.pdf")
	byHand(t, s, ctx, id, Diff{Set: []Value{{Field: FieldTag, ValueKey: refused.ID}}})
	byHand(t, s, ctx, id, Diff{Remove: []ValueRef{{Field: FieldTag, ValueKey: refused.ID}}})
	renamed.Name = "Furgone"
	saved(t, s, ctx, id, renamed)
	for _, label := range []Label{deleted, unsure} {
		if err := s.DeleteLabel(ctx, id, label.ID); err != nil {
			t.Fatal(err)
		}
	}
	fill(t, s, ctx, id, doc, []Value{asDeleted, asRenamed, asRefused}, []Value{asUnsure})
	f, _ := recordOf(t, c, "chat/a.pdf")
	if !slices.Equal(valueKeys(f), []string{"tag=" + renamed.ID}) || len(f.Guesses) != 0 {
		t.Fatalf("record = %+v", f)
	}
	tags, err := s.Labels(ctx, id, KindTag)
	if err != nil || len(tags) != 2 {
		t.Fatalf("tags = %+v, %v", tags, err)
	}
	if one, err := s.Document(ctx, id, docID("chat/a.pdf")); err != nil || one.Values[0].SetBy != SetByClassifier {
		t.Fatalf("document = %+v, %v", one, err)
	}
}

func TestTheThirtyTagsMostUsedAreAsked(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	var labels []Label
	for i := range maxFillTags {
		labels = append(labels, saved(t, s, ctx, id, Label{Kind: KindTag, Name: fmt.Sprintf("tag %02d", i)}))
	}
	if tags, err := s.FillTags(ctx, id); err != nil || len(tags) != maxFillTags {
		t.Fatalf("%d tags, %v; one nobody holds is asked too", len(tags), err)
	}
	for i := maxFillTags; i < 40; i++ {
		labels = append(labels, saved(t, s, ctx, id, Label{Kind: KindTag, Name: fmt.Sprintf("tag %02d", i)}))
	}
	duePaper(t, s, ctx, id, c, "chat/a.pdf")
	byHand(t, s, ctx, id, Diff{Set: []Value{{Field: FieldTag, ValueKey: labels[39].ID}, {Field: FieldTag, ValueKey: labels[35].ID}}})
	waitForIndexes(t, c)
	tags, err := s.FillTags(ctx, id)
	if err != nil || len(tags) != maxFillTags || tags[0].Name != "tag 35" || tags[1].Name != "tag 39" || tags[2].Name != "tag 00" || tags[29].Name != "tag 27" {
		t.Fatalf("tags = %+v, %v", tags, err)
	}
}

// The same file loaded again under its name, renamed and moved: what the person confirmed stays, and what
// Aura had put is there to be found again.
func TestAFileLoadedAgainRenamedOrMoved(t *testing.T) {
	for name, change := range map[string]func(*testing.T, *Store, context.Context, string, *arcadedb.Client) string{
		"loaded again": func(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client) string {
			indexedAgain(t, s, ctx, id, c, "chat/a.pdf", laterAt, "other bytes")
			return "chat/a.pdf"
		},
		"moved": func(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client) string {
			if err := s.Move(ctx, id, "chat/a.pdf", "clienti/b.pdf"); err != nil {
				t.Fatal(err)
			}
			if _, err := c.Command(ctx, "DELETE FROM IndexedDocument WHERE source_key = 'chat/a.pdf'", nil); err != nil {
				t.Fatal(err)
			}
			indexDocument(t, c, "clienti/b.pdf", laterAt, "Fattura")
			runPass(t, s, ctx, id)
			return "clienti/b.pdf"
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx, id, c := indexedLibrary(t)
			fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/a.pdf"), []Value{foundType("Fattura"), foundDate("2026-04-14")}, nil)
			byHand(t, s, ctx, id, Diff{Set: []Value{{Field: FieldDocumentDate, ValueKey: "2026-04-14"}}})
			key := change(t, s, ctx, id, c)
			doc, due := onlyDue(t, s, ctx, id, both)
			if !due || doc.SourceKey != key || !doc.Again || doc.Waits != both || len(doc.Record.Values) != 2 {
				t.Fatalf("due %v, %+v", due, doc)
			}
			fillWaiting(t, s, ctx, id, doc, Filling{Values: []Value{foundType("Contratto"), foundDate("2026-05-05")}, Stale: staleRefs(doc.Record)})
			f, _ := recordOf(t, c, key)
			if got := typeNames(t, s, ctx, id); !slices.Equal(got, []string{"Contratto"}) || f.value(FieldDocumentDate).ValueKey != "2026-04-14" {
				t.Fatalf("types %v, %+v", got, f)
			}

			if err := reviewAll(s, ctx, id, docID(key)); err != nil {
				t.Fatal(err)
			}
			indexedAgain(t, s, ctx, id, c, key, "2026-12-28 12:00:00.000", "third bytes")
			lookAgain(t, s, ctx, id, ChangedProfile)
			if doc, due := onlyDue(t, s, ctx, id, both); due {
				t.Fatalf("a confirmed document is read: %+v", doc)
			}
		})
	}
}

// What stayed because no model could be asked is marked, and found again when there is one.
func TestWhatAnEarlierReadingPutIsRemembered(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/a.pdf"), []Value{foundType("Fattura")}, nil)
	if _, due := onlyDue(t, s, ctx, id, both); due {
		t.Fatal("due with nothing changed")
	}
	lookAgain(t, s, ctx, id, ChangedTypes)
	doc, _ := onlyDue(t, s, ctx, id, Models{})
	fillWaiting(t, s, ctx, id, doc, Filling{Waits: Models{Decision: true}, Again: true})
	doc, due := onlyDue(t, s, ctx, id, Models{Decision: true})
	if !due || !doc.Filled || !doc.Again {
		t.Fatalf("due %v, %+v", due, doc)
	}
	fillWaiting(t, s, ctx, id, doc, Filling{Waits: Models{Decision: true}})
	if doc, _ = onlyDue(t, s, ctx, id, both); doc.Again {
		t.Fatalf("found again, and still marked: %+v", doc)
	}
}

// A paper that waits for its tags alone, or for the chat model with what is open on it, says so to the
// next daemon. A change of the lists, or other bytes, has it read in full.
func TestWhatIsStillToBeAskedStandsOnTheRow(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	waits := Filling{Waits: both, ChatFor: []string{FieldType, FieldTag}, TagsOnly: true}
	fillWaiting(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/a.pdf"), waits)
	doc, due := onlyDue(t, s, ctx, id, Models{Decision: true})
	if !due || !doc.TagsOnly || !doc.Filled || !slices.Equal(doc.ChatFor, waits.ChatFor) {
		t.Fatalf("due %v, %+v", due, doc)
	}
	lookAgain(t, s, ctx, id, ChangedTypes)
	if doc, _ = onlyDue(t, s, ctx, id, both); doc.TagsOnly || !slices.Contains(doc.ChatFor, FieldTag) {
		t.Fatalf("after a change: %+v", doc)
	}
	fillWaiting(t, s, ctx, id, doc, waits)
	indexedAgain(t, s, ctx, id, c, "chat/a.pdf", laterAt, "other bytes")
	if doc, _ = onlyDue(t, s, ctx, id, both); doc.TagsOnly || doc.ChatFor != nil {
		t.Fatalf("other bytes: %+v", doc)
	}
	fillWaiting(t, s, ctx, id, doc, Filling{})
	if doc, due = onlyDue(t, s, ctx, id, both); due {
		t.Fatalf("answered, and due: %+v", doc)
	}
}

// A rule reads the library while its label is deleted: the documents it reaches after hold no dead id.
func TestARuleOfADeletedLabelGivesNothing(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	fattura := saved(t, s, ctx, id, Label{Kind: KindType, Name: "Fattura", Algorithm: rules.Any, Pattern: "fattura", CaseInsensitive: true})
	lists, err := compileLists([]Label{fattura}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteLabel(ctx, id, fattura.ID); err != nil {
		t.Fatal(err)
	}
	doc := duePaper(t, s, ctx, id, c, "chat/a.pdf")
	result, err := s.suggestAll(ctx, id, []DocumentText{doc}, lists.byRules)
	if f, _ := recordOf(t, c, "chat/a.pdf"); err != nil || result.Suggested != 0 || len(f.Values) != 0 || !strings.Contains(doc.Text, "Fattura") {
		t.Fatalf("suggested %+v, %v, %+v", result, err, f)
	}
}
