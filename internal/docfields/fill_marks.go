package docfields

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/documents"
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

// moveRow gives the indexed row of a renamed or moved document its new key, id and name, and says
// whether it did: the ingest reads the new key in its own time, a scan's pages one by one with a model,
// and until then the document would be in no list. The ingest then writes on this same row, which it
// finds by its id, and finds nothing to delete under the old one. The passages stay: the ingest deletes
// only those it wrote, and one too many here would never go. A document that goes to the trash or comes
// back from it is the ingest's to drop and to add, and so is one it has already read under the new key.
func (s *script) moveRow(ctx context.Context, c *arcadedb.Client, identityID, fromKey, toKey string) (bool, error) {
	if strings.HasPrefix(fromKey, TrashPrefix) || strings.HasPrefix(toKey, TrashPrefix) {
		return false, nil
	}
	const columns = "source_key, file_name, df_moved_from, df_moved_name"
	rows, err := c.Query(ctx, "SELECT "+columns+", moved FROM "+
		admittedBy(columns+", (df_moved_at = indexed_at) AS moved", notGone, " WHERE source_key IN :keys"),
		map[string]any{"keys": []string{fromKey, toKey}})
	if err != nil {
		return false, fmt.Errorf("read the row of a moved document: %w", err)
	}
	if len(rows) != 1 || str(rows[0]["source_key"]) != fromKey {
		return false, nil
	}
	id, err := documents.SearchDocumentID(identityID, "s3", toKey)
	if err != nil {
		return false, err
	}
	name, movedAt := str(rows[0]["file_name"]), "indexed_at"
	readKey, readName := fromKey, name
	if rows[0]["moved"] == true {
		readKey, readName = str(rows[0]["df_moved_from"]), str(rows[0]["df_moved_name"])
	}
	if path.Base(toKey) != path.Base(fromKey) {
		name = path.Base(toKey)
	}
	if readKey == toKey {
		// Back where it was read, as after a rename that failed: the ingest has nothing new to read there.
		counts, err := passageCounts(ctx, c, []string{toKey})
		if err != nil {
			return false, err
		}
		if counts[toKey] > 0 {
			name, movedAt = readName, "null"
		}
	}
	s.add("DELETE FROM " + arcadedb.IndexedDocumentType + " WHERE source_key = " + s.bind(toKey))
	s.add("UPDATE " + arcadedb.IndexedDocumentType + " SET source_key = " + s.bind(toKey) + ", search_document_id = " + s.bind(id) +
		", file_name = " + s.bind(name) + ", df_moved_from = " + s.bind(readKey) + ", df_moved_name = " + s.bind(readName) +
		", df_moved_at = " + movedAt + " WHERE source_key = " + s.bind(fromKey))
	return true, nil
}

// markRows says on the indexed rows where a carried record's object is: nothing more is found on a
// key it left, and a key it came back to is as it was. A row that leaves a key the ingest never read is
// deleted: the ingest does not know it.
func (s *script) markRows(fromKey, toKey string, copied bool) {
	update := "UPDATE " + arcadedb.IndexedDocumentType + " SET df_gone_at = "
	left := func(key string) {
		s.add("DELETE FROM " + arcadedb.IndexedDocumentType + " WHERE source_key = " + s.bind(key) + " AND df_moved_at = indexed_at")
		s.add(update + "indexed_at WHERE source_key = " + s.bind(key))
	}
	if fromKey == "" {
		left(toKey)
		return
	}
	s.add(update + "null WHERE source_key = " + s.bind(toKey))
	if !copied {
		left(fromKey)
	}
}
