package docfields

import (
	"context"
	"fmt"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// DocumentRef names a document for a link: its id and the name the operator knows it by.
type DocumentRef struct {
	ID       string `json:"id"`
	FileName string `json:"file_name"`
}

// Duplicate is another document with the same bytes. Older says it was indexed no later than the
// document it is listed under: an upload warns only when it is the most recent copy (operator,
// 2026-12-04), and two copies indexed in the same millisecond both warn.
type Duplicate struct {
	DocumentRef
	Older bool `json:"older"`
}

// duplicatesPredicate keeps the documents whose bytes another document also holds. ArcadeDB's
// SELECT has no HAVING clause (https://docs.arcadedb.com/arcadedb/reference/sql/sql-select; 26.11.1
// answers "mismatched input 'HAVING'", measured 2026-12-04), so the count is filtered one query
// out. A document with no hash is never a duplicate: the outer guard keeps the empty group out.
const duplicatesPredicate = "raw_sha256 IS NOT NULL AND raw_sha256 <> '' AND raw_sha256 IN " +
	"(SELECT raw_sha256 FROM (SELECT raw_sha256, count(*) AS n FROM IndexedDocument GROUP BY raw_sha256) WHERE n > 1)"

// duplicatesOf lists the other documents with the same bytes as row, by name. Ingest hashes
// every object it indexes (services/ingest/app.py, raw_sha256), so equal hashes are equal bytes.
// The two indexed_at strings come from the same column in ArcadeDB's fixed-width
// "yyyy-MM-dd HH:mm:ss.SSS", so comparing them as strings compares the instants.
func duplicatesOf(ctx context.Context, c *arcadedb.Client, row DocumentRow) ([]Duplicate, error) {
	out := []Duplicate{}
	if row.RawSHA256 == "" {
		return out, nil
	}
	rows, err := c.Query(ctx, "SELECT search_document_id, file_name, indexed_at FROM IndexedDocument "+
		"WHERE raw_sha256 = :hash AND search_document_id <> :id ORDER BY file_name",
		map[string]any{"hash": row.RawSHA256, "id": row.ID})
	if err != nil {
		return nil, fmt.Errorf("read the duplicates: %w", err)
	}
	for _, r := range rows {
		out = append(out, Duplicate{
			ID: str(r["search_document_id"]), FileName: str(r["file_name"]),
			Older: str(r["indexed_at"]) <= row.IndexedAt,
		})
	}
	return out, nil
}

// LibraryHashes are the hashes of the contents in the library: what was moved to the trash or
// removed is out at once, before the ingest drops its row. indexed is false for an identity nothing
// was ever indexed for.
func (s *Store) LibraryHashes(ctx context.Context, identityID string) (hashes []string, indexed bool, err error) {
	c, err := s.client(ctx, identityID)
	if err != nil {
		return nil, false, err
	}
	rows, err := c.Query(ctx, "SELECT DISTINCT raw_sha256 FROM "+admittedBy("raw_sha256", "raw_sha256 IS NOT NULL AND "+notGone, ""), nil)
	if arcadedb.IsMissingType(err, arcadedb.IndexedDocumentType) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read the contents of the library: %w", err)
	}
	for _, row := range rows {
		hashes = append(hashes, str(row["raw_sha256"]))
	}
	return hashes, true, nil
}
