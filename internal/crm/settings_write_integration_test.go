//go:build db_integration

package crm_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// stageList is the pipeline as it is read, ready to be sent back changed.
type stageList struct {
	options []any
	ids     map[string]string
}

func readStages(t *testing.T, store *crm.Store, caller crm.Caller) stageList {
	t.Helper()
	read, err := store.Stages(t.Context(), caller)
	if err != nil {
		t.Fatal(err)
	}
	list := stageList{ids: map[string]string{}}
	for _, o := range read.Options {
		list.options = append(list.options, map[string]any{"id": o.ID, "was": o.Name, "name": o.Name})
		list.ids[o.Name] = o.ID
	}
	return list
}

// change is the list with one more stage, without the one left out, whose deals go to the destination.
func (l stageList) change(add, remove, to string) crm.OptionsChange {
	options, removed, replacements := []any{}, []any{}, map[string]any{}
	for _, one := range l.options {
		if one.(map[string]any)["was"] != remove {
			options = append(options, one)
		}
	}
	if add != "" {
		options = append(options, map[string]any{"name": add})
	}
	if remove != "" {
		removed = append(removed, l.ids[remove])
		if to != "" {
			replacements[l.ids[remove]] = l.ids[to]
		}
	}
	return crm.ParseOptionsChange(map[string]any{"options": options, "removed": removed, "replacements": replacements})
}

// settled is a Store on the recorded rows with its caller as an administrator.
func settled(t *testing.T) (*crm.Store, crm.Caller, *pgxpool.Pool, *saboteur) {
	t.Helper()
	store, caller, pool, statements := writing(t)
	caller.Role = crm.RoleAdmin
	return store, caller, pool, statements
}

// waiting returns once so many statements of the test's database wait for a lock.
func waiting(t *testing.T, pool *pgxpool.Pool, want int) {
	t.Helper()
	for until := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		var n int
		err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		if n >= want {
			return
		}
		if time.Now().After(until) {
			t.Fatalf("%d statements wait for a lock, not %d", n, want)
		}
	}
}

// holding locks the rows of a query until the function it returns is called.
func holding(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) func() {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
	release := func() { _ = tx.Rollback(context.Background()) }
	t.Cleanup(release)
	return release
}

const stageValue = `SELECT v.string_value FROM custom_field_values v JOIN custom_fields f ON f.id = v.custom_field_id
	WHERE f.code = 'stage' AND v.entity_id = $1`

func TestTwoAdministratorsChangeTheStages(t *testing.T) {
	store, caller, pool, _ := settled(t)
	read := readStages(t, store, caller)
	release := holding(t, pool, "SELECT 1 FROM custom_fields WHERE code = 'stage' FOR UPDATE")
	done := make(chan error, 2)
	for _, name := range []string{"Sopralluogo", "Collaudo"} {
		change := read.change(name, "", "")
		go func() {
			_, err := store.SetStages(t.Context(), caller, byHand, change)
			done <- err
		}()
	}
	waiting(t, pool, 2)
	release()
	first, second := <-done, <-done
	if (first == nil) == (second == nil) {
		t.Fatalf("one is to succeed: %v, %v", first, second)
	}
	refused := first
	if refused == nil {
		refused = second
	}
	if said := refusal(t, refused); !strings.Contains(said, "sono cambiate") {
		t.Errorf("the other is told %q", said)
	}
	after := readStages(t, store, caller)
	if len(after.options) != len(read.options)+1 {
		t.Fatalf("%d stages, from %d", len(after.options), len(read.options))
	}
	for name := range read.ids {
		if after.ids[name] != read.ids[name] {
			t.Errorf("the stage %s is lost", name)
		}
	}
}

