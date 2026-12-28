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

// addedByAura reports whether id is one of foundLabelID's, the only ones that come from a name.
func addedByAura(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.Version() == 5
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

// addFoundLabel inserts the label Aura adds for a name, and forgets that the person once deleted it.
func (s *script) addFoundLabel(id string, kind Kind, name string, now time.Time) {
	at := s.bind(now.Format(timeLayout))
	s.add("INSERT INTO " + arcadedb.DocumentLabelType + " SET id = " + s.bind(id) + ", kind = " + s.bind(string(kind)) +
		", name = " + s.bind(name) + ", name_key = " + s.bind(NameKey(name)) + ", match_algorithm = " + s.bind(string(rules.None)) +
		", match_pattern = '', case_insensitive = false, made_by_aura = true, created_at = " + at + ", updated_at = " + at)
	s.add("DELETE FROM " + arcadedb.DocumentFieldsStampType + " WHERE id = " + s.bind(stampDeleted+id))
}

// takeLabels makes the labels among refs the person's, before a document is given them, so no cleanup
// removes one in between. One Aura added that went since the person read their lists is ErrNotFound: set
// all the same, the document would hold a name nobody can read.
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
	rows, err := c.Command(ctx, "UPDATE "+arcadedb.DocumentLabelType+" SET made_by_aura = false WHERE id IN :ids", map[string]any{"ids": ids})
	if err != nil {
		return fmt.Errorf("take labels: %w", err)
	}
	if affected(rows) == len(ids) {
		return nil
	}
	if rows, err = c.Query(ctx, "SELECT id FROM "+arcadedb.DocumentLabelType+" WHERE id IN :ids", map[string]any{"ids": ids}); err != nil {
		return fmt.Errorf("read labels: %w", err)
	}
	for _, id := range ids {
		if addedByAura(id) && !slices.ContainsFunc(rows, func(row map[string]any) bool { return row["id"] == id }) {
			return fmt.Errorf("%w: a chosen name is no longer on the list", ErrNotFound)
		}
	}
	return nil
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
// every record and label is written, so what it reads holds until sc has run; and after the history is
// added to sc, because it writes the names that go into it. ErrNotFound is a header's correspondent
// that went since the lists were read.
func settleLabels(ctx context.Context, c *arcadedb.Client, sc *script, before, after []Fields) error {
	var had, held, theirs, found []ValueRef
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
			} else if v.Field == FieldCounterparty && !slices.Contains(had, v.ref()) {
				found = append(found, v.ref())
			}
		}
	}
	freed := slices.DeleteFunc(had, func(ref ValueRef) bool { return slices.Contains(held, ref) })
	if ids := labelIDs(theirs); len(ids) > 0 {
		sc.add("UPDATE " + arcadedb.DocumentLabelType + " SET made_by_aura = false WHERE made_by_aura = true AND id IN " + sc.bind(ids))
	}
	if ids := labelIDs(found); len(ids) > 0 {
		rows, err := c.Query(ctx, "SELECT id FROM "+arcadedb.DocumentLabelType+" WHERE id IN :ids", map[string]any{"ids": ids})
		if err != nil {
			return fmt.Errorf("read labels: %w", err)
		}
		if len(rows) != len(ids) {
			return fmt.Errorf("%w: a correspondent went while the document was read", ErrNotFound)
		}
	}
	return dropUnheld(ctx, c, sc, labelIDs(freed), changed)
}

// dropUnheld adds to sc the removal of the labels among ids that Aura added and no document holds but,
// till now, the changed records.
func dropUnheld(ctx context.Context, c *arcadedb.Client, sc *script, ids, changed []string) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := c.Query(ctx, "SELECT id, name FROM "+arcadedb.DocumentLabelType+" WHERE id IN :ids AND made_by_aura = true", map[string]any{"ids": ids})
	if err != nil {
		return fmt.Errorf("read the labels Aura added: %w", err)
	}
	for _, row := range rows {
		id := str(row["id"])
		holders, err := c.Query(ctx, "SELECT record_id FROM "+arcadedb.DocumentFieldsType+
			" WHERE values CONTAINS (value_key = :id) AND record_id NOT IN :changed LIMIT 1", map[string]any{"id": id, "changed": changed})
		if err != nil {
			return fmt.Errorf("read who holds a label: %w", err)
		}
		if len(holders) == 0 {
			sc.dropFoundLabel(id, str(row["name"]))
		}
	}
	return nil
}

// dropFoundLabel removes a label Aura added. It is not DeleteLabel, which remembers a type as taken off
// the list by the person. The history names it by its name from now on.
func (s *script) dropFoundLabel(id, name string) {
	s.add("DELETE FROM " + arcadedb.DocumentLabelType + " WHERE id = " + s.bind(id))
	s.add("UPDATE " + arcadedb.DocumentFieldEventType + " SET value_key = " + s.bind(proposedPrefix+name) + " WHERE value_key = " + s.bind(id))
}
