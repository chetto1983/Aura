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
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm"
)

func exec(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func TestDueFollowsThePersonsDay(t *testing.T) {
	t.Parallel()
	_, caller, pool, _ := recorded(t)
	store := crm.New(pool, crm.Options{Now: func() time.Time { return time.Date(2026, 12, 27, 23, 30, 0, 0, time.UTC) }})
	// One task is left, to be done on the 27th.
	exec(t, pool, `UPDATE tasks SET deleted_at = '2026-12-01' WHERE title <> 'Oggi a mezzogiorno'`)
	exec(t, pool, `UPDATE custom_field_values v SET datetime_value = '2026-12-27 12:00' FROM tasks t, custom_fields f
		WHERE t.id = v.entity_id AND f.id = v.custom_field_id AND f.code = 'due_date' AND t.title = 'Oggi a mezzogiorno'`)
	for zone, want := range map[string]crm.TaskCounts{
		"Europe/Rome": {Total: 1, Overdue: 1},
		"UTC":         {Total: 1, DueThisWeek: 1},
	} {
		caller.Timezone = zone
		summary, err := store.Summary(t.Context(), caller)
		if err != nil || summary.Tasks != want {
			t.Errorf("%s: %+v, %v, want %+v", zone, summary.Tasks, err, want)
		}
	}
}

// The deals of stages that are gone are one row, with no id of theirs in its name. The recording
// already holds one such deal.
func TestDealsOfADeletedStageAreCounted(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := recorded(t)
	exec(t, pool, `DELETE FROM custom_field_options o USING custom_fields f
		WHERE f.id = o.custom_field_id AND f.code = 'stage' AND o.name IN ('Proposta di valore', 'Qualificazione')`)
	const gone = "Fase eliminata"
	pipeline, err := store.Aggregate(t.Context(), caller, "stage", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var counted []int
	for _, row := range pipeline.Rows {
		if row.Label == gone {
			counted = append(counted, row.Count)
		}
	}
	if pipeline.TotalCount != 30 || !slices.Equal(counted, []int{8}) {
		t.Errorf("%d deals in all, rows %+v", pipeline.TotalCount, pipeline.Rows)
	}
	summary, err := store.Summary(t.Context(), caller)
	if err != nil || summary.Opportunities.Total != 30 || summary.Opportunities.ByStage[gone].Count != 8 {
		t.Errorf("the summary: %+v, %v", summary.Opportunities, err)
	}
}

func TestAmountsAddUp(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := recorded(t)
	exec(t, pool, `UPDATE opportunities SET deleted_at = '2026-12-01'`)
	// A thousand deals, of 0.1 and 0.2 in turn.
	exec(t, pool, `INSERT INTO opportunities (id, workspace_id, name, creation_source)
		SELECT 'zz' || lpad(n::text, 24, '0'), '`+caller.WorkspaceID+`', 'Una di mille', 'api' FROM generate_series(1, 1000) n`)
	exec(t, pool, `INSERT INTO custom_field_values (id, tenant_id, entity_type, entity_id, custom_field_id, float_value)
		SELECT 'zz' || lpad(n::text, 24, '0'), f.tenant_id, 'opportunity', 'zz' || lpad(n::text, 24, '0'), f.id,
			CASE n % 2 WHEN 0 THEN 0.1::float8 ELSE 0.2::float8 END
		FROM custom_fields f, generate_series(1, 1000) n WHERE f.code = 'amount' AND f.tenant_id = '`+caller.WorkspaceID+`'`)
	pipeline, err := store.Aggregate(t.Context(), caller, "stage", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	summary, err := store.Summary(t.Context(), caller)
	if err != nil {
		t.Fatal(err)
	}
	written, err := json.Marshal([]any{pipeline, summary.Opportunities})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"total_amount":150,`, `"total_pipeline_value":150,`, `"total_count":1000`} {
		if !strings.Contains(string(written), want) {
			t.Errorf("no %s in %s", want, written)
		}
	}
}

// The number of statements of an answer does not grow with what it holds.
func TestAnOverviewCostsAFewStatements(t *testing.T) {
	t.Parallel()
	store, caller, pool, queries := recorded(t)
	caller.Role = crm.RoleAdmin
	companies, deals := kind(t, "company"), kind(t, "opportunity")
	stages, err := store.Stages(t.Context(), caller)
	if err != nil || len(stages.Options) == 0 {
		t.Fatal(stages, err)
	}
	var record, field string
	if err := pool.QueryRow(t.Context(), `SELECT c.id, f.id FROM companies c, custom_fields f
		WHERE c.name = 'Rossi Srl' AND f.code = 'zona'`).Scan(&record, &field); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		want int64
		ask  func() error
	}{
		{"pipeline", 2, func() error { _, err := store.Aggregate(t.Context(), caller, "stage", nil, nil); return err }},
		{"summary", 3, func() error { _, err := store.Summary(t.Context(), caller); return err }},
		{"history", 2, func() error { _, err := store.Activity(t.Context(), caller, crm.ActivityQuery{Days: 30}); return err }},
		{"a record's history", 3, func() error {
			_, err := store.Activity(t.Context(), caller, crm.ActivityQuery{RecordType: "company", RecordID: record})
			return err
		}},
		{"fields", 1, func() error { _, err := store.Fields(t.Context(), caller, deals); return err }},
		{"stages", 2, func() error { _, err := store.Stages(t.Context(), caller); return err }},
		{"options", 2, func() error { _, err := store.FieldOptions(t.Context(), caller, companies, field); return err }},
	} {
		before := queries.sent.Load()
		if err := c.ask(); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		sent := queries.sent.Load() - before
		t.Logf("%s: %d statements", c.name, sent)
		if sent != c.want {
			t.Errorf("%s: %d statements, want %d", c.name, sent, c.want)
		}
	}
}

// Rows no screen could write take nothing down.
func TestOddRowsStillAnswer(t *testing.T) {
	store, caller, pool, _ := recorded(t)
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	caller.Role = crm.RoleAdmin
	exec(t, pool, `UPDATE custom_field_values v SET float_value = 'NaN' FROM custom_fields f, opportunities o
		WHERE f.id = v.custom_field_id AND f.code = 'amount' AND o.id = v.entity_id AND o.name = 'Trattativa 03'`)
	exec(t, pool, `UPDATE custom_field_values v SET float_value = '-Infinity' FROM custom_fields f, opportunities o
		WHERE f.id = v.custom_field_id AND f.code = 'amount' AND o.id = v.entity_id AND o.name = 'Trattativa 04'`)
	amountsThatAreNoNumberAreNull(t, store, caller)
	if said := strings.Count(log.String(), "not a finite number"); said != 1 {
		t.Errorf("%d warnings of an amount that is no number, want 1: %s", said, &log)
	}
	exec(t, pool, `UPDATE activity_log SET properties = '"oops"', attribute_changes = '[1]', batch_uuid = NULL, causer_id = NULL
		WHERE subject_type = 'opportunity'`)
	exec(t, pool, `UPDATE custom_field_options SET settings = '[]'`)
	exec(t, pool, `UPDATE custom_fields SET settings = '{"additional":"no"}' WHERE type = 'currency'`)
	exec(t, pool, `UPDATE custom_field_values SET json_value = '"not a list"' WHERE json_value IS NOT NULL`)
	pipeline, err := store.Aggregate(t.Context(), caller, "company", nil, nil)
	if err != nil || pipeline.TotalCount != 30 {
		t.Errorf("the pipeline: %+v, %v", pipeline, err)
	}
	if _, err := json.Marshal(pipeline); err != nil {
		t.Errorf("the pipeline is not written: %v", err)
	}
	history, err := store.Activity(t.Context(), caller, crm.ActivityQuery{RecordType: "opportunity", Days: 100000})
	if err != nil || len(history.Items) != 25 || history.Items[0].By != nil || history.Items[0].Source != nil {
		t.Errorf("the history: %+v, %v", history, err)
	}
	if choices, err := store.Stages(t.Context(), caller); err != nil || choices.Options[0].Color != nil {
		t.Errorf("the stages: %+v, %v", choices, err)
	}
	fields, err := store.Fields(t.Context(), caller, kind(t, "opportunity"))
	if err != nil || fields[0].Currency == nil || *fields[0].Currency != "EUR" {
		t.Errorf("the fields: %+v, %v", fields, err)
	}
	past, err := store.Activity(t.Context(), caller, crm.ActivityQuery{Days: 30, Page: crm.MaxPage})
	if err != nil || len(past.Items) != 0 || past.Total == 0 || past.HasMore {
		t.Errorf("past the end: %+v, %v", past, err)
	}
	if _, err := store.FieldOptions(t.Context(), caller, kind(t, "company"), "nobody"); err == nil {
		t.Error("a field nobody has is answered")
	}
}

// amountsThatAreNoNumberAreNull lists the deals twice: those two answer null, and are written.
func amountsThatAreNoNumberAreNull(t *testing.T, store *crm.Store, caller crm.Caller) {
	t.Helper()
	for range 2 {
		unwritable := map[string]bool{"Trattativa 03": true, "Trattativa 04": true}
		for page := 1; page <= 2; page++ {
			listed, err := store.List(t.Context(), caller, kind(t, "opportunity"), crm.ListQuery{PerPage: crm.MaxPerPage, Page: page})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := json.Marshal(listed); err != nil {
				t.Fatalf("the deals are not written: %v", err)
			}
			for _, deal := range listed.Items {
				if name, _ := deal.Attributes["name"].(string); unwritable[name] {
					delete(unwritable, name)
					custom, _ := deal.Attributes["custom_fields"].(map[string]any)
					if amount, there := custom["amount"]; !there || amount != nil {
						t.Errorf("%s: amount %v, want null", name, amount)
					}
				}
			}
		}
		if len(unwritable) != 0 {
			t.Errorf("not listed: %v", unwritable)
		}
	}
}

// Another workspace's records and saves are in no sum and no history.
func TestTheOverviewStaysInTheWorkspace(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := recorded(t)
	caller.Role = crm.RoleAdmin
	before, err := store.Summary(t.Context(), caller)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO workspaces SELECT (json_populate_record(w, '{"id":"`+otherWorkspace+`","slug":"other"}')).* FROM workspaces w WHERE slug = 'aura'`)
	stranger := caller
	stranger.WorkspaceID = otherWorkspace
	empty, err := store.Summary(t.Context(), stranger)
	if err != nil || empty.Companies.Total != 0 || empty.Opportunities.Total != 0 || empty.Tasks.Total != 0 || empty.Opportunities.TotalValue != "0" {
		t.Errorf("their summary: %+v, %v", empty, err)
	}
	history, err := store.Activity(t.Context(), stranger, crm.ActivityQuery{Days: 100000})
	if err != nil || history.Total != 0 {
		t.Errorf("their history: %+v, %v", history, err)
	}
	if _, err := store.Stages(t.Context(), stranger); err == nil {
		t.Error("they read our stages")
	}
	var field string
	if err := pool.QueryRow(t.Context(), "SELECT id FROM custom_fields WHERE code = 'zona'").Scan(&field); err != nil {
		t.Fatal(err)
	}
	companies := kind(t, "company")
	if fields, err := store.Fields(t.Context(), stranger, companies); err != nil || len(fields) != 0 {
		t.Errorf("their fields: %+v, %v", fields, err)
	}
	if choices, err := store.FieldOptions(t.Context(), stranger, companies, field); !errors.Is(err, crm.ErrNotFound) {
		t.Errorf("our field's options, asked by them: %+v, %v", choices, err)
	}
	if choices, err := store.FieldOptions(t.Context(), caller, companies, field); err != nil || len(choices.Options) == 0 {
		t.Errorf("our field's options: %+v, %v", choices, err)
	}
	if after, err := store.Summary(t.Context(), caller); err != nil || after.Companies != before.Companies {
		t.Errorf("our summary: %+v, %v", after, err)
	}
}