func TestMovedDealsKeepTheirHistory(t *testing.T) {
	store, caller, pool, _ := settled(t)
	read := readStages(t, store, caller)
	// The deals on the stage, a deleted one among them.
	stage := read.ids["Qualificazione"]
	var deals []string
	rows, err := pool.Query(t.Context(), "SELECT entity_id FROM custom_field_values WHERE string_value = $1 ORDER BY entity_id", stage)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		deals = append(deals, id)
	}
	if err := rows.Err(); err != nil || len(deals) < 2 {
		t.Fatalf("%d deals on the stage (%v)", len(deals), err)
	}
	exec(t, pool, "UPDATE opportunities SET deleted_at = now() WHERE id = '"+deals[0]+"'")

	if said := refusal(t, second(store.SetStages(t.Context(), caller, byHand, read.change("", "Qualificazione", "")))); !strings.Contains(said, "record") ||
		strings.Contains(said, stage) {
		t.Errorf("without a destination: %q", said)
	}
	if _, err := store.SetStages(t.Context(), caller, byHand, read.change("", "Qualificazione", "Prospezione")); err != nil {
		t.Fatal(err)
	}
	for _, deal := range deals {
		if got := single(t, pool, stageValue, deal); got != read.ids["Prospezione"] {
			t.Errorf("the deal %s is on %s", deal, got)
		}
		history := single(t, pool, `SELECT properties::text FROM activity_log WHERE subject_id = $1 ORDER BY id DESC LIMIT 1`, deal)
		var said struct {
			Changes []struct {
				Old, New struct{ Label string }
			} `json:"custom_field_changes"`
		}
		if err := json.Unmarshal([]byte(history), &said); err != nil || len(said.Changes) != 1 ||
			said.Changes[0].Old.Label != "Qualificazione" || said.Changes[0].New.Label != "Prospezione" {
			t.Errorf("the history of %s: %s", deal, history)
		}
	}
}

// second is the error of a call that answers two things.
func second[T any](_ T, err error) error { return err }

func TestNewFieldIsUsableAtOnce(t *testing.T) {
	store, caller, _, _ := settled(t)
	company := kind(t, "company")
	field, err := store.CreateField(t.Context(), caller, byHand, company, crm.ParseNewField(map[string]any{
		"name": "[aura-misura] Regione", "type": "select", "options": []any{"Nord", "Centro", "Sud"}}))
	if err != nil {
		t.Fatal(err)
	}
	if field.Code != "aura_misura_regione" {
		t.Errorf("code %q", field.Code)
	}
	record, err := store.Create(t.Context(), caller, byHand, company, write(t, company, `{"name":"Conto","custom_fields":{"aura_misura_regione":"Sud"}}`))
	if err != nil {
		t.Fatal(err)
	}
	filter := map[string]any{"custom_fields": map[string]any{"aura_misura_regione": map[string]any{"$eq": "Sud"}}}
	found, err := store.List(t.Context(), caller, company, crm.ListQuery{Filter: filter})
	if err != nil || len(found.Items) != 1 || found.Items[0].ID != record.ID {
		t.Fatalf("filtered: %+v %v", found, err)
	}
	schema, err := store.Schema(t.Context(), caller, company)
	if err != nil {
		t.Fatal(err)
	}
	written, err := json.Marshal(schema)
	if err != nil || !strings.Contains(string(written), "aura_misura_regione") {
		t.Errorf("the schema does not list it: %v", err)
	}
}

// The settings of a new field say one value, and a phone or a link takes five all the same.
func TestANewPhoneOrLinkFieldTakesFive(t *testing.T) {
	store, caller, _, _ := settled(t)
	company := kind(t, "company")
	for kindOf, values := range map[string]string{
		"phone": `["+390276543210","+390276543211","+390276543212","+390276543213","+390276543214"]`,
		"link":  `["a.example","b.example","c.example","d.example","e.example"]`,
	} {
		field, err := store.CreateField(t.Context(), caller, byHand, company,
			crm.ParseNewField(map[string]any{"name": "[aura-misura] " + kindOf, "type": kindOf}))
		if err != nil {
			t.Fatal(err)
		}
		sent := `{"name":"Cinque ` + kindOf + `","custom_fields":{"` + field.Code + `":` + values + `}}`
		if _, err := store.Create(t.Context(), caller, byHand, company, write(t, company, sent)); err != nil {
			t.Errorf("five of %s: %v", kindOf, err)
		}
	}
}

