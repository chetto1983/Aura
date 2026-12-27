//go:build db_integration

package crm_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/crm"
)

// What a field keeps encrypted is ciphertext, which no answer carries: not a record, not a list, not
// the history. A hidden field's saves are in the history too.
func TestCiphertextIsAnsweredNowhere(t *testing.T) {
	const ciphertext = "eyJpdiI6InNlZ3JldG8ifQ"
	store, caller, pool, _ := recorded(t)
	caller.Role = crm.RoleAdmin
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	exec(t, pool, `UPDATE custom_fields SET settings = (settings::jsonb || '{"encrypted":true}')::json
		WHERE (entity_type, code) IN (('company', 'settore'), ('people', 'emails'))`)
	exec(t, pool, `UPDATE custom_field_values v SET
			text_value = CASE WHEN v.text_value IS NULL THEN NULL ELSE '`+ciphertext+`' END,
			string_value = CASE WHEN v.string_value IS NULL THEN NULL ELSE '`+ciphertext+`' END,
			json_value = CASE WHEN v.json_value IS NULL THEN NULL ELSE '["`+ciphertext+`"]'::json END
		FROM custom_fields f WHERE f.id = v.custom_field_id AND f.settings->>'encrypted' = 'true'`)
	// Saves of both fields, as the history holds them.
	exec(t, pool, `INSERT INTO activity_log (log_name, description, subject_type, subject_id, event, workspace_id, properties, created_at, updated_at)
		SELECT 'custom_field_changes', 'custom_field_changes', f.entity_type, v.entity_id, 'custom_field_changes', v.tenant_id,
			json_build_object('custom_field_changes', json_build_array(json_build_object('code', f.code, 'label', f.name, 'type', f.type,
				'old', json_build_object('value', '`+ciphertext+`', 'label', '`+ciphertext+`'),
				'new', json_build_object('value', '`+ciphertext+`', 'label', '`+ciphertext+`'))))::jsonb, now(), now()
		FROM custom_field_values v JOIN custom_fields f ON f.id = v.custom_field_id WHERE f.settings->>'encrypted' = 'true'`)

	var answered []any
	for name, code := range map[string]string{"company": "settore", "people": "emails"} {
		listed, err := store.List(t.Context(), caller, kind(t, name), crm.ListQuery{PerPage: crm.MaxPerPage})
		if err != nil || len(listed.Items) == 0 {
			t.Fatal(listed, err)
		}
		for _, record := range listed.Items {
			custom, _ := record.Attributes["custom_fields"].(map[string]any)
			if value, there := custom[code]; len(custom) > 0 && (!there || value != nil) {
				t.Errorf("%s %s: %s is %#v, want null", name, record.ID, code, value)
			}
		}
		answered = append(answered, listed)
	}
	var company string
	if err := pool.QueryRow(t.Context(), `SELECT p.company_id FROM people p WHERE p.company_id IS NOT NULL
		AND p.deleted_at IS NULL ORDER BY p.id LIMIT 1`).Scan(&company); err != nil {
		t.Fatal(err)
	}
	with, err := store.Get(t.Context(), caller, kind(t, "company"), company, []string{"people"})
	if err != nil {
		t.Fatal(err)
	}
	history := func() crm.ActivityPage {
		t.Helper()
		page, err := store.Activity(t.Context(), caller, crm.ActivityQuery{Days: 1})
		if err != nil || len(page.Items) == 0 {
			t.Fatal(page, err)
		}
		return page
	}
	changed := 0
	for _, save := range history().Items {
		for _, change := range save.Changes {
			if change.Old == nil && change.New == nil {
				changed++
			}
		}
	}
	if changed == 0 {
		t.Error("the history no longer says that the field changed")
	}
	answered = append(answered, with, history())
	exec(t, pool, `UPDATE custom_fields SET active = false WHERE settings->>'encrypted' = 'true'`)
	answered = append(answered, history())

	written, err := json.Marshal(answered)
	if err != nil {
		t.Fatal(err)
	}
	if i := strings.Index(string(written), ciphertext); i >= 0 {
		t.Errorf("an answer carries ciphertext: %s", written[max(i-200, 0):i])
	}
	if said := strings.Count(log.String(), "is encrypted"); said != 2 {
		t.Errorf("%d warnings for two encrypted fields: %s", said, &log)
	}
}
