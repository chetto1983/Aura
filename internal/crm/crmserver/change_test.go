//go:build db_integration

package crmserver_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// changing is a service on the recorded rows and its database, called as an administrator.
type changing struct {
	*service
	t      *testing.T
	pool   *pgxpool.Pool
	person string
}

func newChanging(t *testing.T) changing {
	t.Helper()
	recording := crmtest.ReadRecording(t)
	pool := crmtest.Open(t, crmtest.RecordedDatabase(t))
	return changing{serve(t, crm.New(pool, crm.Options{}), recording), t, pool, recording.People[0].Email}
}

// one reads a single text.
func (c changing) one(sql string, args ...any) string {
	c.t.Helper()
	var text string
	if err := c.pool.QueryRow(c.t.Context(), sql, args...).Scan(&text); err != nil {
		c.t.Fatalf("%s: %v", sql, err)
	}
	return text
}

func (c changing) run(sql string, args ...any) {
	c.t.Helper()
	if _, err := c.pool.Exec(c.t.Context(), sql, args...); err != nil {
		c.t.Fatalf("%s: %v", sql, err)
	}
}

// made creates a record and answers its id.
func (c changing) made(tool, arguments string) string {
	c.t.Helper()
	said := c.ok(tool, arguments)
	var answered struct {
		Data struct{ ID string } `json:"data"`
	}
	if json.Unmarshal([]byte(said), &answered) != nil || answered.Data.ID == "" {
		c.t.Fatalf("%s %s: %s", tool, arguments, said)
	}
	return answered.Data.ID
}

// ok makes a call that must be taken.
func (c changing) ok(tool, arguments string) string {
	c.t.Helper()
	refused, said := c.call(c.t, c.person, tool, arguments)
	if refused {
		c.t.Fatalf("%s %s is refused: %s", tool, arguments, said)
	}
	return said
}

// refused makes a call that must be refused with these words and leave every table as it was.
func (c changing) refused(tool, arguments, words string) {
	c.t.Helper()
	before := crmtest.Rows(c.t, c.pool)
	refused, said := c.call(c.t, c.person, tool, arguments)
	if !refused || !strings.Contains(said, words) {
		c.t.Errorf("%s %s: refused %t, %q, want %q", tool, arguments, refused, said, words)
	}
	c.untouched(before, tool+" "+arguments+" is refused")
}

func (c changing) untouched(before map[string]string, after string) {
	c.t.Helper()
	for table, sum := range crmtest.Rows(c.t, c.pool) {
		if before[table] != sum {
			c.t.Errorf("%.300s and changes %s", after, table)
		}
	}
}

// history counts the lines of a record.
func (c changing) history(id string) string {
	c.t.Helper()
	return c.one("SELECT count(*)::text FROM activity_log WHERE subject_id = $1", id)
}

// value is what a custom field of a record holds, as text.
func (c changing) value(id, code, column string) string {
	c.t.Helper()
	return c.one("SELECT coalesce(v."+column+"::text, '') FROM custom_field_values v JOIN custom_fields f ON f.id = v.custom_field_id WHERE v.entity_id = $1 AND f.code = $2", id, code)
}

// together runs the calls at once and waits for all of them.
func together(calls ...func()) {
	var group sync.WaitGroup
	start := make(chan struct{})
	for _, call := range calls {
		group.Go(func() {
			<-start
			call()
		})
	}
	close(start)
	group.Wait()
}

