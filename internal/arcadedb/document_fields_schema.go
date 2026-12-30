package arcadedb

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// The document fields types live in the identity's own database, beside the passages CocoIndex
// writes, so the server isolates them the way it isolates memory. They are Go's: CocoIndex never
// names them, so no reconcile touches them (docs/superpowers/verification/2026-10-18-document-fields-mirror.md).
const (
	DocumentLabelType       = "DocumentLabel"
	DocumentCustomFieldType = "DocumentCustomField"
	DocumentFieldsType      = "DocumentFields"
	DocumentFieldEventType  = "DocumentFieldEvent"
	DocumentSavedViewType   = "DocumentSavedView"
	DocumentNoteType        = "DocumentNote"
	// DocumentFieldsStampType holds what was done once to a library, a row for each: "library" is the
	// mark of a complete one, the others are docfields's (fill_marks.go).
	DocumentFieldsStampType = "DocumentFieldsStamp"
)

func documentFieldsSchemaStatements() []string {
	return []string{
		"CREATE DOCUMENT TYPE DocumentSavedView IF NOT EXISTS",
		"CREATE PROPERTY DocumentSavedView.id IF NOT EXISTS STRING",
		"CREATE PROPERTY DocumentSavedView.name_key IF NOT EXISTS STRING",
		"CREATE INDEX IF NOT EXISTS ON DocumentSavedView (id) UNIQUE",
		"CREATE INDEX IF NOT EXISTS ON DocumentSavedView (name_key) UNIQUE",
		"CREATE DOCUMENT TYPE DocumentLabel IF NOT EXISTS",
		"CREATE PROPERTY DocumentLabel.id IF NOT EXISTS STRING",
		"CREATE PROPERTY DocumentLabel.kind IF NOT EXISTS STRING",
		"CREATE PROPERTY DocumentLabel.name_key IF NOT EXISTS STRING",
		"CREATE INDEX IF NOT EXISTS ON DocumentLabel (id) UNIQUE",
		// Names are unique per kind, compared lowered and trimmed: name_key is that form.
		"CREATE INDEX IF NOT EXISTS ON DocumentLabel (kind, name_key) UNIQUE",
		"CREATE DOCUMENT TYPE DocumentCustomField IF NOT EXISTS",
		"CREATE PROPERTY DocumentCustomField.id IF NOT EXISTS STRING",
		"CREATE PROPERTY DocumentCustomField.name_key IF NOT EXISTS STRING",
		"CREATE INDEX IF NOT EXISTS ON DocumentCustomField (id) UNIQUE",
		"CREATE INDEX IF NOT EXISTS ON DocumentCustomField (name_key) UNIQUE",
		"CREATE DOCUMENT TYPE DocumentFields IF NOT EXISTS",
		"CREATE PROPERTY DocumentFields.source_key IF NOT EXISTS STRING",
		"CREATE PROPERTY DocumentFields.record_id IF NOT EXISTS STRING",
		"CREATE INDEX IF NOT EXISTS ON DocumentFields (source_key) UNIQUE",
		"CREATE INDEX IF NOT EXISTS ON DocumentFields (record_id) UNIQUE",
		"CREATE DOCUMENT TYPE DocumentFieldEvent IF NOT EXISTS",
		"CREATE PROPERTY DocumentFieldEvent.record_id IF NOT EXISTS STRING",
		"CREATE INDEX IF NOT EXISTS ON DocumentFieldEvent (record_id) NOTUNIQUE",
		"CREATE DOCUMENT TYPE DocumentNote IF NOT EXISTS",
		"CREATE PROPERTY DocumentNote.record_id IF NOT EXISTS STRING",
		"CREATE PROPERTY DocumentNote.note_id IF NOT EXISTS STRING",
		"CREATE PROPERTY DocumentNote.text IF NOT EXISTS STRING",
		"CREATE INDEX IF NOT EXISTS ON DocumentNote (note_id) UNIQUE",
		"CREATE INDEX IF NOT EXISTS ON DocumentNote (record_id) NOTUNIQUE",
		// The note filter searches it with SEARCH_INDEX, as the content search does Passage[text].
		"CREATE INDEX IF NOT EXISTS ON DocumentNote (text) FULL_TEXT",
		"CREATE DOCUMENT TYPE DocumentFieldsStamp IF NOT EXISTS",
		"CREATE PROPERTY DocumentFieldsStamp.id IF NOT EXISTS STRING",
		"CREATE PROPERTY DocumentFieldsStamp.version IF NOT EXISTS STRING",
		"CREATE INDEX IF NOT EXISTS ON DocumentFieldsStamp (id) UNIQUE",
	}
}

// EnsureDocumentFieldsTypes creates the document fields types and indexes. Two DDL passes over
// one database at once can fail inside ArcadeDB (an internal NullPointerException, measured
// 2026-10-18 on 26.10.1), so a caller runs it once per database, not once per request.
func (c *Client) EnsureDocumentFieldsTypes(ctx context.Context) error {
	for _, statement := range documentFieldsSchemaStatements() {
		if _, err := c.Command(ctx, statement, nil); err != nil {
			return fmt.Errorf("arcadedb: ensure document fields schema: %w", err)
		}
	}
	return nil
}

// EnsureDocumentFieldsTriggers puts the triggers in place once ingest's types exist, and reports
// whether they are. It completes nothing: the rows written before the current triggers are left to
// CompleteDocumentFields, so the first request after an update does not wait on them.
func (c *Client) EnsureDocumentFieldsTriggers(ctx context.Context) (bool, error) {
	rows, err := c.Query(ctx, "SELECT name FROM schema:types WHERE name IN :names",
		map[string]any{"names": documentFieldsTargets})
	if err != nil {
		return false, fmt.Errorf("arcadedb: read the indexed types: %w", err)
	}
	if len(rows) < len(documentFieldsTargets) {
		return false, nil
	}
	if err := c.ensureDocumentFieldsTriggers(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// IsDuplicateKey reports a write a UNIQUE index refused.
func IsDuplicateKey(err error) bool {
	var serverErr *ServerError
	return errors.As(err, &serverErr) && strings.Contains(serverErr.Exception, "DuplicatedKeyException")
}
