package arcadedb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

// documentFieldsProjection pairs each property the triggers keep on Passage and IndexedDocument
// with the DocumentFields column it copies. The _ok columns hold only what the operator set or
// accepted. The review date is the document's alone: nothing reads it on a passage, and copied
// there each review would rewrite every passage of the document.
var documentFieldsProjection = []struct {
	stamped, column string
	documentOnly    bool
}{
	{"df_type", "type", false}, {"df_type_ok", "type_ok", false},
	{"df_counterparty", "counterparty", false}, {"df_counterparty_ok", "counterparty_ok", false},
	{"df_date", "document_date", false}, {"df_date_ok", "document_date_ok", false},
	{"df_tags", "tags", false}, {"df_tags_ok", "tags_ok", false},
	{"df_needs_review", "needs_review", false},
	{"df_reviewed_at", "reviewed_at", true},
}

// extensionExpression is the lower-cased last extension of file_name, "" when it has none. It
// answers as today's LIKE '%.<ext>' does for every group, no extension in fileTypeGroups holding a
// dot. The condition needs its own parentheses inside an UPDATE's SET, and ifnull turns a missing
// name's null into "", so df_ext IS NULL means only "not computed yet" (probed 2026-12-13 on
// 26.12.1). Its literals are double-quoted: the body travels inside EXECUTE SQL '...'. Changing it
// does not refresh documents whose df_ext is already non-null, because the completion fills only
// df_ext IS NULL.
const extensionExpression = `ifnull(if((file_name.lastIndexOf(".") >= 0), ` +
	`file_name.subString(file_name.lastIndexOf(".") + 1).toLowerCase(), ""), "")`

// documentFieldsTargets are the indexed types the projection is kept on.
var documentFieldsTargets = []string{IndexedDocumentType, documentPassageType}

type documentFieldsTrigger struct{ name, event, onType, code string }

// documentFieldsTriggers are AFTER triggers only, as measured on 26.10.1
// (docs/superpowers/verification/2026-10-18-document-fields-mirror.md): a BEFORE CREATE SQL
// trigger cannot UPDATE $record, which has no RID yet, and a failing BEFORE trigger aborts
// CocoIndex's write silently. Each body is one statement, so each target has its own trigger: on
// 26.10.1 a second statement after `;` is a syntax error, though the manual shows one.
//
// CocoIndex writes this Cypher (cocoindex 1.3.1 connectors/neo4j/_cypher.py, build_node_upsert):
//
//	MERGE (n:`Passage` {passage_key: $key_0}) SET n += $props
//
// Through 26.11.1 that created the node with its
// key alone and wrote it again with its properties, so CREATE fired first and UPDATE second. Since
// #12648 (26.12.1) the node is written once, with its properties: CREATE alone. So each target
// carries the same stamp twice, df_stamp_created_<type> on CREATE and df_stamp_<type> on UPDATE.
// The CREATE twin also stamps a plain INSERT that carries its source_key. The UPDATE stamp stays
// for the writers that still create, then update: 26.11.1's MERGE and the `UNWIND ... MERGE ...
// SET` form, whose CREATE finds source_key null and matches nothing. df_stamped rises only once
// source_key is there, so the stamp's own UPDATE fires its trigger once more and matches nothing.
// The stamp names its row as `$record.@rid`: `UPDATE <type> WHERE @rid = $record.@rid` scans the
// whole type, 11.6 ms against 2.6 ms per row on 5,000 passages (measured 2026-10-18).
//
// The extension has triggers of its own on IndexedDocument: it comes from the document's own row,
// and the stamp writes a row once, so a rename would keep the old extension. They write whenever
// the stored extension differs from the name's, so their own UPDATE matches nothing.
func documentFieldsTriggers() []documentFieldsTrigger {
	fromFields := func(column string) string {
		return "first((SELECT " + column + " FROM DocumentFields WHERE source_key = $record.source_key))." + column
	}
	copyFields := func(column string) string { return "$record." + column }
	extension := "UPDATE $record.@rid SET df_ext = " + extensionExpression +
		" WHERE df_ext IS NULL OR df_ext <> " + extensionExpression
	triggers := []documentFieldsTrigger{
		{"df_ext_created_document", "CREATE", IndexedDocumentType, extension},
		{"df_ext_document", "UPDATE", IndexedDocumentType, extension},
	}
	for _, target := range documentFieldsTargets {
		suffix := strings.ToLower(strings.TrimPrefix(target, "Indexed"))
		stamp := "UPDATE $record.@rid SET " + projectionSet(target, fromFields) + " WHERE df_stamped IS NULL AND source_key IS NOT NULL"
		triggers = append(triggers,
			documentFieldsTrigger{"df_fields_create_" + suffix, "CREATE", DocumentFieldsType, projectionUpdate(target, copyFields, "$record.source_key")},
			documentFieldsTrigger{"df_fields_delete_" + suffix, "DELETE", DocumentFieldsType, projectionUpdate(target, clearedField, "$record.source_key")},
			documentFieldsTrigger{"df_fields_update_" + suffix, "UPDATE", DocumentFieldsType, projectionUpdate(target, copyFields, "$record.source_key")},
			documentFieldsTrigger{"df_stamp_created_" + suffix, "CREATE", target, stamp},
			documentFieldsTrigger{"df_stamp_" + suffix, "UPDATE", target, stamp},
		)
	}
	slices.SortFunc(triggers, func(a, b documentFieldsTrigger) int { return strings.Compare(a.name, b.name) })
	return triggers
}

