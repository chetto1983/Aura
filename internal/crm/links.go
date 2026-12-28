package crm

// The records and the people a task or a note is linked to.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// userMorph is what linksOf calls a person of the workspace.
const userMorph = "user"

// ParseLinks reads the lists of an attach or a detach, all of which must be lists of ids.
func ParseLinks(e Entity, raw map[string]json.RawMessage) (map[string][]string, error) {
	var accepted []string
	for _, link := range e.links {
		accepted = append(accepted, link.argument)
	}
	if len(raw) == 0 {
		return nil, &InputError{"Serve almeno un elenco di id: " + strings.Join(accepted, ", ") + "."}
	}
	for name := range raw {
		if !slices.Contains(accepted, name) {
			return nil, &InputError{fmt.Sprintf("%s non è accettato qui. Accettati: %s.", short(name), strings.Join(accepted, ", "))}
		}
	}
	w, err := ParseWrite(e, raw)
	if err != nil {
		return nil, err
	}
	return w.Links, w.wrong.err()
}

// Link adds links to a task or a note, or takes them away, and answers it with how many it has of each
// kind. A link that is there already is not added again, and one that is not there is not missed.
func (s *Store) Link(ctx context.Context, c Caller, o Origin, e Entity, id string, links map[string][]string, add bool) (Record, error) {
	var counts []string
	for _, link := range e.links {
		counts = append(counts, link.code()+"Count")
	}
	return s.onRecord(ctx, c, e, id, counts, Write{}, func(inside *Store, own locked, _ Write) error {
		current, err := inside.linksOf(ctx, e, own.id)
		if err != nil {
			return err
		}
		names, err := inside.namedToLink(ctx, c, e, current, links, add)
		if err != nil {
			return err
		}
		var found []relinking
		for _, link := range e.links {
			sent, there := links[link.argument]
			switch had := current[link.table]; {
			case !there:
			case add:
				found = append(found, relinking{to: link, add: without(sent, had)})
			default:
				found = append(found, relinking{to: link, remove: without(sent, without(sent, had))})
			}
		}
		saved := save{caller: c, origin: o, entity: e, id: own.id, at: inside.now()}
		if err := inside.relink(ctx, c, e, &saved, found, names); err != nil {
			return err
		}
		return inside.addHistory(ctx, saved)
	})
}

// namedToLink reads the names of what a call links, and refuses what cannot be. A link that is there can be
// taken away whatever became of what it points at; an assignee who is none is no one to take away.
func (s *Store) namedToLink(ctx context.Context, c Caller, e Entity, current, links map[string][]string, add bool) (map[string]map[string]string, error) {
	asked := map[string][]string{}
	for _, link := range e.links {
		ids := links[link.argument]
		if !add {
			if link.table == usersTable {
				continue
			}
			ids = without(ids, current[link.table])
		}
		asked[link.table] = ids
	}
	names, err := s.named(ctx, c, asked, false)
	if err != nil {
		return nil, err
	}
	checked, wrong := checkedWrite{names: names}, refusals{}
	for _, link := range e.links {
		checked.demand(&wrong, link, asked[link.table]...)
	}
	return names, wrong.err()
}

// without are the ids that are not among the others.
func without(ids, others []string) []string {
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return slices.Contains(others, id) })
}

// linksOf reads the ids a task or a note is linked to, by table.
func (s *Store) linksOf(ctx context.Context, e Entity, id string) (map[string][]string, error) {
	sql := "SELECT " + e.Type + "able_type AS of, " + e.Type + "able_id AS id FROM " + e.Type + "ables WHERE " + e.Type + "_id = $1"
	if slices.Contains(e.links, assigneeLinks) {
		sql += " UNION ALL SELECT '" + userMorph + "', user_id FROM " + e.Type + "_user WHERE " + e.Type + "_id = $1"
	}
	read, err := s.query(ctx, sql, []any{id})
	if err != nil {
		return nil, fmt.Errorf("read the links: %w", err)
	}
	links := map[string][]string{}
	for _, row := range read {
		table := usersTable
		if morph := row["of"].(string); morph != userMorph {
			other, known := EntityOf(morph)
			if !known {
				continue
			}
			table = other.Table
		}
		links[table] = append(links[table], row["id"].(string))
	}
	return links, nil
}

// relinking is what changes in the links of one kind.
type relinking struct {
	to          target
	remove, add []string
}

// relink takes links away and adds others, with a line for each: of one kind those removed first, in the
// order of their names and then ids, and those added as they were given. added holds the names of these.
func (s *Store) relink(ctx context.Context, c Caller, e Entity, saved *save, found []relinking, added map[string]map[string]string) error {
	removed := map[string][]string{}
	for _, one := range found {
		if len(one.remove) > 0 {
			removed[one.to.table] = one.remove
		}
	}
	names, err := s.named(ctx, c, removed, true)
	if err != nil {
		return err
	}
	for _, one := range found {
		known := names[one.to.table]
		slices.SortFunc(one.remove, func(a, b string) int { return cmp.Or(cmp.Compare(known[a], known[b]), cmp.Compare(a, b)) })
		if err := s.removeLinks(ctx, e, saved.id, one.to, one.remove); err != nil {
			return err
		}
		if err := s.addLinks(ctx, e, saved.id, one.to, one.add); err != nil {
			return err
		}
		for _, id := range one.remove {
			saved.change(one.to.code(), one.to.label, "relation", logged(id, known[id]), none)
		}
		for _, id := range one.add {
			saved.change(one.to.code(), one.to.label, "relation", none, logged(id, added[one.to.table][id]))
		}
	}
	return nil
}

func (s *Store) removeLinks(ctx context.Context, e Entity, id string, to target, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	sql := "DELETE FROM " + e.Type + "_user WHERE " + e.Type + "_id = $1 AND user_id = ANY ($2::char(26)[])"
	args := []any{id, ids}
	if to.table != usersTable {
		able := e.Type + "able"
		sql = "DELETE FROM " + able + "s WHERE " + e.Type + "_id = $1 AND " + able + "_id = ANY ($2::char(26)[]) AND " + able + "_type = $3"
		args = append(args, entityOfTable(to.table).Type)
	}
	if _, err := s.db.Exec(ctx, sql, args...); err != nil {
		return fmt.Errorf("remove the links to %s: %w", to.table, err)
	}
	return nil
}
