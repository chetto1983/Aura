package docfields

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
)

// TrashPrefix is where a deleted document waits for its purge (spec A4). The file manager
// reserves it and the ingest excludes it, so a trashed document is in no listing and no search.
const TrashPrefix = ".aura-trash/"

// TrashedDocument is one document in the trash. Its record keeps its values, notes and history,
// under TrashKey, until it is restored to OriginalKey or purged after PurgeAfter.
type TrashedDocument struct {
	RecordID    string    `json:"record_id"`
	FileName    string    `json:"file_name"`
	OriginalKey string    `json:"original_key"`
	TrashKey    string    `json:"-"`
	TrashedAt   time.Time `json:"trashed_at"`
	PurgeAfter  time.Time `json:"purge_after"`
}

// trashKey keeps every trashed document apart, two files once under one name included.
func trashKey(recordID, originalKey string) string {
	return TrashPrefix + recordID + "/" + originalKey
}

// MarkTrashed records that the document under key is going to the trash, with its purge time
// fixed now, and returns its entry, which names the key it moves to. A document nobody labelled
// gets its record here. name is what the person knows the document by: a chat upload's key is
// its asset id, so its name rides in the object's metadata; empty falls back to the key's.
func (s *Store) MarkTrashed(ctx context.Context, identityID, key, name string, now, purgeAfter time.Time) (TrashedDocument, error) {
	if name == "" {
		name = path.Base(key)
	}
	f, err := s.Record(ctx, identityID, key)
	if err != nil {
		return TrashedDocument{}, err
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return TrashedDocument{}, err
	}
	if _, err := c.Command(ctx, "UPDATE DocumentFields SET trashed_at = :at, purge_after = :purge, original_key = :key, trashed_name = :name WHERE record_id = :r",
		map[string]any{"at": now.Format(timeLayout), "purge": purgeAfter.Format(timeLayout), "key": key, "name": name, "r": f.RecordID}); err != nil {
		return TrashedDocument{}, fmt.Errorf("mark the document trashed: %w", err)
	}
	return TrashedDocument{RecordID: f.RecordID, FileName: name, OriginalKey: key,
		TrashKey: trashKey(f.RecordID, key), TrashedAt: now, PurgeAfter: purgeAfter}, nil
}

// ClearTrashed forgets that a record was trashed: it is restored, or its move to the trash failed.
func (s *Store) ClearTrashed(ctx context.Context, identityID, recordID string) error {
	c, err := s.client(ctx, identityID)
	if err != nil {
		return err
	}
	if _, err := c.Command(ctx, "UPDATE DocumentFields REMOVE trashed_at, purge_after, original_key, trashed_name WHERE record_id = :r",
		map[string]any{"r": recordID}); err != nil {
		return fmt.Errorf("clear the trash mark: %w", err)
	}
	return nil
}

// Trashed is one document in the trash, or ErrNotFound.
func (s *Store) Trashed(ctx context.Context, identityID, recordID string) (TrashedDocument, error) {
	found, err := s.trashed(ctx, identityID, "record_id = :r", map[string]any{"r": recordID})
	if err != nil {
		return TrashedDocument{}, err
	}
	if len(found) == 0 {
		return TrashedDocument{}, fmt.Errorf("%w: %s is not in the trash", ErrNotFound, recordID)
	}
	return found[0], nil
}

// TrashList is the trash, most recently deleted first.
func (s *Store) TrashList(ctx context.Context, identityID string) ([]TrashedDocument, error) {
	return s.trashed(ctx, identityID, "true", nil)
}

// ExpiredTrash is what the sweep purges: the documents whose purge time has come.
func (s *Store) ExpiredTrash(ctx context.Context, identityID string, now time.Time) ([]TrashedDocument, error) {
	all, err := s.TrashList(ctx, identityID)
	if err != nil {
		return nil, err
	}
	out := make([]TrashedDocument, 0, len(all))
	for _, t := range all {
		// An unreadable purge time is never "now": the sweep would purge on a parse error.
		if !t.PurgeAfter.IsZero() && !t.PurgeAfter.After(now) {
			out = append(out, t)
		}
	}
	return out, nil
}

// trashed reads the records under the trash prefix that carry their trash mark: a record moved
// there by hand has no original key to go back to, and is not the trash's to list.
func (s *Store) trashed(ctx context.Context, identityID, where string, params map[string]any) ([]TrashedDocument, error) {
	c, err := s.client(ctx, identityID)
	if err != nil {
		return nil, err
	}
	if params == nil {
		params = map[string]any{}
	}
	params["prefix"] = TrashPrefix + "%"
	rows, err := c.Query(ctx, "SELECT record_id, source_key, original_key, trashed_name, trashed_at, purge_after FROM DocumentFields "+
		"WHERE source_key LIKE :prefix AND trashed_at IS NOT NULL AND "+where, params)
	if err != nil {
		return nil, fmt.Errorf("read the trash: %w", err)
	}
	out := make([]TrashedDocument, 0, len(rows))
	for _, row := range rows {
		t := TrashedDocument{RecordID: str(row["record_id"]), TrashKey: str(row["source_key"]), OriginalKey: str(row["original_key"])}
		if !strings.HasPrefix(t.TrashKey, TrashPrefix) || t.OriginalKey == "" {
			continue
		}
		if t.FileName = str(row["trashed_name"]); t.FileName == "" {
			t.FileName = path.Base(t.OriginalKey)
		}
		t.TrashedAt, _ = time.Parse(timeLayout, str(row["trashed_at"]))
		t.PurgeAfter, _ = time.Parse(timeLayout, str(row["purge_after"]))
		out = append(out, t)
	}
	// The stamps are RFC 3339 with trimmed nanoseconds, which do not sort as text.
	slices.SortFunc(out, func(a, b TrashedDocument) int { return b.TrashedAt.Compare(a.TrashedAt) })
	return out, nil
}