// Two people change two fields of one record at once: both stay, and each line of the history shows the
// value before it.
func TestTwoEditsOfOneRecord(t *testing.T) {
	c := newChanging(t)
	id := c.made("create-company-tool", `{"name":"Due mani","custom_fields":{"settore":"s0","dipendenti":0}}`)
	for round := 1; round <= 20; round++ {
		together(
			func() {
				c.ok("update-company-tool", fmt.Sprintf(`{"id":"%s","custom_fields":{"settore":"s%d"}}`, id, round))
			},
			func() {
				c.ok("update-company-tool", fmt.Sprintf(`{"id":"%s","custom_fields":{"dipendenti":%d}}`, id, round))
			},
		)
		if sector, people := c.value(id, "settore", "text_value"), c.value(id, "dipendenti", "integer_value"); sector != fmt.Sprintf("s%d", round) || people != fmt.Sprint(round) {
			t.Fatalf("round %d leaves %s and %s", round, sector, people)
		}
	}
	for code, prefix := range map[string]string{"settore": "s", "dipendenti": ""} {
		followed := c.one(`SELECT string_agg((properties::jsonb->'custom_field_changes'->0->'old'->>'value') || '>' ||
			(properties::jsonb->'custom_field_changes'->0->'new'->>'value'), ' ' ORDER BY id) FROM activity_log
			WHERE subject_id = $1 AND event = 'custom_field_changes' AND properties::jsonb->'custom_field_changes'->0->>'code' = $2
			AND properties::jsonb->'custom_field_changes'->0->'old'->>'value' IS NOT NULL`, id, code)
		var want []string
		for round := 1; round <= 20; round++ {
			want = append(want, fmt.Sprintf("%s%d>%s%d", prefix, round-1, prefix, round))
		}
		if followed != strings.Join(want, " ") {
			t.Errorf("%s: %s", code, followed)
		}
	}
}

// A save sent again, as after a lost connection, leaves the same record and no second line.
func TestSameWriteTwice(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	company := c.made("create-company-tool", `{"name":"Una volta"}`)
	person := c.made("create-people-tool", `{"name":"Uno Solo"}`)
	note := c.made("create-note-tool", `{"title":"Una nota"}`)
	task := c.made("create-task-tool", `{"title":"Un compito"}`)
	colleague := c.one("SELECT id FROM users WHERE name = 'Elena Prova'")
	for _, call := range []struct{ tool, arguments, id string }{
		{"update-company-tool", `{"id":"` + company + `","name":"Due volte","custom_fields":{"settore":"x","dipendenti":43.0,"dimensione":"Grande","certificazioni":["ISO 9001"],"etichette":["mai vista"],"domains":["una-volta.example"]}}`, company},
		{"update-people-tool", `{"id":"` + person + `","company_id":"` + company + `","custom_fields":{"emails":["uno@solo.example"],"phone_number":["+39 02 7654321"]}}`, person},
		{"attach-note-to-entities-tool", `{"id":"` + note + `","company_ids":["` + company + `"],"people_ids":["` + person + `"]}`, note},
		{"detach-note-from-entities-tool", `{"id":"` + note + `","people_ids":["` + person + `"]}`, note},
		{"attach-task-to-entities-tool", `{"id":"` + task + `","assignee_ids":["` + colleague + `"]}`, task},
		{"detach-task-from-entities-tool", `{"id":"` + task + `","assignee_ids":["` + colleague + `"]}`, task},
		{"update-note-tool", `{"id":"` + note + `","company_ids":[],"custom_fields":{"body":"Riga **una**"}}`, note},
	} {
		c.ok(call.tool, call.arguments)
		lines, rows := c.history(call.id), crmtest.Rows(t, c.pool)
		c.ok(call.tool, call.arguments)
		if after := c.history(call.id); after != lines {
			t.Errorf("%s twice: %s lines, then %s", call.tool, lines, after)
		}
		c.untouched(rows, call.tool+" is sent again")
	}
	c.ok("delete-note-tool", `{"id":"`+note+`"}`)
	c.refused("delete-note-tool", `{"id":"`+note+`"}`, "Nota non trovata o cancellata.")
}