func TestMemberChangesNothing(t *testing.T) {
	store, caller, pool, _ := settled(t)
	read := readStages(t, store, caller)
	company := kind(t, "company")
	id := single(t, pool, "SELECT id FROM custom_fields WHERE entity_type = 'company' AND code = 'zona'")
	before := crmtest.Rows(t, pool)
	caller.Role = crm.RoleMember
	for name, err := range map[string]error{
		"create":  second(store.CreateField(t.Context(), caller, byHand, company, crm.ParseNewField(map[string]any{"name": "Del membro", "type": "text"}))),
		"change":  second(store.ChangeField(t.Context(), caller, byHand, company, id, crm.ParseFieldChange(map[string]any{"active": false}))),
		"delete":  store.DeleteField(t.Context(), caller, byHand, company, id),
		"options": second(store.SetOptions(t.Context(), caller, byHand, company, id, crm.ParseOptionsChange(map[string]any{}))),
		"stages":  second(store.SetStages(t.Context(), caller, byHand, read.change("Del membro", "", ""))),
	} {
		if !errors.Is(err, crm.ErrNotAdmin) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !maps.Equal(crmtest.Rows(t, pool), before) {
		t.Error("a member changed something")
	}
}

// A deal dragged onto a stage while the stage is removed: whichever comes first, neither waits for the other
// in a circle and no deal ends on a stage that is gone.
func TestADragAndTheRemovalOfItsStage(t *testing.T) {
	for _, first := range []string{"the drag", "the removal"} {
		t.Run(first, func(t *testing.T) {
			store, caller, pool, _ := settled(t)
			opportunity := kind(t, "opportunity")
			read := readStages(t, store, caller)
			deal := single(t, pool, `SELECT o.id FROM opportunities o JOIN custom_field_values v ON v.entity_id = o.id
				WHERE o.deleted_at IS NULL AND v.string_value = $1 ORDER BY o.id LIMIT 1`, read.ids["Prospezione"])
			drag := func() error {
				_, err := store.Update(t.Context(), caller, byHand, opportunity, deal, write(t, opportunity, `{"custom_fields":{"stage":"Qualificazione"}}`))
				return err
			}
			removal := func() error {
				return second(store.SetStages(t.Context(), caller, byHand, read.change("", "Qualificazione", "Analisi delle esigenze")))
			}
			one, other, held := drag, removal, deal
			if first == "the removal" {
				one, other = removal, drag
				// A deal the removal moves: it holds the field while it waits for this one.
				held = single(t, pool, "SELECT entity_id FROM custom_field_values WHERE string_value = $1 ORDER BY entity_id LIMIT 1", read.ids["Qualificazione"])
			}
			release := holding(t, pool, "SELECT 1 FROM opportunities WHERE id = $1 FOR UPDATE", held)
			ones, others := make(chan error, 1), make(chan error, 1)
			go func() { ones <- one() }()
			waiting(t, pool, 1)
			go func() { others <- other() }()
			waiting(t, pool, 2)
			release()
			err1, err2 := <-ones, <-others
			want := read.ids["Analisi delle esigenze"]
			switch {
			case err1 != nil:
				t.Fatalf("%s: %v", first, err1)
			case first == "the drag" && err2 != nil:
				t.Fatalf("the removal after the drag: %v", err2)
			case first == "the removal":
				if said := refusal(t, err2); strings.Contains(said, read.ids["Qualificazione"]) {
					t.Errorf("an id is said: %q", said)
				}
				want = read.ids["Prospezione"]
			}
			if got := single(t, pool, stageValue, deal); got != want {
				t.Errorf("the deal is on %s, want %s", got, want)
			}
		})
	}
}

func TestADeletedFieldKeepsNoValueWrittenMeanwhile(t *testing.T) {
	store, caller, pool, _ := settled(t)
	company := kind(t, "company")
	id := single(t, pool, "SELECT id FROM custom_fields WHERE entity_type = 'company' AND code = 'vecchio_codice'")
	record := single(t, pool, "SELECT id FROM companies WHERE deleted_at IS NULL ORDER BY id LIMIT 1")
	exec(t, pool, "UPDATE custom_fields SET active = true WHERE id = '"+id+"'")
	release := holding(t, pool, "SELECT 1 FROM companies WHERE id = $1 FOR UPDATE", record)
	writes, deletes := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := store.Update(t.Context(), caller, byHand, company, record, write(t, company, `{"custom_fields":{"vecchio_codice":"C-9"}}`))
		writes <- err
	}()
	waiting(t, pool, 1)
	exec(t, pool, "UPDATE custom_field_values SET text_value = NULL WHERE custom_field_id = '"+id+"'")
	go func() { deletes <- store.DeleteField(t.Context(), caller, byHand, company, id) }()
	waiting(t, pool, 2)
	release()
	if err := <-writes; err != nil {
		t.Fatal(err)
	}
	// The value written first is seen by the delete, which refuses it.
	if said := refusal(t, <-deletes); !strings.Contains(said, "Nascondi") {
		t.Errorf("the delete is told %q", said)
	}
}

