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

// Record returns the fields of the document stored under sourceKey, creating an empty record on
// first use: a document nobody labelled still has a handle the history and the UI can use.
func (s *Store) Record(ctx context.Context, identityID, sourceKey string) (Fields, error) {
	if strings.TrimSpace(sourceKey) == "" {
		return Fields{}, invalid("a document needs its source key")
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return Fields{}, err
	}
	if f, found, err := byKey(ctx, c, sourceKey); err != nil || found {
		return f, err
	}
	now := s.now().Format(timeLayout)
	_, err = c.Command(ctx, "INSERT INTO DocumentFields SET source_key = :k, record_id = :r, values = [], rejections = [], "+
		"tags = [], tags_ok = [], created_at = :now, updated_at = :now",
		map[string]any{"k": sourceKey, "r": uuid.NewString(), "now": now})
	// A concurrent first use created it: the UNIQUE index refused ours, and theirs is the record.
	if err != nil && !arcadedb.IsDuplicateKey(err) {
		return Fields{}, fmt.Errorf("create document fields: %w", err)
	}
	f, _, err := byKey(ctx, c, sourceKey)
	return f, err
}

// FieldsChangedAt is when the fields of a document last changed, or "" before any has some. A page that
// is open compares it: a paper is filled after the ingest has finished with it.
func (s *Store) FieldsChangedAt(ctx context.Context, identityID string) (string, error) {
	c, err := s.client(ctx, identityID)
	if err != nil {
		return "", err
	}
	rows, err := c.Query(ctx, "SELECT max(updated_at) AS at FROM DocumentFields", nil)
	if err != nil {
		return "", fmt.Errorf("read when document fields changed: %w", err)
	}
	if len(rows) == 0 {
		return "", nil
	}
	return str(rows[0]["at"]), nil
}

func byKey(ctx context.Context, c *arcadedb.Client, sourceKey string) (Fields, bool, error) {
	rows, err := c.Query(ctx, "SELECT FROM DocumentFields WHERE source_key = :k", map[string]any{"k": sourceKey})
	if err != nil {
		return Fields{}, false, fmt.Errorf("read document fields: %w", err)
	}
	if len(rows) == 0 {
		return Fields{}, false, nil
	}
	return decodeFields(rows[0]), true, nil
}

// load reads every record recordIDs names, or ErrNotFound when one is not in this database.
func load(ctx context.Context, c *arcadedb.Client, recordIDs []string) ([]Fields, error) {
	ids := slices.Compact(slices.Sorted(slices.Values(recordIDs)))
	rows, err := c.Query(ctx, "SELECT FROM DocumentFields WHERE record_id IN :ids", map[string]any{"ids": ids})
	if err != nil {
		return nil, fmt.Errorf("read document fields: %w", err)
	}
	if len(rows) != len(ids) {
		return nil, fmt.Errorf("%w: %d of %d documents", ErrNotFound, len(ids)-len(rows), len(ids))
	}
	out := make([]Fields, 0, len(rows))
	for _, row := range rows {
		out = append(out, decodeFields(row))
	}
	return out, nil
}

// ApplyDiff changes every named record by d, in one transaction. The actor is SetByOperator for
// an edit in the cockpit.
func (s *Store) ApplyDiff(ctx context.Context, identityID string, recordIDs []string, d Diff, actor string) error {
	if !validSetBy(actor) {
		return invalid("unknown actor %q", actor)
	}
	if err := validateDiff(d); err != nil {
		return err
	}
	return s.change(ctx, identityID, recordIDs, func(_ *arcadedb.Client, _ *script, f *Fields, now time.Time) ([]Event, error) {
		return f.apply(d, actor, now), nil
	})
}

// Suggest adds the values a rule or the extractor proposes to one record, and returns how many it
// added: never over a held value, never a rejected one.
func (s *Store) Suggest(ctx context.Context, identityID, recordID string, vs []Value) (int, error) {
	if err := validateFound(vs); err != nil {
		return 0, err
	}
	added := 0
	err := s.change(ctx, identityID, []string{recordID}, func(c *arcadedb.Client, sc *script, f *Fields, now time.Time) (events []Event, err error) {
		if slices.ContainsFunc(vs, Value.named) {
			lists, err := readPersonLists(ctx, c)
			if err != nil {
				return nil, err
			}
			events, _ = lists.settle(sc, f, vs, nil, now)
		} else {
			events = f.suggest(vs, now)
		}
		added = len(events)
		return events, nil
	})
	return added, err
}

