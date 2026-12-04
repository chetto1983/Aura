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

// duplicatesPredicate keeps the documents whose bytes another document also holds. ArcadeDB's
// SELECT has no HAVING clause (https://docs.arcadedb.com/arcadedb/reference/sql/sql-select; 26.11.1
// answers "mismatched input 'HAVING'", measured 2026-12-04), so the count is filtered one query
// out. A document with no hash is never a duplicate: the outer guard keeps the empty group out.
const duplicatesPredicate = "raw_sha256 IS NOT NULL AND raw_sha256 <> '' AND raw_sha256 IN " +
	"(SELECT raw_sha256 FROM (SELECT raw_sha256, count(*) AS n FROM IndexedDocument GROUP BY raw_sha256) WHERE n > 1)"

// duplicatesOf lists the other documents with the same bytes as row, by name. Ingest hashes
// every object it indexes (services/ingest/app.py, raw_sha256), so equal hashes are equal bytes.
func duplicatesOf(ctx context.Context, c *arcadedb.Client, row DocumentRow) ([]DocumentRef, error) {
	out := []DocumentRef{}
	if row.RawSHA256 == "" {
		return out, nil
	}
	rows, err := c.Query(ctx, "SELECT search_document_id, file_name FROM IndexedDocument "+
		"WHERE raw_sha256 = :hash AND search_document_id <> :id ORDER BY file_name",
		map[string]any{"hash": row.RawSHA256, "id": row.ID})
	if err != nil {
		return nil, fmt.Errorf("read the duplicates: %w", err)
	}
	for _, r := range rows {
		out = append(out, DocumentRef{ID: str(r["search_document_id"]), FileName: str(r["file_name"])})
	}
	return out, nil
}
