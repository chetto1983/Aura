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
// accepted.
var documentFieldsProjection = []struct{ stamped, column string }{
	{"df_type", "type"}, {"df_type_ok", "type_ok"},
	{"df_counterparty", "counterparty"}, {"df_counterparty_ok", "counterparty_ok"},
	{"df_date", "document_date"}, {"df_date_ok", "document_date_ok"},
	{"df_tags", "tags"}, {"df_tags_ok", "tags_ok"},
	{"df_needs_review", "needs_review"},
}

// documentFieldsTargets are the indexed types the projection is kept on.
var documentFieldsTargets = []string{IndexedDocumentType, documentPassageType}

// restampBatch bounds one request of the re-stamp, so a large library is stamped across several
// requests that each fit the client timeout, and an interrupted pass resumes where it stopped.
const restampBatch = 500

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
func documentFieldsTriggers() []documentFieldsTrigger {
	fromFields := func(column string) string {
		return "first((SELECT " + column + " FROM DocumentFields WHERE source_key = $record.source_key))." + column
	}
	copyFields := func(column string) string { return "$record." + column }
	stamp := "UPDATE $record.@rid SET " + projectionSet(fromFields) + " WHERE df_stamped IS NULL AND source_key IS NOT NULL"
	var triggers []documentFieldsTrigger
	for _, target := range documentFieldsTargets {
		suffix := strings.ToLower(strings.TrimPrefix(target, "Indexed"))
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
	return "UPDATE " + target + " SET " + projectionSet(value) + " WHERE source_key = " + key
}

func projectionSet(value func(column string) string) string {
	items := make([]string, 0, len(documentFieldsProjection)+1)
	for _, p := range documentFieldsProjection {
		items = append(items, p.stamped+" = "+value(p.column))
	}
	return strings.Join(append(items, "df_stamped = true"), ", ")
}

func clearedField(string) string { return "null" }

// documentFieldsStampVersion names the trigger bodies: a record stamped under other bodies is
// stamped again.
func documentFieldsStampVersion() string {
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
// need their property declared, and df_tags is counted item by item.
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
		for _, statement := range statements {
			if _, err := c.Command(ctx, statement, nil); err != nil {
				return fmt.Errorf("arcadedb: ensure trigger %s: %w", t.name, err)
			}
		}
	}
	return nil
}

// restampDocumentFields cascades every record not yet stamped under the current trigger bodies:
// writing its stamp_version is the change that fires the cascade, since an UPDATE that changes
// nothing is not written and fires no trigger (measured 2026-10-18 on 26.10.1). Only records are
// walked: a row of a document with no record needs no stamp, its df_* being null either way.
func (c *Client) restampDocumentFields(ctx context.Context) error {
	params := map[string]any{"version": documentFieldsStampVersion()}
	for {
		rows, err := c.Command(ctx, fmt.Sprintf("UPDATE DocumentFields SET stamp_version = :version "+
			"WHERE stamp_version IS NULL OR stamp_version <> :version LIMIT %d", restampBatch), params)
		if err != nil {
			return fmt.Errorf("arcadedb: stamp document fields onto the indexed rows: %w", err)
		}
		if countUpdated(rows) < restampBatch {
			return nil
		}
	}
}
