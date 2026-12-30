//go:build db_integration

package crm_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// named lists the names of the records of a kind a filter keeps, in order.
func named(t *testing.T, store *crm.Store, caller crm.Caller, entity, filter string) []string {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(filter))
	decoder.UseNumber()
	var asked map[string]any
	if err := decoder.Decode(&asked); err != nil {
		t.Fatalf("%s: %v", filter, err)
	}
	page, err := store.List(t.Context(), caller, kind(t, entity), crm.ListQuery{Filter: asked, Sort: crm.Sort{Field: "name"}, PerPage: 25})
	if err != nil {
		t.Fatalf("%s: %v", filter, err)
	}
	if page.Total != len(page.Items) {
		t.Fatalf("%s: %d records on a page of %d", filter, len(page.Items), page.Total)
	}
	names := []string{}
	for _, item := range page.Items {
		name, _ := item.Attributes["name"].(string)
		names = append(names, name)
	}
	return names
}

// A condition and its $not share out the records, whatever they hold: a null in the middle would
// lose some of both.
func TestNotKeepsWhatTheConditionLeavesOut(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := recorded(t)
	var day string
	if err := pool.QueryRow(t.Context(), "SELECT to_char(created_at, 'YYYY-MM-DD') FROM companies WHERE name = 'Vuota Spa'").Scan(&day); err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{
		"UPDATE companies SET created_at = NULL, updated_at = NULL WHERE name = 'Rossi Srl'",
		"UPDATE opportunities SET created_at = NULL WHERE name = 'Trattativa 03'",
		// Three ways to hold nothing in a list, the first of a shape no list has.
		`UPDATE custom_field_values v SET json_value = '"rossi.example"' FROM custom_fields f WHERE f.id = v.custom_field_id AND f.code = 'domains' AND v.json_value::text LIKE '%rossi%'`,
		`UPDATE custom_field_values v SET json_value = 'null' FROM custom_fields f WHERE f.id = v.custom_field_id AND f.code = 'etichette' AND v.json_value::text LIKE '%cliente%'`,
		`UPDATE custom_field_values v SET json_value = '[]' FROM custom_fields f WHERE f.id = v.custom_field_id AND f.code = 'sito' AND v.json_value::text LIKE '%damico%'`,
	} {
		if done, err := pool.Exec(t.Context(), change); err != nil || done.RowsAffected() != 1 {
			t.Fatalf("%s: %v, %v", change, done, err)
		}
	}
	for entity, conditions := range map[string][]string{
		"company": {
			`"created_at":{"$lte":"` + day + `"}`, `"created_at":{"$eq":"` + day + `"}`, `"updated_at":{"$is_empty":true}`, `"name":{"$contains":"a"}`,
			`"accountOwner":{"$is_empty":false}`, `"custom_fields":{"domains":{"$contains":"example"}}`, `"custom_fields":{"domains":{"$is_empty":true}}`,
			`"custom_fields":{"etichette":{"$has_any":["vip"]}}`, `"custom_fields":{"etichette":{"$is_empty":true}}`,
			`"custom_fields":{"sito":{"$is_empty":true}}`, `"custom_fields":{"sito":{"domain":{"$in":["esempio.example"]}}}`,
			`"custom_fields":{"dipendenti":{"$gte":10}}`, `"custom_fields":{"zona":{"$eq":"Nord"}}`, `"custom_fields":{"icp":{"$eq":false}}`,
		},
		"opportunity": {
			`"stale_days":{"$gte":30}`, `"company":{"$is_empty":true}`, `"custom_fields":{"stage":{"$eq":"Prospezione"}}`,
			`"custom_fields":{"amount":{"$gt":0}}`, `"custom_fields":{"close_date":{"$lt":"` + crmtest.ReadRecording(t).At.Format(time.DateOnly) + `"}}`,
		},
	} {
		total := map[string]int{"company": 12, "opportunity": 30}[entity]
		for _, condition := range conditions {
			count := func(filter string) int {
				t.Helper()
				var asked map[string]any
				decoder := json.NewDecoder(strings.NewReader(filter))
				decoder.UseNumber()
				if err := decoder.Decode(&asked); err != nil {
					t.Fatal(err)
				}
				page, err := store.List(t.Context(), caller, kind(t, entity), crm.ListQuery{Filter: asked, PerPage: 1})
				if err != nil {
					t.Fatalf("%s: %v", filter, err)
				}
				return page.Total
			}
			kept, left := count(`{`+condition+`}`), count(`{"$not":{`+condition+`}}`)
			if kept+left != total || kept == 0 || left == 0 {
				t.Errorf("%s: %d kept and %d left out of %d", condition, kept, left, total)
			}
		}
	}
}

