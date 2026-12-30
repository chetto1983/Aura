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
//   - df_fill: "filled", "skipped" for what is no paper, or "before" for what an older Aura had indexed,
//     which waits for the person's word (fill_waiting.go);
//   - df_filled_at: the indexed_at the paper was filled at, so one indexed again is filled again;
//   - df_fill_no_model: it was filled while there was no decision model to ask, and is due when there is one;
//   - df_fill_tags_only: the decision model has answered for its fields, and it waits for the tags alone;
//   - df_fill_no_chat: it has fields the chat model was not asked for yet, those in df_fill_chat_for or
//     all, and is due when there is one;
//   - df_fill_sha, df_fill_text_sha: the hashes of the bytes and of the text it was filled at, so the same
//     document indexed again is not read again;
//   - df_fill_look: the count of changes it was read at (fill_again.go);
//   - df_fill_again: it holds what an earlier reading found, for a model to find again;
//   - df_gone_at: the indexed_at its object was moved or removed at. The ingest drops the row later;
//   - df_moved_at: the indexed_at the row was given a new key at (moveRow), with df_moved_from and
//     df_moved_name, what it was read under. Its text is still there, so nothing is read until the ingest
//     has read the new key.
const (
	fillFilled = "filled"
	fillBefore = "before"
)

// notGone admits the rows whose object is still where they say (df_gone_at above).
const notGone = "(df_gone_at IS NULL OR df_gone_at <> indexed_at)"

// readable admits those the ingest has read under the key they have.
const readable = notGone + " AND (df_moved_at IS NULL OR df_moved_at <> indexed_at)"

// openable admits those the ingest could read: one it could not has nothing to fill, to draw or to
// check. A condition and not a df_fill word, so the next version at its key is read as any other.
const openable = "ifnull(unreadable, '') = ''"

// Rows of DocumentFieldsStamp beside the library's own mark: the papers from before are marked, and
// each type name the person took off their list.
const (
	stampFill       = "fill"
	stampTypeLeft   = "type-left:"
	markBeforeBatch = 500
)

// The fill reads the first 4,000 characters of a paper (docfill), four bytes each at most, and one
// more to see whether they end inside a date.
const (
	fillTextBytes = 16 << 10
	fillPassages  = 16
)

// Models are the two a paper is asked to: the decision model, and the person's chat model for what
// is empty after it.
type Models struct{ Decision, Chat bool }

// Filling is what one reading of a paper found, and what the paper still waits for.
type Filling struct {
	Values, Guesses []Value
	// Stale are values of Aura's this reading does not stand by: they go, unless they are among Values.
	Stale []ValueRef
	// SameGuesses are the fields whose guesses stay as they are.
	SameGuesses []string
	Waits       Models
	// ChatFor are the fields it waits for the chat model for, all when there is none, and TagsOnly says
	// that it waits for the decision model for its tags alone.
	ChatFor  []string
	TagsOnly bool
	// Again says that the paper keeps what an earlier reading found, for a model to find again.
	Again bool
}

// fillDueWhere admits the papers the rules pass has read at their present indexed_at that nobody has
// confirmed, and that nobody has read as they are now or that wait for one of the models there are.
func fillDueWhere(there Models, l looks) string {
	open := fillUnread(l) + " OR " + fillBehind(l)
	if there.Decision {
		open += " OR df_fill_no_model = true"
	}
	if there.Chat {
		open += " OR df_fill_no_chat = true"
	}
	return "indexed_at IS NOT NULL AND df_passed_at = indexed_at AND df_reviewed_at IS NULL " +
		"AND " + readable + " AND " + openable + " AND (" + open + ")"
}

