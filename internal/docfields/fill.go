package docfields

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// The fill pass (docs/superpowers/specs/2026-12-27-documents-like-paperless-design.md, section 2)
// gives a paper its fields after the person's rules have read it. Its state stands on the indexed
// row, beside df_passed_at:
//   - df_fill: "filled", or "before" for what an older Aura had indexed, which waits for the person's word;
//   - df_filled_at: the indexed_at the paper was filled at, so one indexed again is filled again;
//   - df_fill_no_model: it was filled while there was no model to ask, and is due when there is one;
//   - df_gone_at: the indexed_at its object was moved or removed at. The ingest drops the row later.
const (
	fillFilled = "filled"
	fillBefore = "before"
)

// Rows of DocumentFieldsStamp beside the library's own mark: the papers from before are marked, and
// each type name the person took off their list, and the id of each label they deleted.
const (
	stampFill       = "fill"
	stampTypeLeft   = "type-left:"
	stampDeleted    = "label-deleted:"
	markBeforeBatch = 500
)

// The fill reads the first 4,000 characters of a paper (docfill), four bytes each at most, and one
// more to see whether they end inside a date.
const (
	fillTextBytes = 16 << 10
	fillPassages  = 16
)

// fillDueWhere admits the papers the rules pass has read at their present indexed_at and nobody has
// filled at it, nor confirmed. With a model, also those filled without one.
func fillDueWhere(model bool) string {
	open := "df_filled_at <> indexed_at"
	if model {
		open += " OR df_fill_no_model = true"
	}
	return "indexed_at IS NOT NULL AND df_passed_at = indexed_at AND df_reviewed_at IS NULL " +
		"AND (df_gone_at IS NULL OR df_gone_at <> indexed_at) " +
		"AND (df_fill IS NULL OR (df_fill <> '" + fillBefore + "' AND (" + open + ")))"
}

// FillDue reads the papers to fill, newest first. model says whether there is one to ask.
func (s *Store) FillDue(ctx context.Context, identityID string, limit int, model bool) (docs []DocumentText, err error) {
	defer func() { err = withoutDetail(err) }()
	c, err := s.tenants.For(ctx, identityID)
	if err != nil {
		return nil, fmt.Errorf("documents to fill for %s: %w", identityID, err)
	}
	indexed, err := hasIndexedDocuments(ctx, c)
	if err != nil || !indexed {
		return nil, err
	}
	if err := s.markBefore(ctx, identityID); err != nil {
		return nil, err
	}
	docs, err = readDocumentRows(ctx, c, fillDueWhere(model), map[string]any{}, "indexed_at DESC, source_key", limit)
	if err != nil {
		return nil, err
	}
	for i := range docs {
		if err := readToFill(ctx, c, &docs[i]); err != nil {
			return nil, err
		}
	}
	return docs, nil
}

// readToFill reads the beginning of a paper's text and the fields it holds.
func readToFill(ctx context.Context, c *arcadedb.Client, doc *DocumentText) error {
	var text strings.Builder
	err := readLongPassages(ctx, c, doc.SourceKey, fillPassages, func() bool { return text.Len() > fillTextBytes }, func(rows []map[string]any) {
		for _, row := range rows {
			if text.Len() > 0 {
				text.WriteByte('\n')
			}
			text.WriteString(str(row["text"]))
		}
	})
	if err != nil {
		return err
	}
	doc.Text = text.String()
	f, _, err := byKey(ctx, c, doc.SourceKey)
	for _, v := range f.Values {
		doc.Held = append(doc.Held, v.Field)
	}
	return err
}

// FillTypes is what a paper's type is chosen from: the person's types, and the names they took off
// the list. The labels are read first: a type removed in between still has its label here, and Fill
// drops it. Read last, it would be in neither, and offered as if it had never been on the list.
func (s *Store) FillTypes(ctx context.Context, identityID string) (types []Label, left []string, err error) {
	if types, err = s.Labels(ctx, identityID, KindType); err != nil {
		return nil, nil, err
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return nil, nil, err
	}
	stamps, err := readStamps(ctx, c)
	return types, stampsOf(stamps, stampTypeLeft), err
}