// What a field keeps encrypted cannot be compared: a filter on it would find nobody, or everybody, a
// search some letters of the ciphertext, and a sort would follow it.
func TestAnEncryptedFieldIsNotCompared(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := recorded(t)
	if hits := found(t, store, caller, "Cartiere"); len(hits) == 0 {
		t.Fatal("nothing holds the text searched below")
	}
	if _, err := pool.Exec(t.Context(), `UPDATE custom_fields SET settings = (settings::jsonb || '{"encrypted":true}')::json
		WHERE code = 'settore'`); err != nil {
		t.Fatal(err)
	}
	for _, operator := range []string{"$eq", "$contains"} {
		_, err := store.List(t.Context(), caller, kind(t, "company"), crm.ListQuery{Filter: map[string]any{
			"custom_fields": map[string]any{"settore": map[string]any{operator: "Cartiere"}},
		}})
		if said := refusal(t, err); !strings.HasPrefix(said, "filter.custom_fields.settore: è cifrato") {
			t.Errorf("%s: %s", operator, said)
		}
	}
	if hits := found(t, store, caller, "Cartiere"); len(hits) != 0 {
		t.Errorf("a search finds %q", hits)
	}
	_, err := store.List(t.Context(), caller, kind(t, "company"), crm.ListQuery{Sort: crm.Sort{Field: "settore"}})
	if said := refusal(t, err); !strings.HasPrefix(said, `Non si può ordinare per "settore".`) || strings.Contains(said, "settore,") {
		t.Errorf("a sort: %s", said)
	}
	schema, err := store.Schema(t.Context(), caller, kind(t, "company"))
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range schema.FilterableFields {
		custom, _ := pair.Value.(crm.Object)
		if pair.Name == "custom_fields" && (len(custom) == 0 || slices.ContainsFunc(custom, func(p crm.Pair) bool { return p.Name == "settore" })) {
			t.Errorf("the schema offers it: %v", custom)
		}
	}
}

// The rows another workspace links to ours are neither found nor counted as links.
func TestAFilterStaysInTheWorkspace(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := recorded(t)
	var ours string
	if err := pool.QueryRow(t.Context(), "SELECT id FROM companies WHERE name = 'Vuota Spa'").Scan(&ours); err != nil {
		t.Fatal(err)
	}
	for _, insert := range []string{
		`INSERT INTO workspaces SELECT (json_populate_record(w, '{"id":"` + otherWorkspace + `","slug":"other"}')).* FROM workspaces w WHERE slug = 'aura'`,
		`INSERT INTO people (id, workspace_id, company_id, name, creation_source) VALUES ('` + theirs + `', '` + otherWorkspace + `', '` + ours + `', 'Straniera', 'api')`,
		`INSERT INTO custom_field_values (id, tenant_id, entity_type, entity_id, custom_field_id, text_value)
			SELECT '` + theirs + `', '` + otherWorkspace + `', 'company', '` + ours + `', id, 'Straniera' FROM custom_fields WHERE code = 'settore'`,
	} {
		if _, err := pool.Exec(t.Context(), insert); err != nil {
			t.Fatalf("%s: %v", insert, err)
		}
	}
	for _, filter := range []string{`{"people":{"$in":["` + theirs + `"]}}`, `{"custom_fields":{"settore":{"$eq":"Straniera"}}}`} {
		if got := named(t, store, caller, "company", filter); len(got) != 0 {
			t.Errorf("%s keeps %v", filter, got)
		}
	}
	if hits := found(t, store, caller, "Straniera"); len(hits) != 0 {
		t.Errorf("a search finds the other workspace's %v", hits)
	}
	stranger := caller
	stranger.WorkspaceID = otherWorkspace
	if got := named(t, store, stranger, "people", `{"company":{"$is_empty":true}}`); !slices.Equal(got, []string{"Straniera"}) {
		t.Errorf("their person linked to our company alone: %v", got)
	}
	answered, err := store.Search(t.Context(), stranger, "Straniera", 0)
	if err != nil || len(answered.Results) != 1 || answered.Results[0].Subtitle != "" {
		t.Errorf("their search says our company's name: %+v, %v", answered, err)
	}
}

// Postgres itself gives a query up: a caller who waits, or one who has gone, does not keep it at work.
func TestAQueryGivesUpOnItsOwn(t *testing.T) {
	address := crmtest.RecordedDatabase(t)
	pool, err := crmdb.Open(t.Context(), address+"&statement_timeout=1000")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var caller crm.Caller
	if err := pool.QueryRow(t.Context(), "SELECT id FROM workspaces WHERE slug = 'aura'").Scan(&caller.WorkspaceID); err != nil {
		t.Fatal(err)
	}
	holder, err := pgx.Connect(t.Context(), address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Close(context.Background()) }()
	if _, err := holder.Exec(t.Context(), "BEGIN; LOCK TABLE people"); err != nil {
		t.Fatal(err)
	}
	store := crm.New(pool, crm.Options{})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for name, ask := range map[string]func() error{
		"list":   func() error { _, err := store.List(ctx, caller, kind(t, "people"), crm.ListQuery{}); return err },
		"search": func() error { _, err := store.Search(ctx, caller, "a", 0); return err },
	} {
		err := ask()
		if _, told := errors.AsType[*crm.InputError](err); err == nil || told || ctx.Err() != nil {
			t.Errorf("%s on a table that is held: %v, want a failure that is not the caller's, before they give up", name, err)
		}
	}
	if _, err := holder.Exec(t.Context(), "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.List(ctx, caller, kind(t, "people"), crm.ListQuery{}); err != nil {
		t.Errorf("the table is free again: %v", err)
	}
}
