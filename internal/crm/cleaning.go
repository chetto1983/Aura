package crm

// The cleaning of the files nobody linked, which Relaticle did with a command of its own
// (app:purge-pending-uploads). It goes by the rows alone: nothing is in the bucket without one (W75).

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// cleaningBatch is how many files one transaction of the cleaning takes: their rows stay locked while the
// bucket takes their objects away.
const cleaningBatch = 10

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
		batch, err := s.cleanBatch(ctx, files, before.Time)
		removed += batch
		if err != nil || batch < cleaningBatch {
			return removed, err
		}
	}
}

// unlinked is the row of a file that no text links.
type unlinked struct {
	ID           int64
	UUID, Object string
}

func (s *Store) cleanBatch(ctx context.Context, files *Files, before time.Time) (int, error) {
	// What the bucket has taken away is written whatever happens to ctx: a row without its object could
	// still be linked.
	kept := context.WithoutCancel(ctx)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin the cleaning of the files: %w", err)
	}
	defer func() { _ = tx.Rollback(kept) }()
	var isMine bool
	if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended('aura-crm cleaning', 0))").Scan(&isMine); err != nil {
		return 0, fmt.Errorf("lock the cleaning of the files: %w", err)
	}
	if !isMine {
		return 0, nil
	}
	found, err := unlinkedSince(ctx, tx, before)
	if err != nil {
		return 0, fmt.Errorf("read the files nobody linked: %w", err)
	}
	var gone []int64
	var failed error
	for _, file := range found {
		// A file announced and never sent has no object.
		if file.Object != "" {
			if failed = files.Delete(ctx, objectKey(file.UUID, file.Object)); failed != nil {
				break
			}
		}
		gone = append(gone, file.ID)
	}
	if len(gone) == 0 {
		return 0, failed
	}
	end, cancel := context.WithTimeout(kept, storePatience)
	defer cancel()
	if _, err := tx.Exec(end, "DELETE FROM media WHERE id = ANY ($1)", gone); err != nil {
		return 0, fmt.Errorf("delete the rows of the files nobody linked: %w", err)
	}
	if err := tx.Commit(end); err != nil {
		return 0, fmt.Errorf("end the cleaning of the files: %w", err)
	}
	return len(gone), failed
}

// unlinkedSince locks and reads a batch of the files pending since before. FOR UPDATE reads each row again
// under its lock, and one that a save holds is passed by: it keeps its file.
func unlinkedSince(ctx context.Context, tx pgx.Tx, before time.Time) ([]unlinked, error) {
	rows, err := tx.Query(ctx, `SELECT id, coalesce(uuid::text, ''), coalesce(file_name, '') FROM media
		WHERE collection_name = '`+pending+`' AND created_at < $1 ORDER BY id LIMIT $2 FOR UPDATE SKIP LOCKED`,
		before, cleaningBatch)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[unlinked])
}
