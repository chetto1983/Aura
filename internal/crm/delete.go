package crm

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Delete marks a record as deleted, with its line in the history, and answers the name it had. What points
// at it stays. A record that is deleted already is not found.
func (s *Store) Delete(ctx context.Context, c Caller, o Origin, e Entity, id string) (string, error) {
	if !isID(id) {
		return "", ErrNotFound
	}
	var name string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		inside := s.in(tx)
		saved := save{caller: c, origin: o, entity: e, id: id, at: s.now()}
		q := &statement{}
		at := q.arg(saved.at)
		read, err := inside.query(ctx, "UPDATE "+e.Table+" r SET deleted_at = "+at+", updated_at = "+at+
			" WHERE r.id = "+q.arg(id)+" AND "+q.live("r", e.Table, c.WorkspaceID)+" RETURNING r."+e.name, q.args)
		if err != nil {
			return fmt.Errorf("delete the %s: %w", e.Type, err)
		}
		if len(read) == 0 {
			return ErrNotFound
		}
		name, _ = read[0][e.name].(string)
		saved.add("deleted", map[string]any{"old": map[string]any{e.name: name}})
		return inside.addHistory(ctx, saved)
	})
	if err != nil {
		return "", err
	}
	return name, nil
}