// ClearDocumentFields returns the statements that clear the projection from the indexed rows of
// a source key, key being its expression (a script placeholder). A record's UPDATE stamps only
// the rows of its new key: after a move the old key's rows would keep the moved values until the
// ingest drops them, and a filtered search would find a key whose object is gone.
func ClearDocumentFields(key string) []string {
	out := make([]string, 0, len(documentFieldsTargets))
	for _, target := range documentFieldsTargets {
		out = append(out, projectionUpdate(target, clearedField, key))
	}
	return out
}

func projectionUpdate(target string, value func(column string) string, key string) string {
	return "UPDATE " + target + " SET " + projectionSet(target, value) + " WHERE source_key = " + key
}

func projectionSet(target string, value func(column string) string) string {
	items := make([]string, 0, len(documentFieldsProjection)+1)
	for _, p := range documentFieldsProjection {
		if p.documentOnly && target != IndexedDocumentType {
			continue
		}
		items = append(items, p.stamped+" = "+value(p.column))
	}
	return strings.Join(append(items, "df_stamped = true"), ", ")
}

func clearedField(string) string { return "null" }

// DocumentFieldsStampVersion names the trigger bodies: a record stamped under other bodies is
// stamped again, and a library completed under them is completed again.
func DocumentFieldsStampVersion() string {
	h := sha256.New()
	for _, t := range documentFieldsTriggers() {
		h.Write([]byte(t.name + "\x00" + t.code + "\x00"))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// ensureDocumentFieldsTriggers converges each trigger on its current body, read back from
// schema:triggers: one that differs is dropped and created again. The cascade finds a document's
// rows by source_key, and the pass finds new documents by indexed_at; ingest declares both
// (services/ingest/arcade.py, the same types) but indexes neither, so the indexes come first, and
// an index needs its property declared. The three COLUMNAR indexes let the database count the
// library's types, counterparties and tags while it reads a page (docfields.readLibrary); they too
// need their property declared, and df_tags is counted item by item. df_ext is declared and left
// without an index: measured on 128,000 documents, ArcadeDB uses one and every view gets slower.
//
// Before it creates or replaces a trigger it deletes the library's mark: the old bodies may have
// left rows the new ones would write otherwise, as an older Aura's triggers never copied the review
// date. Deleted first, a stop halfway through the replacement leaves no mark naming new bodies.
func (c *Client) ensureDocumentFieldsTriggers(ctx context.Context) error {
	statements := []string{
		"CREATE PROPERTY " + IndexedDocumentType + ".indexed_at IF NOT EXISTS DATETIME",
		"CREATE INDEX IF NOT EXISTS ON " + IndexedDocumentType + " (indexed_at) NOTUNIQUE",
	}
	for _, target := range documentFieldsTargets {
		statements = append(statements,
			"CREATE PROPERTY "+target+".source_key IF NOT EXISTS STRING",
			"CREATE INDEX IF NOT EXISTS ON "+target+" (source_key) NOTUNIQUE")
	}
	statements = append(statements,
		"CREATE PROPERTY "+IndexedDocumentType+".df_type IF NOT EXISTS STRING",
		"CREATE PROPERTY "+IndexedDocumentType+".df_counterparty IF NOT EXISTS STRING",
		"CREATE PROPERTY "+IndexedDocumentType+".df_tags IF NOT EXISTS LIST OF STRING",
		"CREATE PROPERTY "+IndexedDocumentType+".df_ext IF NOT EXISTS STRING",
		"CREATE INDEX IF NOT EXISTS ON "+IndexedDocumentType+" (df_type) COLUMNAR",
		"CREATE INDEX IF NOT EXISTS ON "+IndexedDocumentType+" (df_counterparty) COLUMNAR",
		"CREATE INDEX IF NOT EXISTS ON "+IndexedDocumentType+" (df_tags BY ITEM) COLUMNAR")
	for _, statement := range statements {
		if _, err := c.Command(ctx, statement, nil); err != nil {
			return fmt.Errorf("arcadedb: index for document fields: %w", err)
		}
	}
	rows, err := c.Query(ctx, "SELECT name, actionCode FROM schema:triggers", nil)
	if err != nil {
		return fmt.Errorf("arcadedb: read triggers: %w", err)
	}
	current := make(map[string]any, len(rows))
	for _, row := range rows {
		current[fmt.Sprint(row["name"])] = row["actionCode"]
	}
	markDeleted := false
	for _, t := range documentFieldsTriggers() {
		code, exists := current[t.name]
		if exists && code == t.code {
			continue
		}
		statements := []string{"CREATE TRIGGER IF NOT EXISTS " + t.name + " AFTER " + t.event + " ON TYPE " + t.onType +
			" EXECUTE SQL '" + t.code + "'"}
		if exists {
			statements = append([]string{"DROP TRIGGER IF EXISTS " + t.name}, statements...)
		}
		if !markDeleted {
			statements = append([]string{"DELETE FROM " + DocumentFieldsStampType + " WHERE id = 'library'"}, statements...)
			markDeleted = true
		}
		for _, statement := range statements {
			if _, err := c.Command(ctx, statement, nil); err != nil {
				return fmt.Errorf("arcadedb: ensure trigger %s: %w", t.name, err)
			}
		}
	}
	return nil
}
