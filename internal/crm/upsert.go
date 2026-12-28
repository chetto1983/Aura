package crm

// A row of an import: the record that has its email or its domain is changed, or a new one is made.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// UpsertResult is the record a row was saved in, and whether it was made for it.
type UpsertResult struct {
	Record  Record
	Created bool
}

// DuplicatesError refuses a row whose value several records have: a person decides whose it is.
type DuplicatesError struct {
	// IDs are those of the records, the oldest first, and at most mostHolders.
	IDs []string
	// Text names them for a person to read.
	Text string
}

func (e *DuplicatesError) Error() string { return e.Text }

// mostHolders is how many of the records that have one value are read, and shownHolders how many are named.
const (
	mostHolders  = 25
	shownHolders = 3
)

// Upsert saves a row, matched on a value of the kind's Match field: it changes the one record that has the
// value, letters aside, or creates one that has it. With merge the lists of the write are added to those of
// the record, past the limit of the field too; without, they take their place. The value itself is always
// kept. Sent again, a row changes nothing.
//
// The value is locked before it is looked for, and nobody can gain it meanwhile: writes of one value at one
// moment make one record, whoever makes them (see bring).
func (s *Store) Upsert(ctx context.Context, c Caller, o Origin, e Entity, match string, merge bool, w Write) (UpsertResult, error) {
	w, err := s.prepare(ctx, c, e, w.withName(e))
	if err != nil {
		return UpsertResult{}, err
	}
	w.merges = merge
	if w.Custom == nil {
		w.Custom = map[string]json.RawMessage{}
	}
	if err := w.matchOn(e, match); err != nil {
		return UpsertResult{}, err
	}
	if w.matched.value == "" {
		// Nothing to look for: what else is wrong is said with it.
		_, err := s.check(ctx, c, e, w, holding{})
		return UpsertResult{}, err
	}
	if len(w.formatted) > 0 {
		// Only to know Relaticle's form of a text from another text: who the record is, is asked again below.
		found, err := s.holders(ctx, c, e, w.matched, "")
		if err != nil {
			return UpsertResult{}, err
		}
		if len(found) == 1 {
			if w, err = s.restating(ctx, c, e, found[0].id, w); err != nil {
				return UpsertResult{}, err
			}
		}
	}
	var made UpsertResult
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) (err error) {
		made, err = s.in(tx).upsert(ctx, c, o, e, w)
		return err
	})
	if err != nil {
		return UpsertResult{}, err
	}
	return made, nil
}

func (s *Store) upsert(ctx context.Context, c Caller, o Origin, e Entity, w Write) (UpsertResult, error) {
	w, err := s.bring(ctx, c, e, w)
	if err != nil {
		return UpsertResult{}, err
	}
	own, err := s.holder(ctx, c, e, w.matched)
	if err != nil {
		return UpsertResult{}, err
	}
	if own.id == "" {
		if w.unkept != nil {
			w.refuseMatch(w.matched.field, w.unkept)
		}
		record, err := s.create(ctx, c, o, e, w)
		return UpsertResult{Record: record, Created: true}, err
	}
	if err := s.update(ctx, c, o, e, own, w); err != nil {
		return UpsertResult{}, err
	}
	record, err := s.Get(ctx, c, e, own.id, nil)
	return UpsertResult{Record: record}, err
}

// matchOn reads the value a row is matched on. One that cannot be is among what is wrong with the write.
func (w *Write) matchOn(e Entity, sent string) error {
	i := slices.IndexFunc(w.fields, func(f field) bool { return f.Code == e.match && e.match != "" })
	if i < 0 || !w.fields[i].unique() || w.fields[i].Encrypted {
		return &InputError{"Il campo " + e.match + " non è in uso o non è unico: da qui non si può sapere di chi è la riga."}
	}
	f := w.fields[i]
	value, err := f.entry(strings.TrimSpace(sent))
	if err != nil && f.Type == "domain" {
		// A company is found by the address of somebody there, which is no domain to keep.
		_, host, _ := strings.Cut(sent, "@")
		value, w.unkept = storedDomain(host), err
	}
	switch {
	case value != "":
		w.matched = claim{f, value, value}
	case err != nil:
		w.refuseMatch(f, err)
	default:
		w.refuseMatch(f, errors.New("serve il valore con cui cercare il record"))
	}
	return nil
}

func (w *Write) refuseMatch(f field, why error) {
	w.wrong = w.wrong.clone()
	w.wrong.add(customFieldsArgument+"."+f.Code, f.Name, "%s.", why)
}

// holder finds the one live record that has the value and holds its row, the zero one when none has it. The
// caller has locked the value, so that no record can gain it; the one found may still lose it, or be deleted,
// while its row is waited for, and then the look is made again.
func (s *Store) holder(ctx context.Context, c Caller, e Entity, of claim) (locked, error) {
	for {
		found, err := s.holders(ctx, c, e, of, "")
		if err != nil || len(found) == 0 {
			return locked{}, err
		}
		if len(found) > 1 {
			return locked{}, duplicates(of, found)
		}
		own, err := s.lock(ctx, c, e, found[0].id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return locked{}, err
		}
		still, err := s.holders(ctx, c, e, of, own.id)
		if err != nil {
			return locked{}, err
		}
		if len(still) == 1 {
			return own, nil
		}
	}
}

type holder struct{ id, name string }

// holders are the live records that have the value of a field, the oldest first. With an id, only that one.
func (s *Store) holders(ctx context.Context, c Caller, e Entity, of claim, id string) ([]holder, error) {
	q := &statement{}
	sql := "SELECT r.id::text AS id, r." + e.name + " AS name FROM custom_field_values v JOIN " + e.Table +
		" r ON r.id = v.entity_id AND " + q.live("r", e.Table, c.WorkspaceID) +
		" CROSS JOIN (SELECT " + q.arg(of.value) + "::text AS value, " + q.arg(fieldKinds[of.field.Type].column) + "::text AS kept) a" +
		" WHERE v.custom_field_id = " + q.arg(of.field.ID) + " AND v.tenant_id = " + q.arg(c.WorkspaceID) +
		" AND v.entity_type = " + q.arg(e.Type) + " AND " + sameKept
	if id != "" {
		sql += " AND v.entity_id = " + q.arg(id)
	}
	read, err := s.query(ctx, sql+" ORDER BY r.created_at, r.id LIMIT "+q.arg(mostHolders), q.args)
	if err != nil {
		return nil, fmt.Errorf("look for the record of a value: %w", err)
	}
	found := make([]holder, len(read))
	for i, row := range read {
		found[i].id, _ = row["id"].(string)
		found[i].name, _ = row["name"].(string)
	}
	return found, nil
}

// duplicates asks a person to decide, naming the records and not their ids.
func duplicates(of claim, found []holder) *DuplicatesError {
	asked := &DuplicatesError{}
	var named []string
	for _, one := range found {
		asked.IDs = append(asked.IDs, one.id)
		if len(named) < shownHolders {
			named = append(named, short(one.name))
		}
	}
	others := ""
	if len(found) > shownHolders {
		others = " e altri"
	}
	asked.Text = fmt.Sprintf("%s: %s è di più record: %s%s. Lascialo a uno solo, poi riprova.",
		of.field.Name, short(of.shown), strings.Join(named, ", "), others)
	return asked
}