// FillDue reads the papers to fill: those from before come last until they are read, and so hold none back.
// Of the others, those nobody has read first, then the ones for the decision model, the one read longest
// ago before the others so that change after change reaches them all, then the ones that only wait for the
// chat model; the newest first among equals. there says which models there are to ask.
func (s *Store) FillDue(ctx context.Context, identityID string, limit int, there Models) (docs []DocumentText, err error) {
	defer func() { err = withoutDetail(err) }()
	c, err := s.tenants.For(ctx, identityID)
	if err != nil {
		return nil, fmt.Errorf("documents to fill for %s: %w", identityID, err)
	}
	indexed, err := hasIndexedDocuments(ctx, c)
	if err != nil || !indexed {
		return nil, err
	}
	params := map[string]any{}
	paper, err := s.sortOut(ctx, identityID, c, params)
	if err != nil {
		return nil, err
	}
	changes, err := readLooks(ctx, c)
	if err != nil {
		return nil, err
	}
	unread, behind := fillUnread(changes), fillBehind(changes)
	columns := fmt.Sprintf("%[1]s, %[2]s AS unread, %[3]s AS behind, "+
		"if(%[2]s, 0, if((%[3]s OR df_fill_no_model = true), 1, 2)) AS turn, "+
		"if(%[2]s, 0, ifnull(df_fill_look, 0)) AS read_at, "+
		// One from before under whose name other bytes came is a new paper.
		"if((ifnull(df_fill, '') <> '%[4]s' OR (%[5]s)), 0, 1) AS old, "+
		"df_fill_tags_only, df_fill_look, df_fill_again, df_fill_no_model, df_fill_no_chat, df_fill_chat_for",
		documentTextColumns, unread, behind, fillBefore, replacedSince)
	rows, err := c.Query(ctx, fmt.Sprintf("SELECT FROM %s ORDER BY old, turn, read_at, indexed_at DESC, source_key LIMIT %d",
		admittedBy(columns, fillDueWhere(there, changes)+" AND "+paper, ""), limit), params)
	if err != nil {
		return nil, fmt.Errorf("read the papers to fill: %w", err)
	}
	for _, row := range rows {
		doc := decodeDocumentText(row)
		doc.standing(row, changes)
		if err := s.readToFill(ctx, identityID, c, &doc); err != nil {
			return nil, err
		}
		docs = append(docs, doc)
	}
	return docs, nil
}

// readToFill reads the beginning of a paper's text, what it holds and, when that is to be found again,
// what its header says: the rules pass, which read it once, does not come back for it.
func (s *Store) readToFill(ctx context.Context, identityID string, c *arcadedb.Client, doc *DocumentText) error {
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
	if doc.Record, _, err = byKey(ctx, c, doc.SourceKey); err != nil || !doc.Again || len(doc.HeaderPairs) == 0 {
		return err
	}
	lists, err := s.passLists(ctx, identityID)
	if err != nil {
		return err
	}
	// What the person refused does not stand in for an answer.
	doc.Header = slices.DeleteFunc(lists.byHeader(*doc), doc.Record.refuses)
	return nil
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

// Fill writes what was found on a paper, as FillDue read it: each value into a field that is empty or
// holds a stale one, unless the person refused it, and the guesses beside the fields still open. A value
// that names a label carries the label's name as its Display, for when the label has gone since the lists
// were read. A paper confirmed, moved, removed or indexed again since is left as it is.
func (s *Store) Fill(ctx context.Context, identityID string, doc DocumentText, found Filling) (err error) {
	defer func() { err = withoutDetail(err) }()
	for _, vs := range [][]Value{found.Values, found.Guesses} {
		if err := validateFound(vs); err != nil {
			return err
		}
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return err
	}
	defer lockIdentity(identityID)()
	changes, err := readLooks(ctx, c)
	if err != nil {
		return err
	}
	// The index on source_key finds the one row, and the conditions are asked of it.
	rows, err := c.Query(ctx, "SELECT source_key FROM "+admittedBy("source_key",
		"indexed_at = :at AND "+fillDueWhere(Models{Decision: true, Chat: true}, changes), " WHERE source_key = :k"), map[string]any{"k": doc.SourceKey, "at": doc.IndexedAt})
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
		before := []Fields{{RecordID: f.RecordID, Values: slices.Clone(f.Values)}}
		events, open := lists.settle(sc, f, found, now)
		f.Guesses = append(slices.DeleteFunc(f.Guesses, func(g Value) bool { return !slices.Contains(found.SameGuesses, g.Field) }), open...)
		sc.writeFields(f, now)
		sc.writeEvents(events)
		if err := settleLabels(ctx, c, sc, before, records, now); err != nil {
			return err
		}
	}
	sc.add("UPDATE " + arcadedb.IndexedDocumentType + " SET df_fill = '" + fillFilled + "', df_filled_at = indexed_at, df_fill_sha = raw_sha256, df_fill_text_sha = normalized_text_sha256" +
		", df_fill_look = " + sc.bind(doc.look) + ", df_fill_again = " + sc.bind(found.Again) +
		", df_fill_chat_for = " + sc.bind(orEmpty(found.ChatFor)) + ", df_fill_tags_only = " + sc.bind(found.TagsOnly) +
		", df_fill_no_model = " + sc.bind(found.Waits.Decision) + ", df_fill_no_chat = " + sc.bind(found.Waits.Chat) +
		" WHERE source_key = " + sc.bind(doc.SourceKey) + " AND indexed_at = " + sc.bind(doc.IndexedAt))
	if _, err := c.Script(ctx, sc.text(), sc.params); err != nil {
		return fmt.Errorf("write a paper's fields: %w", err)
	}
	return nil
}