// Nothing is saved on a record that is deleted, and a delete that meets an update at the same moment wins or
// waits: no line comes after the one of the delete.
func TestDeletedRecordRefusesWrites(t *testing.T) {
	c := newChanging(t)
	company := c.made("create-company-tool", `{"name":"Va via"}`)
	person := c.made("create-people-tool", `{"name":"Resta","company_id":"`+company+`"}`)
	note := c.made("create-note-tool", `{"title":"Di chi va via","company_ids":["`+company+`"]}`)
	task := c.made("create-task-tool", `{"title":"Va via anche lui"}`)
	c.ok("delete-company-tool", `{"id":"`+company+`"}`)
	c.ok("delete-task-tool", `{"id":"`+task+`"}`)
	c.refused("update-company-tool", `{"id":"`+company+`","name":"Torna"}`, "Azienda non trovata o cancellata.")
	c.refused("delete-company-tool", `{"id":"`+company+`"}`, "Azienda non trovata o cancellata.")
	c.refused("attach-task-to-entities-tool", `{"id":"`+task+`","people_ids":["`+person+`"]}`, "Attività non trovata o cancellata.")
	c.refused("detach-task-from-entities-tool", `{"id":"`+task+`","people_ids":["`+person+`"]}`, "Attività non trovata o cancellata.")
	c.refused("update-people-tool", `{"id":"`+person+`","company_id":"`+company+`"}`, "Azienda: non esiste o è stato cancellato.") //nolint:misspell // Italian.
	// What pointed to it stays.
	if got := c.one("SELECT (SELECT company_id FROM people WHERE id = $1) || ' ' || (SELECT count(*) FROM noteables WHERE note_id = $2)", person, note); got != company+" 1" {
		t.Errorf("after the delete: %s", got)
	}
	c.ok("update-people-tool", `{"id":"`+person+`","name":"Resta Ancora"}`)

	for round := range 20 {
		id := c.made("create-company-tool", fmt.Sprintf(`{"name":"Gara %d"}`, round))
		var deleted, updated string
		together(
			func() { _, deleted = c.call(t, c.person, "delete-company-tool", `{"id":"`+id+`"}`) },
			func() {
				_, updated = c.call(t, c.person, "update-company-tool", `{"id":"`+id+`","name":"Cambiata","custom_fields":{"settore":"tardi"}}`)
			},
		)
		if last := c.one("SELECT event FROM activity_log WHERE subject_id = $1 ORDER BY id DESC LIMIT 1", id); last != "deleted" {
			t.Fatalf("round %d: the last line is %s; delete %s, update %s", round, last, deleted, updated)
		}
		name := c.one("SELECT name FROM companies WHERE id = $1 AND deleted_at IS NOT NULL", id)
		if !strings.Contains(deleted, name) || (name == "Cambiata") == strings.Contains(updated, "non trovata") {
			t.Errorf("round %d: named %s; delete %s, update %.200s", round, name, deleted, updated)
		}
	}
}

// Whatever is sent in the place of a value, a change answers with a record or with a refusal in Italian,
// and a refusal leaves every table as it was.
func TestChangesTakeAnyShape(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	ids := map[string]string{
		"company": c.made("create-company-tool", `{"name":"Forma"}`), "people": c.made("create-people-tool", `{"name":"Forma"}`),
		"opportunity": c.made("create-opportunity-tool", `{"name":"Forma"}`),
		"task":        c.made("create-task-tool", `{"title":"Forma"}`), "note": c.made("create-note-tool", `{"title":"Forma"}`),
	}
	shapes := []string{
		`null`, `true`, `0`, `1.5`, `1e400`, `""`, `" "`, `"x"`, `"\u0000"`, `"\ud800"`, `"01zzzzzzzzzzzzzzzzzzzzzzzz"`,
		`[]`, `[null]`, `[""]`, `[1]`, `["x"]`, `["\u0000"]`, `["01zzzzzzzzzzzzzzzzzzzzzzzz"]`, `[[]]`, `{}`, `{"a":{"b":[]}}`,
		`"` + strings.Repeat("a", 100_000) + `"`,
	}
	before := crmtest.Rows(t, c.pool)
	try := func(tool, arguments string) {
		t.Helper()
		refused, said := c.call(t, c.person, tool, arguments)
		if said == saveFailureText || said == failureText {
			t.Errorf("%s %.200s: %.300s", tool, arguments, said)
		}
		if refused {
			c.untouched(before, tool+" "+arguments+" is refused")
		} else {
			before = crmtest.Rows(t, c.pool)
		}
	}
	for _, entity := range crm.Entities() {
		id, update := ids[entity.Type], strings.Replace(entity.Create, "create-", "update-", 1)
		tools := []string{update}
		if entity.Type == "task" || entity.Type == "note" {
			tools = append(tools, "attach-"+entity.Type+"-to-entities-tool", "detach-"+entity.Type+"-from-entities-tool")
		}
		for _, shape := range shapes {
			try(strings.Replace(entity.Create, "create-", "delete-", 1), `{"id":`+shape+`}`)
			for _, tool := range tools {
				try(tool, `{"id":`+shape+`}`)
				for _, argument := range entity.Accepted() {
					if tool != update && !strings.HasSuffix(argument, "_ids") {
						continue
					}
					try(tool, `{"id":"`+id+`","`+argument+`":`+shape+`}`)
				}
			}
		}
		codes := strings.FieldsSeq(c.one("SELECT string_agg(code, ' ') FROM custom_fields WHERE entity_type = $1 AND active", entity.Type))
		for code := range codes {
			for _, shape := range shapes {
				try(update, fmt.Sprintf(`{"id":"%s","custom_fields":{"%s":%s}}`, id, code, shape))
			}
		}
	}
}