// MarkReviewed accepts every value on the records: a reviewed document's suggestions weigh as the
// operator's, and a proposed name among them becomes a label of its list.
func (s *Store) MarkReviewed(ctx context.Context, identityID string, recordIDs []string) error {
	c, err := s.client(ctx, identityID)
	if err != nil {
		return err
	}
	records, err := load(ctx, c, recordIDs)
	if err != nil {
		return err
	}
	var refs []ValueRef
	for _, f := range records {
		for _, v := range f.Values {
			refs = append(refs, v.ref())
		}
	}
	adopted, err := s.adoptProposals(ctx, identityID, refs)
	if err != nil {
		return err
	}
	return s.change(ctx, identityID, recordIDs, func(_ *arcadedb.Client, _ *script, f *Fields, now time.Time) ([]Event, error) {
		return append(f.adopt(adopted, now), f.markReviewed(now)...), nil
	})
}

// edit changes one record and returns its history, or none when it left the record as it was. It runs
// under the identity's lock, and the labels it makes go in the script.
type edit func(*arcadedb.Client, *script, *Fields, time.Time) ([]Event, error)

// change loads the records, applies fn to each and writes the ones it changed, with their
// history, in one script.
func (s *Store) change(ctx context.Context, identityID string, recordIDs []string, fn edit) error {
	if len(recordIDs) == 0 {
		return invalid("no document named")
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return err
	}
	defer lockIdentity(identityID)()
	records, err := load(ctx, c, recordIDs)
	if err != nil {
		return err
	}
	now := s.now()
	sc := newScript()
	var events []Event
	before := make([]Fields, 0, len(records))
	for i := range records {
		before = append(before, Fields{RecordID: records[i].RecordID, Values: slices.Clone(records[i].Values)})
		changed, err := fn(c, sc, &records[i], now)
		if err != nil {
			return err
		}
		if len(changed) == 0 {
			continue
		}
		sc.writeFields(&records[i], now)
		events = append(events, changed...)
	}
	if len(events) == 0 {
		return nil
	}
	sc.writeEvents(events)
	if err := settleLabels(ctx, c, sc, before, records, now); err != nil {
		return err
	}
	if _, err := c.Script(ctx, sc.text(), sc.params); err != nil {
		return fmt.Errorf("write document fields: %w", err)
	}
	return nil
}

// Move carries a document's fields to its new key after a rename or a move. A record already on
// the new key is dropped with its notes and history; with no record to carry, the target's goes
// all the same, since its bytes were overwritten.
func (s *Store) Move(ctx context.Context, identityID, fromKey, toKey string) error {
	return s.carry(ctx, identityID, fromKey, toKey, false)
}

// CopyRecord gives a copied document the source's values, marked as copied and unreviewed.
func (s *Store) CopyRecord(ctx context.Context, identityID, fromKey, toKey string) error {
	return s.carry(ctx, identityID, fromKey, toKey, true)
}

// Remove drops the record of a deleted document, with its notes and history: a file uploaded
// later under the same key is another document.
func (s *Store) Remove(ctx context.Context, identityID, key string) error {
	return s.carry(ctx, identityID, "", key, false)
}

// carry replaces the record on toKey by the one on fromKey, moved or copied; an empty fromKey, or
// one with no record, leaves toKey with none.
func (s *Store) carry(ctx context.Context, identityID, fromKey, toKey string, copied bool) error {
	if fromKey == toKey {
		return nil
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return err
	}
	defer lockIdentity(identityID)()
	now := s.now()
	sc := newScript()
	dropped, err := dropRecord(ctx, c, sc, toKey)
	if err != nil {
		return err
	}
	var events []Event
	var copies []Fields
	if fromKey != "" {
		source, found, err := byKey(ctx, c, fromKey)
		if err != nil {
			return err
		}
		switch {
		case !found:
		case copied:
			var dup Fields
			dup, events = copyInto(sc, source, toKey, now)
			copies = append(copies, dup)
		default:
			sc.add("UPDATE DocumentFields SET source_key = " + sc.bind(toKey) + ", updated_at = " + sc.bind(now.Format(timeLayout)) +
				" WHERE record_id = " + sc.bind(source.RecordID))
			// Before ingest's types exist no row carries fields, and the UPDATE would name a
			// missing type.
			if s.state(identityID) >= schemaReady {
				for _, clear := range arcadedb.ClearDocumentFields(sc.bind(fromKey)) {
					sc.add(clear)
				}
			}
			events = append(events, source.event(ValueRef{Field: "source_key", ValueKey: toKey}, ActionMoved, SetByOperator, nil, nil, now))
		}
	}
	if s.state(identityID) >= schemaReady {
		sc.moveRows(fromKey, toKey, copied)
	}
	if len(sc.statements) == 0 {
		return nil
	}
	sc.writeEvents(events)
	if err := settleLabels(ctx, c, sc, dropped, copies, now); err != nil {
		return err
	}
	if _, err := c.Script(ctx, sc.text(), sc.params); err != nil {
		return fmt.Errorf("carry document fields to %s: %w", toKey, err)
	}
	return nil
}

