package docfields

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/docfields/names"
	"github.com/chetto1983/aura/internal/docfields/rules"
)

// The names Aura adds to the person's lists (spec 2026-12-27, sections 2.4 to 2.7). A type or a
// correspondent found on a paper becomes a label at once, marked made_by_aura. It is the person's from
// the moment they rename it, give it a rule, set it on a document or confirm a document that holds it:
// SaveLabel, takeLabels and settleLabels take the mark off. A marked label goes with the last document
// that holds it, one in the trash included.

// foundLabels is the namespace of the ids of the labels Aura adds.
var foundLabels = uuid.NewSHA1(uuid.NameSpaceURL, []byte("https://github.com/chetto1983/aura/document-label"))

// foundLabelID is the id of the label Aura adds for a name. It comes from the name, so a label that
// went and is found again is the same one to what still names it: a refusal, a saved view.
func foundLabelID(kind Kind, name string) string {
	key := strings.Join(names.Core(name), " ")
	if key == "" {
		key = NameKey(name)
	}
	return uuid.NewSHA1(foundLabels, []byte(string(kind)+"\x00"+key)).String()
}

// refusedName reports whether the person refused a name on f, as the label Aura added for it or as a
// name that was on no list.
func (f *Fields) refusedName(field, name string) bool {
	id := foundLabelID(listOfField[field], name)
	return slices.ContainsFunc(f.Rejections, func(r ValueRef) bool {
		refused, proposed := strings.CutPrefix(r.ValueKey, proposedPrefix)
		return r.Field == field && (r.ValueKey == id || proposed && foundLabelID(listOfField[field], refused) == id)
	})
}

// labelIndex finds a label by its name: the one NameKey calls equal or, for a correspondent, one
// names.Same does ("LEGNAMI VALDORSA SRL" is "Legnami Valdorsa S.r.l.").
type labelIndex map[string]string

func (x labelIndex) add(kind Kind, name, id string) {
	x[string(kind)+"\x00"+NameKey(name)] = id
	if same := sameKey(kind, name); same != "" && x[same] == "" {
		x[same] = id
	}
}

func (x labelIndex) find(kind Kind, name string) string {
	if id := x[string(kind)+"\x00"+NameKey(name)]; id != "" {
		return id
	}
	return x[sameKey(kind, name)]
}

func sameKey(kind Kind, name string) string {
	core := names.Core(name)
	if kind != KindCounterparty || len(core) == 0 {
		return ""
	}
	return "same\x00" + strings.Join(core, " ")
}

// addFoundLabel inserts the label Aura adds for a name.
func (s *script) addFoundLabel(id string, kind Kind, name string, now time.Time) {
	at := s.bind(now.Format(timeLayout))
	s.add("INSERT INTO " + arcadedb.DocumentLabelType + " SET id = " + s.bind(id) + ", kind = " + s.bind(string(kind)) +
		", name = " + s.bind(name) + ", name_key = " + s.bind(NameKey(name)) + ", match_algorithm = " + s.bind(string(rules.None)) +
		", match_pattern = '', case_insensitive = false, made_by_aura = true, created_at = " + at + ", updated_at = " + at)
}

// takeLabels makes the labels among refs the person's, before a document is given them, so no cleanup
// removes one in between. One that is on no list is ErrNotFound: set all the same, the document would
// hold a name nobody can read.
func (s *Store) takeLabels(ctx context.Context, identityID string, refs []ValueRef) error {
	ids := labelIDs(refs)
	if len(ids) == 0 {
		return nil
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return err
	}
	defer lockIdentity(identityID)()
	there, err := labelsThere(ctx, c, ids)
	if err != nil {
		return err
	}
	if len(there) != len(ids) {
		return fmt.Errorf("%w: a chosen name is not on the list", ErrNotFound)
	}
	if _, err := c.Command(ctx, "UPDATE "+arcadedb.DocumentLabelType+" SET made_by_aura = false WHERE id IN :ids", map[string]any{"ids": ids}); err != nil {
		return fmt.Errorf("take labels: %w", err)
	}
	return nil
}

// labelsThere is which of ids are on a list.
func labelsThere(ctx context.Context, c *arcadedb.Client, ids []string) (map[string]bool, error) {
	there := map[string]bool{}
	if len(ids) == 0 {
		return there, nil
	}
	rows, err := c.Query(ctx, "SELECT id FROM "+arcadedb.DocumentLabelType+" WHERE id IN :ids", map[string]any{"ids": ids})
	if err != nil {
		return nil, fmt.Errorf("read labels: %w", err)
	}
	for _, row := range rows {
		there[str(row["id"])] = true
	}
	return there, nil
}

// withoutDead is vs without the values whose label is on no list any more. A name on no list yet stays.
func withoutDead(ctx context.Context, c *arcadedb.Client, vs []Value) ([]Value, error) {
	refs := make([]ValueRef, 0, len(vs))
	for _, v := range vs {
		refs = append(refs, v.ref())
	}
	ids := labelIDs(refs)
	there, err := labelsThere(ctx, c, ids)
	return slices.DeleteFunc(slices.Clone(vs), func(v Value) bool {
		return listOfField[v.Field] != "" && slices.Contains(ids, v.ValueKey) && !there[v.ValueKey]
	}), err
}

// labelIDs is the labels refs name, each once, without the names that are on no list yet.
func labelIDs(refs []ValueRef) []string {
	var ids []string
	for _, ref := range refs {
		if _, labelled := listOfField[ref.Field]; labelled && !strings.HasPrefix(ref.ValueKey, proposedPrefix) && !slices.Contains(ids, ref.ValueKey) {
			ids = append(ids, ref.ValueKey)
		}
	}
	return ids
}