func TestChangesRefuseWhatTheyCannotTake(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	company, note := c.made("create-company-tool", `{"name":"Rifiuti"}`), c.made("create-note-tool", `{"title":"Legami"}`)
	for _, test := range []struct{ tool, arguments, want string }{
		{"update-company-tool", `{"name":"x"}`, "Il campo id è obbligatorio."},
		{"update-company-tool", `{"id":"` + company + `","title":"x"}`, "title non è accettato qui. Accettati: account_owner_id, custom_fields, id, name."},
		{"update-company-tool", `{"id":"` + company + `","name":" "}`, "Nome: è obbligatorio."},
		{"delete-company-tool", `{"id":"` + company + `","force":true}`, "force non è accettato qui"},
		{"attach-note-to-entities-tool", `{"id":"` + note + `"}`, "company_ids, people_ids, opportunity_ids"},
		{"attach-note-to-entities-tool", `{"id":"` + note + `","assignee_ids":[]}`, "assignee_ids non è accettato qui"},
		{"attach-note-to-entities-tool", `{"id":"` + note + `","company_ids":null}`, "Aziende: serve un elenco di id"},
		{"detach-note-from-entities-tool", `{"id":"` + note + `","people_ids":["01zzzzzzzzzzzzzzzzzzzzzzzz"]}`, "Persone: non esiste"},
	} {
		c.refused(test.tool, test.arguments, test.want)
	}
}

// Emails are one record's without letter case; a pair that was there before is left alone by an update
// that does not touch it, and a mark of unique means nothing for a yes and for formatted text.
func TestUniqueValuesOnUpdate(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	first := c.made("create-people-tool", `{"name":"Prima","custom_fields":{"emails":["doppia@pari.example"]}}`)
	second := c.made("create-people-tool", `{"name":"Seconda","custom_fields":{"emails":["altra@pari.example"]}}`)
	c.refused("update-people-tool", `{"id":"`+second+`","custom_fields":{"emails":["altra@pari.example","DOPPIA@pari.example"]}}`, "è già di Prima.")
	// Its own address in other letters is no one else's.
	c.ok("update-people-tool", `{"id":"`+first+`","custom_fields":{"emails":["Doppia@Pari.example"]}}`)
	c.run(`UPDATE custom_field_values SET json_value = '["doppia@pari.example"]' WHERE entity_id = $1 AND json_value::text LIKE '%altra%'`, second)
	for _, id := range []string{first, second} {
		c.ok("update-people-tool", `{"id":"`+id+`","custom_fields":{"job_title":"Capo"}}`)
	}
	// Sent again as it is, the address is not touched.
	c.ok("update-people-tool", `{"id":"`+second+`","custom_fields":{"emails":["doppia@pari.example"],"job_title":"Capo due"}}`)
	c.ok("update-people-tool", `{"id":"`+second+`","custom_fields":{"emails":["doppia@pari.example","nuova@pari.example"]}}`)

	c.run(`UPDATE custom_fields SET settings = (settings::jsonb || '{"unique_per_entity_type":true}')::json
		WHERE entity_type = 'company' AND code IN ('icp', 'fornitore', 'profilo', 'indirizzo')`)
	one := c.made("create-company-tool", `{"name":"Sì uno","custom_fields":{"icp":true,"fornitore":false,"profilo":"Testo","indirizzo":"Via Sola 1"}}`)
	two := c.made("create-company-tool", `{"name":"Sì due","custom_fields":{"icp":true,"fornitore":false,"profilo":"Testo"}}`)
	c.ok("update-company-tool", `{"id":"`+one+`","custom_fields":{"icp":false,"profilo":"Altro"}}`)
	c.ok("update-company-tool", `{"id":"`+two+`","custom_fields":{"icp":false,"profilo":"Altro"}}`)
	c.refused("update-company-tool", `{"id":"`+two+`","custom_fields":{"indirizzo":" via sola 1 "}}`, "Indirizzo: via sola 1 è già di Sì uno.")
}

