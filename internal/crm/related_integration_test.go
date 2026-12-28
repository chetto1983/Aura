//go:build db_integration

package crm_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/crm"
)

// A name asked again costs nothing more: each list of one record is a query of its own.
func TestAnIncludeAskedAgainCostsNothing(t *testing.T) {
	t.Parallel()
	store, caller, pool, queries := recorded(t)
	var id string
	if err := pool.QueryRow(t.Context(), `SELECT p.company_id FROM people p JOIN companies c ON c.id = p.company_id
		WHERE p.deleted_at IS NULL AND c.deleted_at IS NULL LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	cost := func(include ...string) int64 {
		t.Helper()
		before := queries.sent.Load()
		record, err := store.Get(t.Context(), caller, kind(t, "company"), id, include)
		if err != nil {
			t.Fatal(err)
		}
		people, _ := record.Relations["people"].([]map[string]any)
		if count, _ := record.Attributes["people_count"].(int64); len(people) == 0 || count != int64(len(people)) {
			t.Fatalf("%v: %d people and a count of %v", include, len(people), record.Attributes["people_count"])
		}
		return queries.sent.Load() - before
	}
	once := cost("people", "creator")
	if again := cost(slices.Repeat([]string{"people", "peopleCount", "peopleExists", "creator"}, 50)...); again != once {
		t.Errorf("%d queries for people asked once, %d for people asked fifty times", once, again)
	}
}

// One field's odd settings are that field's: the rest of the CRM still answers.
func TestOddSettingsOfAFieldAreReadAsNone(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	store, caller, pool, _ := recorded(t)
	var field, option string
	if err := pool.QueryRow(t.Context(), `SELECT f.id, o.id FROM custom_fields f JOIN custom_field_options o ON o.custom_field_id = f.id
		WHERE f.code = 'zona' ORDER BY o.id LIMIT 1`).Scan(&field, &option); err != nil {
		t.Fatal(err)
	}
	for id, change := range map[string]string{
		field:  `UPDATE custom_fields SET validation_rules = '{"required":true}' WHERE id = $1`,
		option: `UPDATE custom_field_options SET settings = '["odd"]' WHERE id = $1`,
	} {
		if _, err := pool.Exec(t.Context(), change, id); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		schema, err := store.Schema(t.Context(), caller, kind(t, "company"))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(schema.CustomFields, func(p crm.Pair) bool { return p.Name == "zona" }) {
			t.Error("the schema lost the field")
		}
		if page, err := store.List(t.Context(), caller, kind(t, "company"), crm.ListQuery{}); err != nil || page.Total != 12 {
			t.Fatalf("%d companies, %v", page.Total, err)
		}
	}
	for _, id := range []string{field, option} {
		if times := strings.Count(log.String(), id); times != 1 {
			t.Errorf("%s is in the log %d times, want 1: %s", id, times, log.String())
		}
	}
}

// written is a value as an answer writes it.
func written(t *testing.T, value any) string {
	t.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

const (
	otherWorkspace = "01zzzzzzzzzzzzzzzzzzzzzzz0"
	// theirs is the id of each of the other workspace's records.
	theirs = "01zzzzzzzzzzzzzzzzzzzzzzz1"
)

// Rows of another workspace linked to ours in every way are not seen from here, nor ours from there.
func TestAnotherWorkspacesRowsAreNotAnswered(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := recorded(t)
	companies, notes := kind(t, "company"), kind(t, "note")
	var ourCompany, ourNote string
	if err := pool.QueryRow(t.Context(), `SELECT c.id, n.id FROM noteables l JOIN notes n ON n.id = l.note_id
		JOIN companies c ON c.id = l.noteable_id AND l.noteable_type = 'company'
		WHERE n.deleted_at IS NULL AND c.deleted_at IS NULL LIMIT 1`).Scan(&ourCompany, &ourNote); err != nil {
		t.Fatal(err)
	}
	everything := []string{"people", "opportunities", "notes", "tasks", "companies"}
	read := func(as crm.Caller, e crm.Entity, id string) crm.Record {
		t.Helper()
		record, err := store.Get(t.Context(), as, e, id, everything)
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	company, note := written(t, read(caller, companies, ourCompany)), written(t, read(caller, notes, ourNote))

	for _, insert := range []string{
		`INSERT INTO workspaces SELECT (json_populate_record(w, json_build_object('id', $1::text, 'slug', 'other'))).*
			FROM workspaces w WHERE slug = 'aura' AND $2 <> '' AND $3 <> '' AND $4 <> ''`,
		`INSERT INTO people (id, workspace_id, company_id, name, creation_source) SELECT $2, $1, $3, 'Straniera', 'api' WHERE $4 <> ''`,
		`INSERT INTO opportunities (id, workspace_id, company_id, name, creation_source) SELECT $2, $1, $3, 'Straniera', 'api' WHERE $4 <> ''`,
		`INSERT INTO companies (id, workspace_id, name, creation_source) SELECT $2, $1, 'Straniera', 'api' WHERE $3 <> $4`,
		`INSERT INTO notes (id, workspace_id, title, creation_source) SELECT $2, $1, 'Straniera', 'api' WHERE $3 <> $4`,
		`INSERT INTO tasks (id, workspace_id, title, creation_source) SELECT $2, $1, 'Straniera', 'api' WHERE $3 <> $4`,
		`INSERT INTO noteables (note_id, noteable_type, noteable_id) SELECT note, 'company', company
			FROM (VALUES ($2, $3), ($4, $2)) l (note, company) WHERE $1 <> ''`,
		`INSERT INTO taskables (task_id, taskable_type, taskable_id) SELECT $2, 'company', $3 WHERE $1 <> $4`,
		// A value of theirs on our note, for a field of ours.
		`INSERT INTO custom_field_values (id, tenant_id, entity_type, entity_id, custom_field_id, text_value)
			SELECT $2, $1, 'note', $4, id, 'Straniera' FROM custom_fields WHERE code = 'settore' AND $3 <> ''`,
	} {
		done, err := pool.Exec(t.Context(), typed(insert), otherWorkspace, theirs, ourCompany, ourNote)
		if err != nil || done.RowsAffected() == 0 {
			t.Fatalf("%s: %v, %v", insert, done, err)
		}
	}
	if again := written(t, read(caller, companies, ourCompany)); again != company {
		t.Errorf("with the stranger's rows %s\nwithout %s", again, company)
	}
	if again := written(t, read(caller, notes, ourNote)); again != note {
		t.Errorf("with the stranger's rows %s\nwithout %s", again, note)
	}

	stranger := caller
	stranger.WorkspaceID = otherWorkspace
	record := read(stranger, notes, theirs)
	if ours, _ := record.Relations["companies"].([]map[string]any); len(ours) != 0 || record.Attributes["companies_count"] != int64(0) {
		t.Errorf("another workspace reads our company through its note: %v", record.Relations)
	}
	if fields, _ := record.Attributes["custom_fields"].(map[string]any); len(fields) != 0 {
		t.Errorf("another workspace reads our custom fields: %v", fields)
	}
	if _, err := store.Get(t.Context(), stranger, companies, ourCompany, nil); !errors.Is(err, crm.ErrNotFound) {
		t.Errorf("another workspace reads our company: %v", err)
	}
}

// typed gives the four ids of a statement their type, which Postgres cannot tell from a SELECT.
func typed(statement string) string {
	for _, parameter := range []string{"$1", "$2", "$3", "$4"} {
		statement = strings.ReplaceAll(strings.ReplaceAll(statement, parameter+"::text", parameter), parameter, parameter+"::text")
	}
	return statement
}