// Proposed is a value whose name may be on no list yet.
func Proposed(field, name string) Value {
	return Value{Field: field, ValueKey: proposedPrefix + name, Display: name}
}

// personLists are the labels a found value can name, and the names of types the person took off their
// list.
type personLists struct {
	names map[string]string // by id
	index labelIndex
	left  []string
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
	l.left = stampsOf(stamps, stampTypeLeft)
	return l, err
}

// settle gives f what was found, each value pointed at the person's labels as they are now, and returns
// the history and the guesses left open. A type taken off the list and a name refused on f are left out. A
// value whose name is on no list becomes a label, in sc, if f takes it: one after the other, so that of two
// senders only the first does. A guess stays a name until the person takes it. A stale value makes room
// for another of its field, and goes when it is not found again.
func (l personLists) settle(sc *script, f *Fields, found Filling, now time.Time) (events []Event, open []Value) {
	var again []ValueRef
	for _, v := range found.Values {
		v, ok := l.resolve(f, v)
		if !ok {
			continue
		}
		if i := f.index(v.ref()); i >= 0 && !v.over(f.Values[i]) {
			again = append(again, v.ref())
			continue
		}
		room, before := f.roomFor(v, found.Stale)
		if !room.takes(v) {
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
			l.names[id] = name
			l.index.add(kind, name, id)
			v.ValueKey, v.Display = id, nil
		}
		f.Values = room.Values
		for _, event := range f.suggest([]Value{v}, now) {
			if before != nil {
				event.Before = before
			}
			events = append(events, event)
		}
	}
	for _, ref := range found.Stale {
		if i := f.index(ref); i >= 0 && f.Values[i].ByAura() && !slices.Contains(again, ref) {
			gone := f.Values[i]
			f.Values = slices.Delete(f.Values, i, i+1)
			events = append(events, f.event(ref, ActionRemoved, gone.SetBy, &gone, nil, now))
		}
	}
	for _, g := range found.Guesses {
		if g, ok := l.resolve(f, g); ok {
			g.SetAt = now
			open = append(open, g)
		}
	}
	return events, open
}

// roomFor is f as v finds it: without the stale value of its field, returned apart.
func (f *Fields) roomFor(v Value, stale []ValueRef) (room Fields, before *Value) {
	room = *f
	if held := f.value(v.Field); singleValued(v.Field) && held.ByAura() && slices.Contains(stale, held.ref()) {
		room.Values = slices.DeleteFunc(slices.Clone(f.Values), func(h Value) bool { return h.ref() == held.ref() })
		return room, &held
	}
	return room, nil
}

// resolve names v by its label. A label may be gone since the lists v was found with were read, and v is
// its name again.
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
		} else if name, _ = v.Display.(string); name == "" {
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
	// Aura makes no tag: one that went while the paper was read is no more.
	return v, kind == KindCounterparty || kind == KindType && !slices.Contains(l.left, NameKey(name))
}