// A list that is already longer than its limit may be saved again, as long as it does not grow.
func TestALongListMaySaveAgain(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	id := c.made("create-people-tool", `{"name":"Molti","custom_fields":{"emails":["a1@molti.example"]}}`)
	c.run(`UPDATE custom_field_values SET json_value = (SELECT json_agg('a' || n || '@molti.example') FROM generate_series(1, 7) n)
		WHERE entity_id = $1 AND json_value::text LIKE '%molti%'`, id)
	list := func(from, to int) string {
		var addresses []string
		for n := from; n <= to; n++ {
			addresses = append(addresses, fmt.Sprintf(`"a%d@molti.example"`, n))
		}
		return `{"id":"` + id + `","custom_fields":{"emails":[` + strings.Join(addresses, ",") + `]}}`
	}
	c.ok("update-people-tool", list(1, 7))
	c.ok("update-people-tool", list(2, 8))
	c.refused("update-people-tool", list(1, 9), "Email: prende al massimo 7 valori, non 9.")
	c.ok("update-people-tool", list(1, 6))
	c.refused("update-people-tool", list(1, 7), "Email: prende al massimo 6 valori, non 7.")
	c.ok("update-people-tool", list(1, 5))
	c.refused("update-people-tool", list(1, 6), "Email: prende al massimo 5 valori, non 6.")
}

// A link to a record that is deleted can be taken away; one that is not there cannot be named.
func TestALinkToADeletedRecordCanBeRemoved(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	gone := c.made("create-company-tool", `{"name":"Cancellanda"}`)
	note := c.made("create-note-tool", `{"title":"Legata","company_ids":["`+gone+`"]}`)
	other := c.made("create-note-tool", `{"title":"Slegata"}`)
	c.ok("delete-company-tool", `{"id":"`+gone+`"}`)
	c.refused("detach-note-from-entities-tool", `{"id":"`+other+`","company_ids":["`+gone+`"]}`, "Aziende: non esiste")
	c.refused("attach-note-to-entities-tool", `{"id":"`+other+`","company_ids":["`+gone+`"]}`, "Aziende: non esiste")
	c.ok("detach-note-from-entities-tool", `{"id":"`+note+`","company_ids":["`+gone+`"]}`)
	said := c.one(`SELECT (SELECT count(*) FROM noteables WHERE note_id = $1) || ' ' ||
		(SELECT properties::jsonb->'custom_field_changes'->0->'old'->>'label' FROM activity_log WHERE subject_id = $1 ORDER BY id DESC LIMIT 1)`, note)
	if said != "0 Cancellanda" {
		t.Errorf("after the detach: %s", said)
	}
}

// Links removed at once are written in the order of the names of what was linked.
func TestRemovedLinksAreWrittenByName(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	var ids []string
	for _, name := range []string{"Zeta", "Alfa", "Mu"} {
		ids = append(ids, `"`+c.made("create-company-tool", `{"name":"`+name+`"}`)+`"`)
	}
	all := strings.Join(ids, ",")
	note := c.made("create-note-tool", `{"title":"Ordine","company_ids":[`+all+`]}`)
	removed := func(tool, arguments string) {
		t.Helper()
		c.run("DELETE FROM activity_log WHERE subject_id = $1", note)
		c.ok(tool, arguments)
		if got := c.one(`SELECT string_agg(properties::jsonb->'custom_field_changes'->0->'old'->>'label', ' ' ORDER BY id) FROM activity_log WHERE subject_id = $1`, note); got != "Alfa Mu Zeta" {
			t.Errorf("%s writes %s", tool, got)
		}
		c.ok("attach-note-to-entities-tool", `{"id":"`+note+`","company_ids":[`+all+`]}`)
	}
	removed("detach-note-from-entities-tool", `{"id":"`+note+`","company_ids":[`+all+`]}`)
	removed("update-note-tool", `{"id":"`+note+`","company_ids":[]}`)
}

