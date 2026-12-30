//go:build db_integration

package crmserver_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// peopleWith counts the live people with an address, letters aside.
func (c changing) peopleWith(address string) string {
	c.t.Helper()
	return c.one(`SELECT count(DISTINCT p.id)::text FROM people p JOIN custom_field_values v ON v.entity_id = p.id
		JOIN custom_fields f ON f.id = v.custom_field_id AND f.code = 'emails', json_array_elements_text(v.json_value) e
		WHERE p.deleted_at IS NULL AND lower(e) = lower($1)`, address)
}

func emails(addresses ...string) string {
	return `"custom_fields":{"emails":["` + strings.Join(addresses, `","`) + `"]}`
}

// Eight rows with one new address at the same moment, in other letters and in their lists or not, make one
// person.
func TestUpsertRace(t *testing.T) {
	c := newChanging(t)
	for round := range 10 {
		address := fmt.Sprintf("Gara%d@importata.example", round)
		statuses := make([]int, 8)
		var calls []func()
		for i := range statuses {
			sent := []string{address, strings.ToUpper(address), " " + strings.ToLower(address) + " "}[i%3]
			rest := `"name":"Gara"`
			if i%2 == 0 {
				// The others say the address only as what they are matched on.
				rest += "," + emails(sent)
			}
			calls = append(calls, func() { statuses[i], _ = c.row("people", sent, rest) })
		}
		together(calls...)
		count := map[int]int{}
		for _, status := range statuses {
			count[status]++
		}
		if count[http.StatusCreated] != 1 || count[http.StatusOK] != 7 {
			t.Errorf("round %d: %v", round, statuses)
		}
		if made := c.peopleWith(address); made != "1" {
			t.Errorf("round %d: %s people", round, made)
		}
	}
	if lines := c.one(`SELECT count(*)::text FROM activity_log l JOIN people p ON p.id = l.subject_id WHERE p.name = 'Gara' AND l.event = 'created'`); lines != "10" {
		t.Errorf("%s people were created in 10 rounds", lines)
	}
}

// W61: two rows that write one person's number with and without its country code make one person, who has the
// one number and is found by either.
func TestUpsertRaceOfOneNumber(t *testing.T) {
	c := newChanging(t)
	for round := range 10 {
		address := fmt.Sprintf("numero%d@importata.example", round)
		number := fmt.Sprintf("32486820%02d", round)
		statuses := make([]int, 2)
		var calls []func()
		for i, written := range []string{number, "+39" + number} {
			rest := `"name":"Numero","custom_fields":{"phone_number":["` + written + `"]}`
			calls = append(calls, func() { statuses[i], _ = c.row("people", address, rest) })
		}
		together(calls...)
		if statuses[0]+statuses[1] != http.StatusCreated+http.StatusOK {
			t.Errorf("round %d: %v", round, statuses)
		}
		for _, asked := range []string{number, "0039 " + number, "+39" + number} {
			said := c.ok("list-people-tool", `{"filter":{"custom_fields":{"phone_number":{"$has_any":["`+asked+`"]}}}}`)
			if strings.Count(said, address) == 0 {
				t.Errorf("round %d: %s does not find them: %.300s", round, asked, said)
			}
		}
		kept := c.one(`SELECT string_agg(DISTINCT e, ' ') FROM people p JOIN custom_field_values v ON v.entity_id = p.id
			JOIN custom_fields f ON f.id = v.custom_field_id AND f.code = 'phone_number', json_array_elements_text(v.json_value) e
			WHERE p.deleted_at IS NULL AND v.json_value::text LIKE '%' || $1 || '%'`, number)
		if made := c.peopleWith(address); made != "1" || kept != "+39"+number {
			t.Errorf("round %d: %s people, kept %q", round, made, kept)
		}
	}
}

// Aura and an import add one person at the same moment: one record. Whoever comes second is refused if it
// is Aura, and changes the record there is if it is the import.
func TestCreateRacesUpsert(t *testing.T) {
	c := newChanging(t)
	first := map[string]int{}
	for round := range 20 {
		address := fmt.Sprintf("insieme%d@importata.example", round)
		var refused bool
		var said string
		var status int
		together(
			func() {
				refused, said = c.call(t, c.person, "create-people-tool", `{"name":"Di Aura",`+emails(strings.ToUpper(address))+`}`)
			},
			func() { status, _ = c.row("people", address, `"name":"Del file",`+emails(address)) },
		)
		switch {
		case status == http.StatusCreated && refused && strings.Contains(said, "è già di Del file."):
			first["import"]++
		case status == http.StatusOK && !refused:
			first["aura"]++
		default:
			t.Errorf("round %d: the create %.200s, the import %d", round, said, status)
		}
		if made := c.peopleWith(address); made != "1" {
			t.Errorf("round %d: %s people", round, made)
		}
	}
	t.Logf("who came first: %v", first)
}

