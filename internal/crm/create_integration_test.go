//go:build db_integration

package crm_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// saboteur breaks the statement at which it is told to, before Postgres sees it: all those before it were
// carried out. One is a query, the copy of some rows, or the begin and the commit.
type saboteur struct {
	counter
	at    int64
	fault func(ctx context.Context, conn *pgx.Conn) context.Context
}

func (s *saboteur) next(ctx context.Context, conn *pgx.Conn) context.Context {
	if n := s.sent.Add(1); n == s.at {
		return s.fault(ctx, conn)
	}
	return ctx
}

func (s *saboteur) TraceQueryStart(ctx context.Context, conn *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return s.next(ctx, conn)
}

func (s *saboteur) TraceCopyFromStart(ctx context.Context, conn *pgx.Conn, _ pgx.TraceCopyFromStartData) context.Context {
	return s.next(ctx, conn)
}

func (*saboteur) TraceCopyFromEnd(context.Context, *pgx.Conn, pgx.TraceCopyFromEndData) {}

// writing is a Store on the recorded rows that saves as Bruno, with a saboteur on its statements.
func writing(t *testing.T) (*crm.Store, crm.Caller, *pgxpool.Pool, *saboteur) {
	t.Helper()
	config, err := pgxpool.ParseConfig(crmtest.RecordedDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	// Apart from the store's pool, whose statements are counted and broken.
	plain, err := pgxpool.NewWithConfig(t.Context(), config.Copy())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(plain.Close)
	broken := &saboteur{}
	config.ConnConfig.Tracer = broken
	config.MaxConns = 16
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	caller := crm.Caller{Role: crm.RoleMember, WorkspaceID: single(t, plain, "SELECT id FROM workspaces"),
		UserID: single(t, plain, "SELECT id FROM users WHERE name = 'Bruno Prova'")}
	return crm.New(pool, crm.Options{BaseURL: "http://crm.test"}), caller, plain, broken
}

func single(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) string {
	t.Helper()
	var text string
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&text); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return text
}

var byHand = crm.Origin{Source: "mcp"}

