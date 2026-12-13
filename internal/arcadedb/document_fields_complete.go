package arcadedb

import (
	"context"
	"fmt"
)

// DocumentFieldsStampType holds the mark of a complete library: one row, id "library".
const DocumentFieldsStampType = "DocumentFieldsStamp"

// completeBatch bounds the rows one statement of the completion writes, so a large library is
// completed across many short requests, each fitting the client timeout, and one batch holds an
// operator's edit back for about 150 ms (measured 2026-12-13 on 128,000 documents).
const completeBatch = 500

// CompleteDocumentFields runs one batch of the completion: the records not yet stamped under the
// current triggers, then the documents with no df_ext. When neither has anything left it writes
// the mark and reports done.
//
// Writing a record's stamp_version is the change that fires its cascade, since an UPDATE that
// changes nothing is not written and fires no trigger (measured 2026-10-18 on 26.10.1); the cascade
// also fills df_ext on the documents it writes. The walk then reaches the documents no record
// names. A batch that fails returns its error before the mark, so the next call resumes the walk.
func (c *Client) CompleteDocumentFields(ctx context.Context) (done bool, err error) {
	version := DocumentFieldsStampVersion()
	rows, err := c.Command(ctx, fmt.Sprintf("UPDATE %s SET stamp_version = :version "+
		"WHERE stamp_version IS NULL OR stamp_version <> :version LIMIT %d", DocumentFieldsType, completeBatch),
		map[string]any{"version": version})
	if err != nil {
		return false, fmt.Errorf("arcadedb: stamp document fields onto the indexed rows: %w", err)
	}
	if countUpdated(rows) >= completeBatch {
		return false, nil
	}
	rows, err = c.Command(ctx, fmt.Sprintf("UPDATE %s SET df_ext = %s WHERE df_ext IS NULL LIMIT %d",
		IndexedDocumentType, extensionExpression, completeBatch), nil)
	if err != nil {
		return false, fmt.Errorf("arcadedb: store the documents' extensions: %w", err)
	}
	if countUpdated(rows) >= completeBatch {
		return false, nil
	}
	if _, err := c.Command(ctx, "UPDATE "+DocumentFieldsStampType+" SET id = 'library', version = :version "+
		"UPSERT WHERE id = 'library'", map[string]any{"version": version}); err != nil {
		return false, fmt.Errorf("arcadedb: mark the document library complete: %w", err)
	}
	return true, nil
}

// DocumentFieldsComplete reports whether the mark names the current triggers.
func (c *Client) DocumentFieldsComplete(ctx context.Context) (bool, error) {
	rows, err := c.Query(ctx, "SELECT version FROM "+DocumentFieldsStampType+" WHERE id = 'library'", nil)
	if err != nil {
		return false, fmt.Errorf("arcadedb: read the document library's mark: %w", err)
	}
	return len(rows) == 1 && rows[0]["version"] == DocumentFieldsStampVersion(), nil
}