// Two rows with the same two addresses the other way round, and a third that knows one of them, do not wait
// for each other in a circle and do not make two people.
func TestUpsertsInOppositeOrder(t *testing.T) {
	c := newChanging(t)
	for round := range 20 {
		one, two := fmt.Sprintf("uno%d@incrocio.example", round), fmt.Sprintf("due%d@incrocio.example", round)
		statuses := make([]int, 4)
		said := make([]string, 4)
		together(
			func() { statuses[0], said[0] = c.row("people", one, `"name":"Incrocio",`+emails(one, two)) },
			func() { statuses[1], said[1] = c.row("people", two, `"name":"Incrocio",`+emails(two, one)) },
			func() { statuses[2], said[2] = c.row("people", one, `"name":"Incrocio",`+emails(two, one)) },
			func() { statuses[3], said[3] = c.row("people", two, `"name":"Incrocio",`+emails(one, two)) },
		)
		made := 0
		for i, status := range statuses {
			if status == http.StatusCreated {
				made++
			} else if status != http.StatusOK {
				t.Errorf("round %d, row %d: %d %.200s", round, i, status, said[i])
			}
		}
		if made != 1 || c.peopleWith(one) != "1" || c.peopleWith(two) != "1" {
			t.Errorf("round %d: %v", round, statuses)
		}
	}
}

// A row that brings a person a new address, and a change that brings the same one to the same person or
// writes the old one in other letters, each want the address and the record: they take them in one order.
func TestUpsertAndUpdateNeverWaitInACircle(t *testing.T) {
	c := newChanging(t)
	for round := range 30 {
		own, added := fmt.Sprintf("propria%d@giro.example", round), fmt.Sprintf("nuova%d@giro.example", round)
		id := c.made("create-people-tool", `{"name":"Giro",`+emails(own)+`}`)
		var refused [2]bool
		var said [2]string
		var status int
		var answered string
		change := func(i int, addresses ...string) func() {
			return func() {
				refused[i], said[i] = c.call(t, c.person, "update-people-tool", `{"id":"`+id+`",`+emails(addresses...)+`}`)
			}
		}
		together(
			change(0, added, own), change(1, strings.ToUpper(own)),
			func() { status, answered = c.row("people", own, `"name":"Giro",`+emails(own, added)) },
		)
		if refused[0] || refused[1] || status != http.StatusOK {
			t.Errorf("round %d: %.200s / %.200s / %d %.200s", round, said[0], said[1], status, answered)
		}
		if c.peopleWith(own) != "1" {
			t.Errorf("round %d: %s people with the address", round, c.peopleWith(own))
		}
	}
}

// heldWhile runs their statements in a transaction, then a call that has to wait for it, then commits.
func (c changing) heldWhile(call func(), theirs ...string) {
	c.t.Helper()
	held, err := c.pool.Begin(c.t.Context())
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = held.Rollback(context.Background()) }()
	for _, sql := range theirs {
		if _, err := held.Exec(c.t.Context(), sql); err != nil {
			c.t.Fatalf("%s: %v", sql, err)
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		call()
	}()
	c.waiting(done)
	if err := held.Commit(c.t.Context()); err != nil {
		c.t.Fatal(err)
	}
	<-done
}

