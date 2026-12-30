package docfields

import (
	"context"
	"fmt"
	"strings"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// beforeMarks are what an older Aura's documents are marked with, each once per library under its
// stamp: they are neither filled (spec, section 2.11) nor drawn by themselves.
var beforeMarks = []struct{ stamp, set, unmarked string }{
	// The hashes tell the same paper indexed again from another one loaded under its name.
	{stampFill, "df_fill = '" + fillBefore + "', df_filled_at = indexed_at, df_fill_sha = raw_sha256, " +
		"df_fill_text_sha = normalized_text_sha256", "df_fill IS NULL"},
	{stampPictures, "df_drawn_sha = ifnull(raw_sha256, '')", "df_drawn_sha IS NULL"},
}

// markBefore marks, once per library, the documents an older Aura's rules pass had read, as
// beforeMarks says. Every pass calls it before it reads a document, so none
// that arrived with this code is taken for an old one. It goes in batches, each UPDATE firing the
// rows' triggers (arcadedb.CompleteDocumentFields), and writes its stamp last: a restart goes on.
func (s *Store) markBefore(ctx context.Context, identityID string) error {
	s.mu.Lock()
	marked := s.beforeMarked[identityID]
	s.mu.Unlock()
	if marked {
		return nil
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return err
	}
	for _, mark := range beforeMarks {
		for done := false; !done; {
			if done, err = markBeforeOnce(ctx, identityID, c, mark.stamp, mark.set, mark.unmarked); err != nil {
				return err
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.beforeMarked[identityID] = true
	return nil
}

// markBeforeOnce runs one batch under the identity's lock, so an edit waits for one batch at most.
func markBeforeOnce(ctx context.Context, identityID string, c *arcadedb.Client, stamp, set, unmarked string) (done bool, err error) {
	defer lockIdentity(identityID)()
	stamps, err := c.Query(ctx, "SELECT id FROM "+arcadedb.DocumentFieldsStampType+" WHERE id = :id", map[string]any{"id": stamp})
	if err != nil {
		return false, fmt.Errorf("read the mark of the papers from before: %w", err)
	}
	if len(stamps) > 0 {
		return true, nil
	}
	rows, err := c.Command(ctx, fmt.Sprintf("UPDATE %s SET %s WHERE df_passed_at IS NOT NULL AND %s LIMIT %d",
		arcadedb.IndexedDocumentType, set, unmarked, markBeforeBatch), nil)
	if err != nil {
		return false, fmt.Errorf("mark the papers from before: %w", err)
	}
	if affected(rows) >= markBeforeBatch {
		return false, nil
	}
	return true, writeStamp(ctx, c, stamp)
}

func writeStamp(ctx context.Context, c *arcadedb.Client, id string) error {
	if _, err := c.Command(ctx, "UPDATE "+arcadedb.DocumentFieldsStampType+" SET id = :id UPSERT WHERE id = :id", map[string]any{"id": id}); err != nil {
		return fmt.Errorf("write a mark of the document library: %w", err)
	}
	return nil
}

// typeLeaves remembers the name of a type the person is about to remove or rename, so that a
// starting type does not come back by itself. It is written before the list changes: a name that is
// both on the list and here is on the list.
func typeLeaves(ctx context.Context, c *arcadedb.Client, id, newName string) error {
	rows, err := c.Query(ctx, "SELECT name_key FROM "+arcadedb.DocumentLabelType+" WHERE id = :id AND kind = :kind",
		map[string]any{"id": id, "kind": string(KindType)})
	if err != nil {
		return fmt.Errorf("read label: %w", err)
	}
	if len(rows) == 0 || str(rows[0]["name_key"]) == NameKey(newName) {
		return nil
	}
	return writeStamp(ctx, c, stampTypeLeft+str(rows[0]["name_key"]))
}

func readStamps(ctx context.Context, c *arcadedb.Client) ([]string, error) {
	rows, err := c.Query(ctx, "SELECT id FROM "+arcadedb.DocumentFieldsStampType, nil)
	if err != nil {
		return nil, fmt.Errorf("read what was taken off the lists: %w", err)
	}
	stamps := make([]string, 0, len(rows))
	for _, row := range rows {
		stamps = append(stamps, str(row["id"]))
	}
	return stamps, nil
}

// stampsOf is what the stamps with this prefix remember.
func stampsOf(stamps []string, prefix string) []string {
	var out []string
	for _, stamp := range stamps {
		if rest, ok := strings.CutPrefix(stamp, prefix); ok {
			out = append(out, rest)
		}
	}
	return out
}

// moveRows says on the indexed rows where a carried record's object is: nothing more is found on a
// key it left, and a key it came back to is as it was.
func (s *script) moveRows(fromKey, toKey string, copied bool) {
	goneAt := func(key, at string) {
		s.add("UPDATE " + arcadedb.IndexedDocumentType + " SET df_gone_at = " + at + " WHERE source_key = " + s.bind(key))
	}
	if fromKey == "" {
		goneAt(toKey, "indexed_at")
		return
	}
	goneAt(toKey, "null")
	if !copied {
		goneAt(fromKey, "indexed_at")
	}
}
