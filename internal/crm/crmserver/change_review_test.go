//go:build db_integration

package crmserver_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// shownFields are the custom fields and the other attributes of the record a call answers.
func shownFields(t *testing.T, said string) (attributes map[string]any, labels func(code string) []string) {
	t.Helper()
	var answered struct {
		Data struct {
			Attributes map[string]any `json:"attributes"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(said), &answered); err != nil {
		t.Fatalf("%v: %s", err, said)
	}
	return answered.Data.Attributes, func(code string) []string {
		custom, _ := answered.Data.Attributes["custom_fields"].(map[string]any)
		entries, _ := custom[code].([]any)
		var labels []string
		for _, entry := range entries {
			choice, _ := entry.(map[string]any)
			label, _ := choice["label"].(string)
			labels = append(labels, label)
		}
		return labels
	}
}

// A list Relaticle wrote with a number or a null among its texts loses nothing: the number is its text.
func TestAListRelaticleWroteLosesNothing(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	id := c.made("create-company-tool", `{"name":"Elenco strano","custom_fields":{"etichette":["Cliente"]}}`)
	c.run(`UPDATE custom_field_values SET json_value = '["Cliente", 2026, null]' WHERE entity_id = $1 AND json_value::text = '["Cliente"]'`, id)
	_, labels := shownFields(t, c.ok("get-company-tool", `{"id":"`+id+`"}`))
	if got := labels("etichette"); !slices.Equal(got, []string{"Cliente", "2026"}) {
		t.Fatalf("read as %q", got)
	}
	_, labels = shownFields(t, c.ok("update-company-tool", `{"id":"`+id+`","custom_fields":{"etichette":["Cliente","2026","nuova"]}}`))
	if got := labels("etichette"); !slices.Equal(got, []string{"Cliente", "2026", "nuova"}) {
		t.Errorf("after a third: %q", got)
	}
	line := c.one(`SELECT (properties::jsonb->'custom_field_changes'->0->'old'->>'label') || ' | ' || (properties::jsonb->'custom_field_changes'->0->'new'->>'label')
		FROM activity_log WHERE subject_id = $1 ORDER BY id DESC LIMIT 1`, id)
	if line != "Cliente, 2026 | Cliente, 2026, nuova" {
		t.Errorf("the line: %s", line)
	}
}

// Nothing of another workspace is changed, deleted or linked to.
func TestAnotherWorkspacesRecordsAreNotThere(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	const other = "01zzzzzzzzzzzzzzzzzzzzzzz1"
	c.run(`INSERT INTO workspaces SELECT (jsonb_populate_record(w, '{"id":"` + other + `","slug":"altro"}')).* FROM workspaces w`)
	theirs := map[string]string{}
	for table, made := range map[string][2]string{
		"companies": {"create-company-tool", `{"name":"Loro azienda"}`},
		"tasks":     {"create-task-tool", `{"title":"Loro compito"}`},
		"notes":     {"create-note-tool", `{"title":"Loro nota"}`},
	} {
		theirs[table] = c.made(made[0], made[1])
		c.run("UPDATE "+table+" SET workspace_id = $1 WHERE id = $2", other, theirs[table])
	}
	company, task, note := theirs["companies"], theirs["tasks"], theirs["notes"]
	person := c.made("create-people-tool", `{"name":"Nostra persona"}`)
	ourCompany := c.made("create-company-tool", `{"name":"Nostra azienda"}`)
	ourTask := c.made("create-task-tool", `{"title":"Nostro compito"}`)
	ourNote := c.made("create-note-tool", `{"title":"Nostra nota"}`)

	for _, test := range []struct{ tool, arguments, want string }{
		{"update-company-tool", `{"id":"` + company + `","name":"Presa"}`, "Azienda non trovata"},
		{"delete-company-tool", `{"id":"` + company + `"}`, "Azienda non trovata"},
		{"update-task-tool", `{"id":"` + task + `","title":"Preso"}`, "Attività non trovata"},
		{"delete-task-tool", `{"id":"` + task + `"}`, "Attività non trovata"},
		{"attach-task-to-entities-tool", `{"id":"` + task + `","people_ids":["` + person + `"]}`, "Attività non trovata"},
		{"detach-task-from-entities-tool", `{"id":"` + task + `","people_ids":["` + person + `"]}`, "Attività non trovata"},
		{"update-note-tool", `{"id":"` + note + `","title":"Presa"}`, "Nota non trovata"},
		{"delete-note-tool", `{"id":"` + note + `"}`, "Nota non trovata"},
		{"attach-note-to-entities-tool", `{"id":"` + note + `","people_ids":["` + person + `"]}`, "Nota non trovata"},
		{"detach-note-from-entities-tool", `{"id":"` + note + `","people_ids":["` + person + `"]}`, "Nota non trovata"},
		{"update-people-tool", `{"id":"` + person + `","company_id":"` + company + `"}`, "Azienda: non esiste"},
		{"create-people-tool", `{"name":"Altra","company_id":"` + company + `"}`, "Azienda: non esiste"},
		{"update-note-tool", `{"id":"` + ourNote + `","company_ids":["` + ourCompany + `","` + company + `"]}`, "Aziende: non esiste"},
		{"attach-task-to-entities-tool", `{"id":"` + ourTask + `","company_ids":["` + company + `"]}`, "Aziende: non esiste"},
		{"detach-task-from-entities-tool", `{"id":"` + ourTask + `","company_ids":["` + company + `"]}`, "Aziende: non esiste"},
	} {
		c.refused(test.tool, test.arguments, test.want)
	}
}

// Clearing the company's owner with an empty text, which Relaticle failed on, says who it was.
func TestAnOwnerClearedByAnEmptyText(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	owner := c.one("SELECT id FROM users WHERE name = 'Elena Prova'")
	id := c.made("create-company-tool", `{"name":"Con responsabile","account_owner_id":"`+owner+`"}`) //nolint:misspell // Italian.
	attributes, _ := shownFields(t, c.ok("update-company-tool", `{"id":"`+id+`","account_owner_id":""}`))
	if held, there := attributes["account_owner_id"]; !there || held != nil {
		t.Errorf("the answer's owner: %v", held)
	}
	line := c.one(`SELECT concat_ws(' ', x->>'code', x->>'label', x->'old'->>'label', x->'new'->>'label', coalesce(x->'new'->>'value', 'nobody'))
		FROM (SELECT properties::jsonb->'custom_field_changes'->0 AS x FROM activity_log WHERE subject_id = $1 ORDER BY id DESC LIMIT 1) l`, id)
	if want := strings.Join([]string{"account_owner", "Responsabile", "Elena Prova", "—", "nobody"}, " "); line != want { //nolint:misspell // Italian.
		t.Errorf("the line: %q, want %q", line, want)
	}
}

// Only the lines of links removed together change places: every other row stays where it is.
func TestOnlyRemovedLinesChangePlaces(t *testing.T) {
	t.Parallel()
	line := func(id, code, label string, added bool) any {
		var now any
		if added {
			now = label
		}
		return map[string]any{"table": "activity_log", "id": id, "after": map[string]any{"properties": map[string]any{
			"custom_field_changes": []any{map[string]any{"code": code, "type": "relation", "label": label, "new": map[string]any{"value": now}}},
		}}}
	}
	rows := []any{
		line("1", "people", "b", false), line("2", "people", "a", false),
		line("3", "people", "z", true), line("4", "people", "c", true),
		line("5", "companies", "d", false), line("6", "assignees", "a", false),
	}
	side := &answer{Rows: slices.Clone(rows)}
	removedLinksInAnyOrder(side, &answer{})
	var order []string
	for _, row := range side.Rows {
		written, _ := json.Marshal(row)
		var read struct {
			ID    string `json:"id"`
			After struct {
				Properties struct {
					Changes []struct{ Label string } `json:"custom_field_changes"`
				}
			}
		}
		if err := json.Unmarshal(written, &read); err != nil {
			t.Fatal(err)
		}
		order = append(order, read.After.Properties.Changes[0].Label+read.ID)
	}
	if want := []string{"a", "b", "z3", "c4", "d5", "a6"}; !slices.Equal(order, want) {
		t.Errorf("order %q, want %q", order, want)
	}
}
