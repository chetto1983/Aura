//go:build db_integration

package crm_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm"
)

var fromAFile = crm.Origin{Source: "api"}

// What a row of an import costs in statements, whatever number of fields it has.
func TestWhatARowOfAnImportCosts(t *testing.T) {
	t.Parallel()
	store, caller, pool, statements := writing(t)
	people, companies := kind(t, "people"), kind(t, "company")
	employer := single(t, pool, "SELECT id FROM companies WHERE name = 'Acme Nord'")
	cost := func(e crm.Entity, match, text string, created bool) int64 {
		t.Helper()
		statements.sent.Store(0)
		saved, err := store.Upsert(t.Context(), caller, fromAFile, e, match, true, write(t, e, text))
		if err != nil || saved.Created != created {
			t.Fatalf("%s: %v, %v", match, saved, err)
		}
		return statements.sent.Load()
	}
	person := func(name, title string) string {
		return `{"name":"` + name + `","company_id":"` + employer + `","custom_fields":{"emails":["costa@riga.example"],"job_title":"` + title + `","phone_number":["+39 02 7654321"]}}`
	}
	company := func(tag, profile string) string {
		return `{"name":"Costa Srl","custom_fields":{"domains":["riga.example","altra-riga.example"],"etichette":["` + tag + `"],"profilo":"` + profile + `"}}`
	}
	got := map[string]int64{
		"1 a new person":                      cost(people, "costa@riga.example", person("Costa", "Capo"), true),
		"2 the same row":                      cost(people, "costa@riga.example", person("Costa", "Capo"), false),
		"3 another title":                     cost(people, "costa@riga.example", person("Costa", "Vice"), false),
		"4 a new company, tag, text, domains": cost(companies, "riga.example", company("mai usata prima", "Uno"), true),
		"5 the same company":                  cost(companies, "riga.example", company("mai usata prima", "Uno"), false),
	}
	want := map[string]int64{
		"1 a new person": 14, "2 the same row": 14, "3 another title": 17, "4 a new company, tag, text, domains": 16, "5 the same company": 15,
	}
	for row, statements := range want {
		if got[row] != statements {
			t.Errorf("%s: %d statements, want %d", row, got[row], statements)
		}
	}
}

// A row with a large text waits for its turn with nothing held, as every other save does.
func TestLargeRowsWaitWithNothingHeld(t *testing.T) {
	_, caller, plain, _ := writing(t)
	config := plain.Config()
	config.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store, company := crm.New(pool, crm.Options{}), kind(t, "company")
	text, err := json.Marshal(strings.Repeat("Una riga di un profilo lungo.\n\n", 600))
	if err != nil {
		t.Fatal(err)
	}
	release := crm.HoldLargeTexts()
	saved := make(chan error, 6)
	for i := range 6 {
		go func() {
			_, err := store.Upsert(t.Context(), caller, fromAFile, company, fmt.Sprintf("grande%d.example", i%2), true,
				write(t, company, `{"name":"Grande","custom_fields":{"profilo":`+string(text)+`}}`))
			saved <- err
		}()
	}
	time.Sleep(300 * time.Millisecond)
	if done, busy := len(saved), pool.Stat().AcquiredConns(); done != 0 || busy != 0 {
		t.Errorf("%d rows did not wait, and %d connections are held", done, busy)
	}
	release()
	for range 6 {
		if err := <-saved; err != nil {
			t.Error(err)
		}
	}
	if made := single(t, plain, "SELECT count(*)::text FROM companies WHERE name = 'Grande'"); made != "2" {
		t.Errorf("%s companies for two domains", made)
	}
}

// Whoever locks more values than Postgres has room for would stop everybody, and a list without end keeps
// the service busy: both are refused before that.
func TestAWriteBringsSoManyValuesAndNoMore(t *testing.T) {
	store, caller, _, _ := writing(t)
	company, task := kind(t, "company"), kind(t, "task")
	list := func(n int) string {
		var all []string
		for i := range n {
			all = append(all, fmt.Sprintf("valore %d di %d", i, n))
		}
		written, _ := json.Marshal(all)
		return string(written)
	}
	tags := func(n int) crm.Write {
		return write(t, company, `{"name":"Molte etichette","custom_fields":{"etichette":`+list(n)+`}}`)
	}
	made, err := store.Create(t.Context(), caller, byHand, company, tags(200))
	if err != nil {
		t.Fatal(err)
	}
	for name, save := range map[string]func(w crm.Write) error{
		"create": func(w crm.Write) error { _, err := store.Create(t.Context(), caller, byHand, company, w); return err },
		"update": func(w crm.Write) error {
			_, err := store.Update(t.Context(), caller, byHand, company, made.ID, w)
			return err
		},
		"upsert": func(w crm.Write) error {
			_, err := store.Upsert(t.Context(), caller, fromAFile, company, "molte.example", true, w)
			return err
		},
	} {
		for n, want := range map[int]string{201: "al massimo 200", 100_000: "Etichette: sono troppi valori in una volta: al massimo 1000."} {
			began := time.Now()
			err := save(tags(n))
			if _, refused := errors.AsType[*crm.InputError](err); !refused || !strings.Contains(err.Error(), want) || time.Since(began) > 5*time.Second {
				t.Errorf("a %s with %d new tags, after %v: %v", name, n, time.Since(began), err)
			}
		}
		// Those that are options already need no lock.
		if err := save(tags(200)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err = store.Create(t.Context(), caller, byHand, task, write(t, task, `{"title":"Molti legami","company_ids":`+list(200_000)+`}`))
	if err == nil || err.Error() != "Aziende: sono troppi valori in una volta: al massimo 1000." {
		t.Errorf("a task with 200,000 companies: %v", err)
	}
}

// Two hundred rows, sent by four imports at once with half of the people in common, in opposite orders.
func TestImportsAtOnce(t *testing.T) {
	store, caller, pool, _ := writing(t)
	people := kind(t, "people")
	for _, err := range at(4, func(i int) error {
		for row := range 50 {
			n := row
			if i%2 == 1 {
				n = 49 - row
			}
			one, two := fmt.Sprintf("p%d@insieme.example", n), fmt.Sprintf("q%d@insieme.example", n)
			if i >= 2 {
				one, two = two, one
			}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			_, err := store.Upsert(ctx, caller, fromAFile, people, one, true, write(t, people, `{"name":"Insieme","custom_fields":{"emails":["`+one+`","`+two+`"]}}`))
			cancel()
			if err != nil {
				return err
			}
		}
		return nil
	}) {
		if err != nil {
			t.Error(err)
		}
	}
	if made := single(t, pool, "SELECT count(*)::text FROM people WHERE name = 'Insieme'"); made != "50" {
		t.Errorf("%s people, want 50", made)
	}
}