// settleLabels adds to sc what a change of documents does to the labels Aura added: those on a value
// the person gave or confirmed become theirs, and those no document holds any more go. before and after
// are the changed records, after without the ones removed. It runs under the identity's lock, in which
// every record and label is written, so what it reads holds until sc has run; and after sc has the
// records and the history, because endLabels writes over them.
func settleLabels(ctx context.Context, c *arcadedb.Client, sc *script, before, after []Fields, now time.Time) error {
	var had, held, theirs []ValueRef
	changed := make([]string, 0, len(before))
	for _, f := range before {
		changed = append(changed, f.RecordID)
		for _, v := range f.Values {
			had = append(had, v.ref())
		}
	}
	for _, f := range after {
		for _, v := range f.Values {
			held = append(held, v.ref())
			if v.reviewed() {
				theirs = append(theirs, v.ref())
			}
		}
	}
	if ids := labelIDs(theirs); len(ids) > 0 {
		sc.add("UPDATE " + arcadedb.DocumentLabelType + " SET made_by_aura = false WHERE made_by_aura = true AND id IN " + sc.bind(ids))
	}
	freed := slices.DeleteFunc(had, func(ref ValueRef) bool { return slices.Contains(held, ref) })
	gone, err := unheld(ctx, c, labelIDs(freed), changed)
	if err != nil || len(gone) == 0 {
		return err
	}
	return sc.endLabels(ctx, c, gone, false, changed, after, now)
}

// unheld is the labels among ids that Aura added and no document holds but, till now, the changed records.
func unheld(ctx context.Context, c *arcadedb.Client, ids, changed []string) ([]Label, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := c.Query(ctx, "SELECT FROM "+arcadedb.DocumentLabelType+" WHERE id IN :ids AND made_by_aura = true", map[string]any{"ids": ids})
	if err != nil {
		return nil, fmt.Errorf("read the labels Aura added: %w", err)
	}
	var gone []Label
	for _, row := range rows {
		holders, err := c.Query(ctx, "SELECT record_id FROM "+arcadedb.DocumentFieldsType+
			" WHERE values CONTAINS (value_key = :id) AND record_id NOT IN :changed LIMIT 1", map[string]any{"id": row["id"], "changed": changed})
		if err != nil {
			return nil, fmt.Errorf("read who holds a label: %w", err)
		}
		if len(holders) == 0 {
			gone = append(gone, decodeLabel(row))
		}
	}
	return gone, nil
}

// endLabels adds to sc the end of labels, deleted by the person or cleaned up, and of their ids in every
// document, the trash's included, and in the history. after are the records named in changed as sc
// leaves them: one a label goes from is written once more.
func (s *script) endLabels(ctx context.Context, c *arcadedb.Client, gone []Label, deleted bool, changed []string, after []Fields, now time.Time) error {
	ids := make([]string, 0, len(gone))
	for _, label := range gone {
		ids = append(ids, label.ID)
	}
	const names = " CONTAINS (value_key IN :ids)"
	rows, err := c.Query(ctx, "SELECT FROM "+arcadedb.DocumentFieldsType+" WHERE (values"+names+" OR guesses"+names+" OR rejections"+names+
		") AND record_id NOT IN :changed", map[string]any{"ids": ids, "changed": orEmpty(changed)})
	if err != nil {
		return fmt.Errorf("read who names a label: %w", err)
	}
	records := slices.Clone(after)
	for _, row := range rows {
		records = append(records, decodeFields(row))
	}
	var events []Event
	for i := range records {
		touched := false
		for _, label := range gone {
			removed, named := records[i].endLabel(label, deleted, now)
			events, touched = append(events, removed...), touched || named
		}
		if touched {
			s.writeFields(&records[i], now)
		}
	}
	s.writeEvents(events)
	for _, label := range gone {
		id := s.bind(label.ID)
		s.add("UPDATE " + arcadedb.DocumentFieldEventType + " SET value_key = " + s.bind(proposedPrefix+label.Name) + " WHERE value_key = " + id)
		s.add("DELETE FROM " + arcadedb.DocumentLabelType + " WHERE id = " + id)
	}
	return nil
}

// endLabel leaves f without a label that goes. One the person deleted is taken off f as they take it off
// one document, and is no guess any more; one cleaned up stays a guess, by its name. What f refused is
// refused by name too, since the next label of that name may have another id.
func (f *Fields) endLabel(label Label, deleted bool, now time.Time) (events []Event, changed bool) {
	ref := ValueRef{Field: fieldOf(label.Kind), ValueKey: label.ID}
	if deleted {
		events = f.remove(ref, SetByOperator, now)
	}
	if f.rejected(ref) && !f.refusedName(ref.Field, label.Name) {
		f.Rejections, changed = append(f.Rejections, ValueRef{Field: ref.Field, ValueKey: proposedPrefix + label.Name}), true
	}
	for i := len(f.Guesses) - 1; i >= 0; i-- {
		if f.Guesses[i].ref() != ref {
			continue
		}
		changed = true
		if deleted {
			f.Guesses = slices.Delete(f.Guesses, i, i+1)
		} else {
			f.Guesses[i].ValueKey, f.Guesses[i].Display = proposedPrefix+label.Name, label.Name
		}
	}
	return events, changed || len(events) > 0
}