// dropRecord adds to sc the deletion of key's record, if it has one, with its notes and its
// history: nothing reads a record's events once the record is gone, and they used to stay behind
// under its id. It returns the record, if any.
func dropRecord(ctx context.Context, c *arcadedb.Client, sc *script, key string) ([]Fields, error) {
	target, exists, err := byKey(ctx, c, key)
	if err != nil || !exists {
		return nil, err
	}
	recordID := sc.bind(target.RecordID)
	for _, typ := range []string{"DocumentFields", arcadedb.DocumentFieldEventType, arcadedb.DocumentNoteType} {
		sc.add("DELETE FROM " + typ + " WHERE record_id = " + recordID)
	}
	return []Fields{target}, nil
}

func copyInto(sc *script, source Fields, toKey string, now time.Time) (Fields, []Event) {
	copies := func(vs []Value) []Value {
		out := make([]Value, 0, len(vs))
		for _, v := range vs {
			v.SetBy, v.Accepted, v.SetAt = SetByCopied, false, now
			v.Evidence = "copied from " + source.SourceKey
			out = append(out, v)
		}
		return out
	}
	dup := Fields{RecordID: uuid.NewString(), SourceKey: toKey, Values: copies(source.Values), Guesses: copies(source.Guesses)}
	sc.add("INSERT INTO DocumentFields SET source_key = " + sc.bind(toKey) + ", record_id = " + sc.bind(dup.RecordID) +
		", created_at = " + sc.bind(now.Format(timeLayout)))
	sc.writeFields(&dup, now)
	events := make([]Event, 0, len(dup.Values))
	for i := range dup.Values {
		events = append(events, dup.event(dup.Values[i].ref(), ActionSet, SetByCopied, nil, &dup.Values[i], now))
	}
	return dup, events
}

// History returns a record's events, oldest first.
func (s *Store) History(ctx context.Context, identityID, recordID string) ([]Event, error) {
	c, err := s.client(ctx, identityID)
	if err != nil {
		return nil, err
	}
	rows, err := c.Query(ctx, "SELECT FROM DocumentFieldEvent WHERE record_id = :r ORDER BY at, seq", map[string]any{"r": recordID})
	if err != nil {
		return nil, fmt.Errorf("read history: %w", err)
	}
	out := make([]Event, 0, len(rows))
	for _, row := range rows {
		out = append(out, decodeEvent(row))
	}
	return out, nil
}

// validateFound checks values nobody chose: each says what found it, and is not the operator's.
func validateFound(vs []Value) error {
	for _, v := range vs {
		if v.SetBy == SetByOperator || !validSetBy(v.SetBy) {
			return invalid("a suggestion comes from a rule or the extractor, not %q", v.SetBy)
		}
	}
	return validateDiff(Diff{Set: vs})
}

// validateDiff checks every field and key before anything is read.
func validateDiff(d Diff) error {
	refs := make([]ValueRef, 0, len(d.Set)+len(d.Remove))
	for _, v := range d.Set {
		refs = append(refs, v.ref())
	}
	refs = append(refs, d.Remove...)
	for _, r := range refs {
		switch {
		case r.Field == FieldType, r.Field == FieldCounterparty, r.Field == FieldTag:
		case r.Field == FieldDocumentDate:
			if _, err := time.Parse(time.DateOnly, r.ValueKey); err != nil {
				return invalid("a document date is YYYY-MM-DD, not %q", r.ValueKey)
			}
		case strings.HasPrefix(r.Field, customFieldPrefix) && len(r.Field) > len(customFieldPrefix):
		default:
			return invalid("unknown field %q", r.Field)
		}
		if strings.TrimSpace(r.ValueKey) == "" {
			return invalid("a %s value needs a key", r.Field)
		}
	}
	return nil
}
