package crm

// The cleaning of the files nobody linked, which Relaticle did with a command of its own
// (app:purge-pending-uploads). It goes by the rows alone: nothing is in the bucket without one (W75).

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// CleanPendingFiles takes away the files that have been pending for longer than olderThan, object first and
// then row, and says how many went. It stops at the first object the bucket does not take away, whose row
// stays for another time.
func (s *Store) CleanPendingFiles(ctx context.Context, files *Files, olderThan time.Duration) (int, error) {
	if files == nil {
		return 0, errNoFiles
	}
	before := s.now()
	before.Time = before.Time.Add(-olderThan)
	removed := 0
	for {
		wasThere, err := s.cleanOne(ctx, files, before.Time)
		if err != nil || !wasThere {
			return removed, err
		}
		removed++
	}
}

// cleanOne takes away one of the files nobody linked, and says whether there was one. A transaction for each:
// its row stays locked while the bucket takes its object away, and a save that wants it waits for that one
// delete and no more.
func (s *Store) cleanOne(ctx context.Context, files *Files, before time.Time) (bool, error) {
	// What the bucket has taken away is written whatever happens to ctx: a row without its object could
	// still be linked.
	kept := context.WithoutCancel(ctx)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin the cleaning of the files: %w", err)
	}
	defer func() { _ = tx.Rollback(kept) }()
	var isMine bool
	if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended('aura-crm cleaning', 0))").Scan(&isMine); err != nil {
		return false, fmt.Errorf("lock the cleaning of the files: %w", err)
	}
	if !isMine {
		return false, nil
	}
	// FOR UPDATE reads the row again under its lock, and one that a save holds is passed by: it keeps its file.
	var id int64
	var uuid, object string
	err = tx.QueryRow(ctx, `SELECT id, coalesce(uuid::text, ''), coalesce(file_name, '') FROM media
		WHERE collection_name = '`+pending+`' AND created_at < $1 ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`, before).
		Scan(&id, &uuid, &object)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the files nobody linked: %w", err)
	}
	// A file announced and never sent has no object.
	if object != "" {
		if err := files.Delete(ctx, objectKey(uuid, object)); err != nil {
			return false, fmt.Errorf("the file %s: %w", uuid, err)
		}
	}
	end, cancel := context.WithTimeout(kept, storePatience)
	defer cancel()
	if _, err := tx.Exec(end, "DELETE FROM media WHERE id = $1", id); err != nil {
		return false, fmt.Errorf("delete the row of the file %s: %w", uuid, err)
	}
	if err := tx.Commit(end); err != nil {
		return false, fmt.Errorf("end the cleaning of the file %s: %w", uuid, err)
	}
	return true, nil
}