// write reads the JSON of a write.
func write(t *testing.T, e crm.Entity, text string) crm.Write {
	t.Helper()
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		t.Fatal(err)
	}
	parsed, err := crm.ParseWrite(e, raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

// The two writes that make every statement a create can: a company with a new tag and a value of its own,
// and a task with links of both kinds.
func everyStatement(t *testing.T, pool *pgxpool.Pool) map[string]string {
	t.Helper()
	company, person := single(t, pool, "SELECT id FROM companies WHERE name = 'Acme Nord'"), single(t, pool, "SELECT id FROM users WHERE name = 'Elena Prova'")
	return map[string]string{
		"company": `{"name":"Intera Srl","account_owner_id":"` + person + `","custom_fields":{"icp":true,"domains":["intera-nuova.example"],
			"linkedin":["https://linkedin.example/company/x"],"settore":"Impianti","dipendenti":12,"fatturato":1500.5,"cliente_dal":"2025-03-04",
			"ultima_visita":"2026-11-05T09:30:00+01:00","zona":"Sud","etichette":["mai usata","vip"]}}`,
		"task": `{"title":"Richiamare","company_ids":["` + company + `"],"assignee_ids":["` + person + `"],"custom_fields":{"status":"Da fare"}}`,
	}
}

// A create that stops after any of its statements leaves no row in any table, whether the call was given
// up or the connection was lost.
func TestCreateIsWholeOrNothing(t *testing.T) {
	t.Parallel()
	store, caller, pool, broken := writing(t)
	ways := map[string]func(ctx context.Context, conn *pgx.Conn) context.Context{
		"given up": func(ctx context.Context, _ *pgx.Conn) context.Context {
			ctx, cancel := context.WithCancel(ctx)
			cancel()
			return ctx
		},
		"connection lost": func(ctx context.Context, conn *pgx.Conn) context.Context {
			if _, err := pool.Exec(ctx, "SELECT pg_terminate_backend($1)", conn.PgConn().PID()); err != nil {
				t.Error(err)
			}
			return ctx
		},
	}
	for name, text := range everyStatement(t, pool) {
		for way, how := range ways {
			t.Run(name+" "+way, func(t *testing.T) {
				before := crmtest.Rows(t, pool)
				broken.fault = how
				const most = 40
				for at := int64(1); ; at++ {
					broken.sent.Store(0)
					broken.at = at
					_, err := store.Create(t.Context(), caller, byHand, kind(t, name), write(t, kind(t, name), text))
					if broken.sent.Load() < at {
						if err != nil {
							t.Fatalf("nothing broken: %v", err)
						}
						if want := map[string]int64{"company": 15, "task": 14}[name]; at-1 != want {
							t.Errorf("%d statements, want %d", at-1, want)
						}
						break
					}
					if err == nil || at > most {
						t.Fatalf("broken at statement %d: %v", at, err)
					}
					if _, correctable := errors.AsType[*crm.InputError](err); correctable {
						t.Errorf("broken at statement %d, a person is told %v", at, err)
					}
					if after := crmtest.Rows(t, pool); !maps.Equal(after, before) {
						t.Fatalf("broken at statement %d, rows are left: %v\nbefore %v", at, after, before)
					}
				}
				// What was saved at last is taken away for the next way.
				table := kind(t, name).Table
				id := single(t, pool, "DELETE FROM "+table+" WHERE creator_id = $1 AND id = (SELECT max(id) FROM "+table+") RETURNING id", caller.UserID)
				exec(t, pool, "DELETE FROM custom_field_values WHERE entity_id = '"+id+"'")
				// The new tag too, or the next way would have nothing to make.
				exec(t, pool, "DELETE FROM custom_field_options WHERE name = 'mai usata'")
			})
		}
	}
}

// A create costs the same statements however many fields it fills. One that brings values shares the lock of
// its kind's fields and reads them again, two statements; with new tags, which read them again already, one.
func TestCreateCostsTheSameForOneFieldAndTen(t *testing.T) {
	t.Parallel()
	store, caller, pool, statements := writing(t)
	cost := func(name, text string) int64 {
		statements.sent.Store(0)
		if _, err := store.Create(t.Context(), caller, byHand, kind(t, name), write(t, kind(t, name), text)); err != nil {
			t.Fatal(err)
		}
		return statements.sent.Load()
	}
	ten := `{"name":"Dieci","custom_fields":{"icp":true,"linkedin":["https://linkedin.example/company/x"],"settore":"Impianti","dipendenti":12,
		"fatturato":1500.5,"cliente_dal":"2025-03-04","ultima_visita":"2026-11-05","fornitore":false,"zona":"Sud","colore":"#fff"}}`
	one, more := cost("company", `{"name":"Uno","custom_fields":{"icp":true}}`), cost("company", ten)
	bare, whole := cost("company", `{"name":"Nome"}`), cost("company", everyStatement(t, pool)["company"])
	task := cost("task", everyStatement(t, pool)["task"])
	if one != more || bare != 8 || more != 11 || whole != 15 || task != 14 {
		t.Errorf("a name %d, one field %d, ten %d, every statement %d, a task with links %d", bare, one, more, whole, task)
	}
}

// at runs the calls all together and answers what each got.
func at(calls int, call func(i int) error) []error {
	errs := make([]error, calls)
	start := make(chan struct{})
	var all sync.WaitGroup
	for i := range calls {
		all.Go(func() {
			<-start
			errs[i] = call(i)
		})
	}
	close(start)
	all.Wait()
	return errs
}

// Two people who add the same person at the same moment, in other letters, make one; the other is told who
// has the address.
func TestCreatesOfOneEmailAtOnce(t *testing.T) {
	store, caller, pool, _ := writing(t)
	people := kind(t, "people")
	for round := range 10 {
		errs := at(6, func(i int) error {
			// The values of half of the calls are in the other order, which must not make them wait for each other.
			emails := []string{fmt.Sprintf("Prima%d@x.example", round), fmt.Sprintf("seconda%d@x.example", round)}
			if i%2 == 1 {
				emails = []string{strings.ToUpper(emails[1]), strings.ToLower(emails[0])}
			}
			list, _ := json.Marshal(emails)
			_, err := store.Create(t.Context(), caller, byHand, people, write(t, people, `{"name":"Gara","custom_fields":{"emails":`+string(list)+`}}`))
			return err
		})
		saved := 0
		for _, err := range errs {
			if err == nil {
				saved++
			} else if !strings.Contains(err.Error(), "è già di Gara.") {
				t.Errorf("a call that lost is told %v", err)
			}
		}
		if saved != 1 {
			t.Errorf("round %d: %d people with one address", round, saved)
		}
	}
	if left := single(t, pool, "SELECT count(*)::text FROM people WHERE name = 'Gara'"); left != "10" {
		t.Errorf("%s people after 10 rounds", left)
	}
}

// Two companies that use the same new tag at once share one option, by the name that came first.
func TestCreatesOfOneNewTagAtOnce(t *testing.T) {
	store, caller, pool, _ := writing(t)
	company := kind(t, "company")
	for _, err := range at(8, func(i int) error {
		tag := []string{"Novità", " novità ", "NOVITÀ"}[i%3]
		_, err := store.Create(t.Context(), caller, byHand, company, write(t, company, `{"name":"Etichettata","custom_fields":{"etichette":["`+tag+`"]}}`))
		return err
	}) {
		if err != nil {
			t.Error(err)
		}
	}
	if made := single(t, pool, "SELECT count(*)::text FROM custom_field_options WHERE lower(name) = 'novità'"); made != "1" {
		t.Errorf("%s options for one tag", made)
	}
	if kept := single(t, pool, `SELECT count(DISTINCT v.json_value::text)::text || ' ' || bool_and(v.json_value->>0 = o.name)::text
		FROM companies c JOIN custom_field_values v ON v.entity_id = c.id AND json_array_length(CASE json_typeof(v.json_value) WHEN 'array' THEN v.json_value ELSE '[]' END) > 0
		JOIN custom_field_options o ON lower(o.name) = 'novità' WHERE c.name = 'Etichettata'`); kept != "1 true" {
		t.Errorf("the companies hold %s, want the option's own name in all", kept)
	}
}

// Who made a record and from where is in its row and in its history, which tells the agent from its person.
func TestCreatorAndSource(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := writing(t)
	company := kind(t, "company")
	run := crm.Origin{Source: "mcp", RunID: "turn-1", ActorRole: "worker"}
	for name, origin := range map[string]crm.Origin{"agente": run, "clic": byHand, "importazione": {Source: "api"}} {
		record, err := store.Create(t.Context(), caller, origin, company, write(t, company, `{"name":"`+name+`","custom_fields":{"icp":true}}`))
		if err != nil {
			t.Fatal(err)
		}
		if made := single(t, pool, "SELECT creator_id || ' ' || creation_source FROM companies WHERE id = $1", record.ID); made != caller.UserID+" "+origin.Source {
			t.Errorf("%s: made by %s", name, made)
		}
		history, err := store.Activity(t.Context(), caller, crm.ActivityQuery{RecordType: "company", RecordID: record.ID})
		if err != nil || len(history.Items) != 1 {
			t.Fatalf("%s: %v, %v", name, history, err)
		}
		saved := history.Items[0]
		aura := ""
		if origin.RunID != "" {
			aura = `{"actor":"worker","run":"turn-1"}`
		}
		if saved.Event != "created" || saved.By == nil || *saved.By != "Bruno Prova" || saved.Source == nil || *saved.Source != origin.Source || string(saved.Aura) != aura {
			t.Errorf("%s: the history says %+v, aura %s", name, saved, saved.Aura)
		}
		if i := slices.IndexFunc(saved.Changes, func(c crm.Change) bool { return c.Field == "ICP" }); i < 0 || *saved.Changes[i].New != "Sì" {
			t.Errorf("%s: the history shows %+v", name, saved.Changes)
		}
	}
}

// A field that is wrong takes the whole write down, and all of them are said together.
func TestCreateSaysEverythingWrongAtOnce(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := writing(t)
	before := crmtest.Rows(t, pool)
	company := kind(t, "company")
	_, err := store.Create(t.Context(), caller, byHand, company, write(t, company, `{"name":" ","account_owner_id":"01zzzzzzzzzzzzzzzzzzzzzzzz",
		"custom_fields":{"fax":1,"dipendenti":"tanti","domains":["damico.example"],"zona":"Ovest","etichette":["nuova di prova"]}}`))
	const want = "Nome: è obbligatorio. Responsabile: non è una persona del CRM: gli id sono quelli di who-ami-tool. custom_fields: fax non esiste qui. Campi: " //nolint:misspell // Italian.
	if err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Fatalf("refused with %v", err)
	}
	for _, part := range []string{"Dipendenti: deve", "Zona: \"Ovest\" non è tra le scelte: Nord, Centro, Sud.", "Domini: damico.example è già di D'Amico"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("%q is not in %v", part, err)
		}
	}
	if _, err := store.Create(t.Context(), caller, byHand, company, crm.Write{}); err == nil || err.Error() != "Nome: è obbligatorio." {
		t.Errorf("a write of nothing: %v", err)
	}
	if after := crmtest.Rows(t, pool); !maps.Equal(after, before) {
		t.Error("a refused write left rows")
	}
}