// Fill writes what was found on a paper, as FillDue read it: each value into a field that is empty,
// unless the person refused it, and the guesses beside the fields still open. model says whether one
// was asked. A value that names a label carries the label's name as its Display, for when the label has
// gone since the lists were read. A paper confirmed, moved, removed or indexed again since is left as it is.
func (s *Store) Fill(ctx context.Context, identityID string, doc DocumentText, values, guesses []Value, model bool) (err error) {
	defer func() { err = withoutDetail(err) }()
	for _, vs := range [][]Value{values, guesses} {
		if err := validateFound(vs); err != nil {
			return err
		}
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return err
	}
	defer lockIdentity(identityID)()
	rows, err := c.Query(ctx, "SELECT source_key FROM "+arcadedb.IndexedDocumentType+
		" WHERE source_key = :k AND indexed_at = :at AND "+fillDueWhere(true), map[string]any{"k": doc.SourceKey, "at": doc.IndexedAt})
	if err != nil {
		return fmt.Errorf("read the paper to fill: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}
	recordIDs, err := s.recordsFor(ctx, c, identityID, []string{doc.SourceKey})
	if err != nil {
		return err
	}
	records, err := load(ctx, c, recordIDs)
	if err != nil {
		return err
	}
	f, now, sc := &records[0], s.now(), newScript()
	// The row of a library still completing may lack the review date its record has.
	if f.ReviewedAt == nil {
		lists, err := readPersonLists(ctx, c)
		if err != nil {
			return err
		}
		values, guesses = lists.settle(sc, f, values, guesses, now)
		events := f.suggest(values, now)
		for i := range guesses {
			guesses[i].SetAt = now
		}
		f.Guesses = guesses
		sc.writeFields(f, now)
		sc.writeEvents(events)
	}
	sc.add("UPDATE " + arcadedb.IndexedDocumentType + " SET df_fill = '" + fillFilled + "', df_filled_at = indexed_at, df_fill_no_model = " +
		sc.bind(!model) + " WHERE source_key = " + sc.bind(doc.SourceKey) + " AND indexed_at = " + sc.bind(doc.IndexedAt))
	if _, err := c.Script(ctx, sc.text(), sc.params); err != nil {
		return fmt.Errorf("write a paper's fields: %w", err)
	}
	return nil
}

// Proposed is a value whose name may be on no list yet.
func Proposed(field, name string) Value {
	return Value{Field: field, ValueKey: proposedPrefix + name, Display: name}
}

// personLists are the labels a found value can name, and what the person took off their lists: the
// names of types, and the ids of any label.
type personLists struct {
	names   map[string]string // by id
	index   labelIndex
	left    []string
	deleted []string
}

func readPersonLists(ctx context.Context, c *arcadedb.Client) (personLists, error) {
	rows, err := c.Query(ctx, "SELECT id, kind, name FROM "+arcadedb.DocumentLabelType, nil)
	if err != nil {
		return personLists{}, fmt.Errorf("read labels: %w", err)
	}
	l := personLists{names: make(map[string]string, len(rows)), index: labelIndex{}}
	for _, row := range rows {
		id, name := str(row["id"]), str(row["name"])
		l.names[id] = name
		l.index.add(Kind(str(row["kind"])), name, id)
	}
	// After the labels, as in FillTypes.
	stamps, err := readStamps(ctx, c)
	l.left, l.deleted = stampsOf(stamps, stampTypeLeft), stampsOf(stamps, stampDeleted)
	return l, err
}

// settle points each value and guess at the person's labels as they are now, and leaves out a label
// they deleted since it was offered, a type taken off the list and a name refused on f. A value whose
// name is on no list becomes a label, in sc, if f takes it; a guess stays a name until the person takes it.
func (l personLists) settle(sc *script, f *Fields, values, guesses []Value, now time.Time) (taken, open []Value) {
	for _, v := range values {
		v, ok := l.resolve(f, v)
		if !ok || !f.takes(v) {
			continue
		}
		if name, proposed := strings.CutPrefix(v.ValueKey, proposedPrefix); proposed {
			kind := listOfField[v.Field]
			id := foundLabelID(kind, name)
			if l.names[id] != "" {
				// The person gave the label of this name another one.
				id = uuid.NewString()
			}
			sc.addFoundLabel(id, kind, name, now)
			v.ValueKey, v.Display = id, nil
		}
		taken = append(taken, v)
	}
	for _, g := range guesses {
		if g, ok := l.resolve(f, g); ok {
			open = append(open, g)
		}
	}
	return taken, open
}

// resolve names v by its label. A label read before the model answered may be gone since: with the last
// document that held it, and v is its name again, or deleted by the person, and v goes too.
func (l personLists) resolve(f *Fields, v Value) (Value, bool) {
	kind, labelled := listOfField[v.Field]
	if !labelled {
		return v, true
	}
	name, proposed := strings.CutPrefix(v.ValueKey, proposedPrefix)
	id := ""
	if !proposed {
		if name = l.names[v.ValueKey]; name != "" {
			id = v.ValueKey
		} else if name, _ = v.Display.(string); name == "" || slices.Contains(l.deleted, v.ValueKey) {
			return v, false
		}
	}
	if f.refusedName(v.Field, name) {
		return v, false
	}
	if id == "" {
		id = l.index.find(kind, name)
	}
	if id != "" {
		v.ValueKey, v.Display = id, nil
		return v, true
	}
	v.ValueKey, v.Display = proposedPrefix+name, name
	return v, kind != KindType || !slices.Contains(l.left, NameKey(name))
}