// The card that asks a person to approve a delete reads the record's name from the get tool.
func TestGetAnswersTheNameTheDeleteCardShows(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	for _, entity := range crm.Entities() {
		name := entity.Accepted()[0]
		id := c.made(entity.Create, `{"`+name+`":"Da mostrare"}`)
		var shown struct {
			Data struct {
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(c.ok(entity.Get, `{"id":"`+id+`"}`)), &shown); err != nil || shown.Data.Attributes[name] != "Da mostrare" {
			t.Errorf("%s: %v, %v", entity.Get, shown.Data.Attributes, err)
		}
	}
}

// Two records that take one address at the same moment, in other letters: one gets it.
func TestUpdatesOfOneEmailAtOnce(t *testing.T) {
	c := newChanging(t)
	first, second := c.made("create-people-tool", `{"name":"Contesa uno"}`), c.made("create-people-tool", `{"name":"Contesa due"}`)
	for round := range 10 {
		var said [2]string
		var refused [2]bool
		take := func(i int, id, address string) func() {
			return func() {
				refused[i], said[i] = c.call(t, c.person, "update-people-tool", fmt.Sprintf(`{"id":"%s","custom_fields":{"emails":["%s%d@contesa.example"]}}`, id, address, round))
			}
		}
		together(take(0, first, "una"), take(1, second, "UNA"))
		if refused[0] == refused[1] {
			t.Errorf("round %d: %.200s / %.200s", round, said[0], said[1])
		}
	}
}

// A change waits for whoever holds the record, and then reads what they left: the line of the history shows
// their value before ours, and a record they deleted takes nothing more.
func TestAChangeWaitsForTheRecord(t *testing.T) {
	c := newChanging(t)
	while := func(t *testing.T, theirs, tool, arguments string) (bool, string) {
		t.Helper()
		held, err := c.pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = held.Rollback(context.Background()) }()
		if _, err := held.Exec(t.Context(), theirs); err != nil {
			t.Fatalf("%s: %v", theirs, err)
		}
		var refused bool
		var said string
		done := make(chan struct{})
		go func() {
			defer close(done)
			refused, said = c.call(t, c.person, tool, arguments)
		}()
		for c.one("SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") == "0" {
			select {
			case <-done:
				t.Fatalf("%s did not wait: %.200s", tool, said)
			case <-time.After(10 * time.Millisecond):
			}
		}
		if err := held.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		<-done
		return refused, said
	}
	id := c.made("create-company-tool", `{"name":"Tenuta","custom_fields":{"settore":"mia"}}`)
	hold := "SELECT id FROM companies WHERE id = '" + id + "' FOR NO KEY UPDATE;"
	refused, said := while(t, hold+` UPDATE custom_field_values SET text_value = 'loro' WHERE entity_id = '`+id+`' AND text_value = 'mia'`,
		"update-company-tool", `{"id":"`+id+`","custom_fields":{"settore":"nostra"}}`)
	if old := c.one(`SELECT properties::jsonb->'custom_field_changes'->0->'old'->>'value' FROM activity_log
		WHERE subject_id = $1 ORDER BY id DESC LIMIT 1`, id); refused || old != "loro" {
		t.Errorf("the line says %q was there; %.200s", old, said)
	}
	refused, said = while(t, "UPDATE companies SET deleted_at = now() WHERE id = '"+id+"'",
		"update-company-tool", `{"id":"`+id+`","name":"Tardi"}`)
	if !refused || !strings.Contains(said, "non trovata") {
		t.Errorf("after the delete: refused %t, %.200s", refused, said)
	}
}