// A write with `custom_fields: {}` writes a row for every field, so it waits for a delete of one.
func TestARecordMadeWithNoValuesHasNoRowOfADeletedField(t *testing.T) {
	store, caller, pool, _ := settled(t)
	company := kind(t, "company")
	id := single(t, pool, "SELECT id FROM custom_fields WHERE entity_type = 'company' AND code = 'vecchio_codice'")
	exec(t, pool, "UPDATE custom_fields SET active = true WHERE id = '"+id+"'")
	exec(t, pool, "UPDATE custom_field_values SET text_value = NULL WHERE custom_field_id = '"+id+"'")
	// The delete holds the field and waits for this row.
	release := holding(t, pool, "SELECT 1 FROM custom_field_values WHERE custom_field_id = $1 FOR UPDATE", id)
	deletes, creates := make(chan error, 1), make(chan error, 1)
	go func() { deletes <- store.DeleteField(t.Context(), caller, byHand, company, id) }()
	waiting(t, pool, 1)
	go func() {
		_, err := store.Create(t.Context(), caller, byHand, company, write(t, company, `{"name":"Senza valori","custom_fields":{}}`))
		creates <- err
	}()
	// Either it waits behind the delete, or it is through already.
	for until := time.Now().Add(10 * time.Second); len(creates) == 0 &&
		single(t, pool, `SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) != "2"; {
		if time.Now().After(until) {
			t.Fatal("the create neither waits nor ends")
		}
		time.Sleep(5 * time.Millisecond)
	}
	release()
	if err := <-deletes; err != nil {
		t.Fatal(err)
	}
	if err := <-creates; err != nil {
		t.Fatal(err)
	}
	if left := single(t, pool, "SELECT count(*)::text FROM custom_field_values WHERE custom_field_id = $1", id); left != "0" {
		t.Errorf("%s rows of the deleted field", left)
	}
}

func TestMovingAThousandDealsCostsTheSameStatements(t *testing.T) {
	store, caller, pool, statements := settled(t)
	cost := func(name string) int64 {
		read := readStages(t, store, caller)
		statements.sent.Store(0)
		if _, err := store.SetStages(t.Context(), caller, byHand, read.change("", name, "Prospezione")); err != nil {
			t.Fatal(err)
		}
		return statements.sent.Load()
	}
	few := cost("Proposta di valore")
	stage := readStages(t, store, caller).ids["Qualificazione"]
	exec(t, pool, `INSERT INTO opportunities (id, workspace_id, creator_id, creation_source, name, created_at, updated_at)
		SELECT '01zzzzzzzzzzzzzzzzzzzz' || lpad(g::text, 4, '0'), w.id, w.user_id, 'web', 'Di massa ' || g, now(), now()
		FROM workspaces w, generate_series(1, 1000) g`)
	exec(t, pool, `INSERT INTO custom_field_values (id, tenant_id, entity_type, entity_id, custom_field_id, string_value)
		SELECT '01yyyyyyyyyyyyyyyyyyyy' || right(o.id, 4), o.workspace_id, 'opportunity', o.id, f.id, '`+stage+`'
		FROM opportunities o, custom_fields f WHERE o.name LIKE 'Di massa %' AND f.code = 'stage'`)
	started := time.Now()
	many := cost("Qualificazione")
	t.Logf("a few deals %d statements, a thousand and more %d, in %s", few, many, time.Since(started).Round(time.Millisecond))
	if few != many {
		t.Errorf("a few deals %d statements, a thousand %d", few, many)
	}
	if left := single(t, pool, "SELECT count(*)::text FROM custom_field_values WHERE string_value = $1", stage); left != "0" {
		t.Errorf("%s deals are left on the removed stage", left)
	}
}

func TestTheStatementsOfTheSettings(t *testing.T) {
	store, caller, _, statements := settled(t)
	company := kind(t, "company")
	read := readStages(t, store, caller)
	counted := map[string]int64{}
	count := func(name string, call func() error) {
		statements.sent.Store(0)
		if err := call(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		counted[name] = statements.sent.Load()
	}
	var field crm.FieldSetting
	count("create", func() error {
		var err error
		field, err = store.CreateField(t.Context(), caller, byHand, company,
			crm.ParseNewField(map[string]any{"name": "Regione", "type": "select", "options": []any{"Nord", "Sud"}}))
		return err
	})
	count("change", func() error {
		return second(store.ChangeField(t.Context(), caller, byHand, company, field.ID, crm.ParseFieldChange(map[string]any{"name": "Area"})))
	})
	count("options", func() error {
		return second(store.SetStages(t.Context(), caller, byHand, read.change("Sopralluogo", "", "")))
	})
	count("delete", func() error { return store.DeleteField(t.Context(), caller, byHand, company, field.ID) })
	// BEGIN and COMMIT counted.
	want := map[string]int64{"create": 8, "change": 8, "options": 10, "delete": 8}
	if !maps.Equal(counted, want) {
		t.Errorf("statements %v, want %v", counted, want)
	}
}