// waiting returns when somebody waits for a lock, and fails if done comes first.
func (c changing) waiting(done <-chan struct{}) {
	c.t.Helper()
	for c.one("SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") == "0" {
		select {
		case <-done:
			c.t.Fatal("the call did not wait")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// The person a row was about to change loses the address, or is deleted, while the row waits for them: the
// row makes a person, and touches nothing of the one it had found.
func TestUpsertWhoseRecordGoes(t *testing.T) {
	c := newChanging(t)
	for name, theirs := range map[string]string{
		"address taken away": `UPDATE custom_field_values SET json_value = '["altra@va-via.example"]' WHERE entity_id = '%s' AND json_value::text LIKE '%%@va-via.example%%'`,
		"deleted":            `UPDATE people SET deleted_at = now() WHERE id = '%s'`,
	} {
		t.Run(name, func(t *testing.T) {
			address := strings.ReplaceAll(name, " ", "-") + "@va-via.example"
			id := c.made("create-people-tool", `{"name":"Va via",`+emails(address)+`}`)
			lines := c.history(id)
			var status int
			var said string
			c.heldWhile(func() { status, said = c.row("people", address, `"name":"Arriva",`+emails(address)) },
				"SELECT id FROM people WHERE id = '"+id+"' FOR NO KEY UPDATE", fmt.Sprintf(theirs, id))
			if status != http.StatusCreated || strings.Contains(said, id) || c.peopleWith(address) != "1" {
				t.Errorf("%d %.300s, %s people with the address", status, said, c.peopleWith(address))
			}
			if name, after := c.one("SELECT name FROM people WHERE id = $1", id), c.history(id); name != "Va via" || after != lines {
				t.Errorf("the one it had found is now %s, with %s lines and not %s", name, after, lines)
			}
		})
	}
}

// The same three against real changes and deletes, many times.
func TestUpsertRacesWhatTakesItsRecordAway(t *testing.T) {
	c := newChanging(t)
	for round := range 20 {
		address := fmt.Sprintf("fuga%d@importata.example", round)
		id := c.made("create-people-tool", `{"name":"Fuga",`+emails(address)+`}`)
		tool, arguments := "delete-people-tool", `{"id":"`+id+`"}`
		if round%2 == 0 {
			tool, arguments = "update-people-tool", `{"id":"`+id+`",`+emails("altra."+address)+`}`
		}
		var status int
		var refused bool
		var said, answered string
		together(
			func() { refused, said = c.call(t, c.person, tool, arguments) },
			func() { status, answered = c.row("people", address, `"name":"Fuga",`+emails(address)) },
		)
		// Found before the change, it was changed and then lost the address; after it, there is a new one.
		want := map[int]string{http.StatusOK: "0", http.StatusCreated: "1"}[status]
		if refused || want == "" || c.peopleWith(address) != want {
			t.Errorf("round %d: %.200s, then %d %.200s, %s people", round, said, status, answered, c.peopleWith(address))
		}
	}
}

// Rows of two files that bring one person each something of theirs at the same moment lose neither.
func TestUpsertsOfOnePersonLoseNothing(t *testing.T) {
	c := newChanging(t)
	id := c.made("create-people-tool", `{"name":"Molte righe",`+emails("base@righe.example")+`}`)
	var calls []func()
	for i := range 8 {
		calls = append(calls, func() {
			if status, said := c.row("people", "base@righe.example", `"name":"Molte righe",`+emails("base@righe.example", fmt.Sprintf("r%d@righe.example", i))); status != http.StatusOK {
				t.Errorf("%d %.200s", status, said)
			}
		})
	}
	together(calls...)
	if kept := c.one(`SELECT max(json_array_length(CASE json_typeof(json_value) WHEN 'array' THEN json_value ELSE '[]' END))::text FROM custom_field_values WHERE entity_id = $1`, id); kept != "9" {
		t.Errorf("%s addresses are kept, want 9", kept)
	}
}

// A caller who hangs up while the row waits for its record saves nothing, and leaves nobody waiting.
func TestUpsertWhoseCallerIsGone(t *testing.T) {
	c := newChanging(t)
	id := c.made("create-people-tool", `{"name":"Attesa",`+emails("attesa@importata.example")+`}`)
	held, err := c.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Rollback(context.Background()) }()
	if _, err := held.Exec(t.Context(), "SELECT id FROM people WHERE id = '"+id+"' FOR NO KEY UPDATE"); err != nil {
		t.Fatal(err)
	}
	lines := c.history(id)
	calling, hangUp := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		request, err := http.NewRequestWithContext(calling, http.MethodPost, c.url+"/api/v1/people/upsert",
			strings.NewReader(matched("people", "attesa@importata.example", `"name":"Tardi"`)))
		if err != nil {
			t.Error(err)
			return
		}
		request.Header.Set("Authorization", "Bearer "+c.tokens[c.person])
		request.Header.Set("X-Aura-Identity-Role", "admin")
		if response, err := http.DefaultClient.Do(request); err == nil {
			_ = response.Body.Close()
			t.Errorf("answered %d to somebody gone", response.StatusCode)
		}
	}()
	c.waiting(done)
	hangUp()
	<-done
	for wait := 0; c.one("SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") != "0"; wait++ {
		if wait == 200 {
			t.Fatal("the row still waits, two seconds after its caller went")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := held.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if name := c.one("SELECT name FROM people WHERE id = $1", id); name != "Attesa" || c.history(id) != lines {
		t.Errorf("the person is now %s, with %s lines", name, c.history(id))
	}
	if status, said := c.row("people", "attesa@importata.example", `"name":"Tardi"`); status != http.StatusOK {
		t.Errorf("sent again: %d %.200s", status, said)
	}
}

// A row that waits longer than a statement may is told to come back, which the import does by itself.
func TestUpsertThatWaitsTooLongIsBusy(t *testing.T) {
	c := newChanging(t)
	id := c.made("create-people-tool", `{"name":"Occupata",`+emails("occupata@importata.example")+`}`)
	hurried := crmtest.Open(t, c.pool.Config().ConnString()+"&statement_timeout=1000")
	s := serve(t, crm.New(hurried, crm.Options{}), crmtest.ReadRecording(t))
	held, err := c.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Rollback(context.Background()) }()
	if _, err := held.Exec(t.Context(), "SELECT id FROM people WHERE id = '"+id+"' FOR NO KEY UPDATE"); err != nil {
		t.Fatal(err)
	}
	status, header, said := s.post(t, c.person, "/api/v1/people/upsert", matched("people", "occupata@importata.example", `"name":"Dopo"`))
	if status != http.StatusServiceUnavailable || header.Get("Retry-After") == "" || !strings.Contains(said, `{"message":"Il CRM`) {
		t.Errorf("%d %q %s", status, header.Get("Retry-After"), said)
	}
}
