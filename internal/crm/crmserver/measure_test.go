//go:build db_integration && crm_measure

package crmserver_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/crm/crmtest"
	"github.com/chetto1983/aura/internal/testenv"
)

// TestMeasureALargeCRM times the calls of a CRM in use on a large one, and says which of their
// statements read a whole table. It asserts nothing but that each call answers: the figures go in
// the verification file. AURA_CRM_MEASURE_DB_URL is a throwaway database of its own, whose name
// holds "measure", as the role that owns it; it is filled once and kept for the next run.
func TestMeasureALargeCRM(t *testing.T) {
	address := testenv.Require(t, "AURA_CRM_MEASURE_DB_URL")
	if parsed, err := url.Parse(address); err != nil || !strings.Contains(parsed.Path, "measure") {
		t.Fatal("AURA_CRM_MEASURE_DB_URL is not a database made to be measured")
	}
	ready, err := crmdb.Ready(t.Context(), address)
	if err != nil {
		t.Fatal(err)
	}
	defer ready.Close()
	fill(t, ready)

	trace := &statements{}
	recording := crmtest.ReadRecording(t)
	ask, _ := asking(t, address, 0, trace, recording)
	company := "mc" + fmt.Sprintf("%024d", 2024)
	calls := []named{
		tool("companies, a page", "list-companies-tool", `{"include":["peopleCount","opportunitiesCount"]}`),
		tool("people, a page", "list-people-tool", `{"include":["company"]}`),
		tool("deals, a page", "list-opportunities-tool", `{"include":["company","contact"]}`),
		tool("deals by amount", "list-opportunities-tool", `{"sort":{"field":"amount","direction":"desc"},"include":["company","contact"]}`),
		tool("companies by name", "list-companies-tool", `{"filter":{"name":{"$contains":"Srl"}},"include":["peopleCount","opportunitiesCount"]}`),
		tool("one company", "get-company-tool", `{"id":"`+company+`","include":["people","opportunities","creator","accountOwner"]}`),
		tool("pipeline", "aggregate-opportunities-tool", `{"group_by":"stage"}`),
		tool("search, a word in the notes", "search", `{"query":"trasmettitore"}`),
		tool("search, a rare word", "search", `{"query":"pressostato"}`),
		tool("search, a name", "search", `{"query":"2024 Srl"}`),
		tool("search, nowhere", "search", `{"query":"zzzz non esiste"}`),
		tool("search, two letters", "search", `{"query":"zq"}`),
		{"stages", question{Call: "GET /api/v1/aura/stages"}},
		tool("summary", "get-crm-summary-tool", `{}`),
		tool("schema of deals", "get-crm-schema-tool", `{"entity_type":"opportunity"}`),
		tool("history of a company", "list-activity-tool", `{"record_type":"company","record_id":"`+company+`"}`),
		tool("history, everybody's", "list-activity-tool", `{}`),
	}
	for _, call := range calls {
		if call.Person == "" {
			call.Person, call.Role = recording.People[0].Email, recording.People[0].Role
		}
		took := make([]time.Duration, 5)
		for i := range took {
			trace.reset()
			start := time.Now()
			answered, err := ask(call.question)
			took[i] = time.Since(start)
			if err != nil || answered.IsError {
				t.Errorf("%s: %v %.300v", call.name, err, answered.Value)
				break
			}
		}
		ran := trace.taken()
		slices.Sort(took)
		t.Logf("MEASURE | %s | %d | %d | %d | %d", call.name,
			took[2].Milliseconds(), took[0].Milliseconds(), took[4].Milliseconds(), len(ran))
		explain(t, ready, call.name, ran)
	}

	for _, connections := range []int{4, 0} {
		crowd(t, address, connections, recording)
	}
}

// named is a question under the name its figures are reported by.
type named struct {
	name string
	question
}

func tool(name, call, arguments string) named {
	return named{name, question{Call: call, Arguments: json.RawMessage(arguments)}}
}

func fill(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var companies int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM companies").Scan(&companies); err != nil {
		t.Fatal(err)
	}
	if companies > 0 {
		return
	}
	start := time.Now()
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SET LOCAL statement_timeout = 0"); err != nil {
			return err
		}
		for _, sql := range largeCRM {
			if _, err := tx.Exec(t.Context(), sql); err != nil {
				return fmt.Errorf("%.120s: %w", sql, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "VACUUM ANALYZE"); err != nil {
		t.Fatal(err)
	}
	t.Logf("filled in %s", time.Since(start).Round(time.Second))
}

// asking is a service of its own, on a pool of at most `connections` (0 is pgx's own number), each
// statement bounded in time as the service's are.
func asking(t *testing.T, address string, connections int, trace pgx.QueryTracer, recording crmtest.Recording) (func(question) (answer, error), int32) {
	t.Helper()
	config, err := pgxpool.ParseConfig(address)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["statement_timeout"] = "10s"
	config.ConnConfig.Tracer = trace
	if connections > 0 {
		config.MaxConns = int32(connections)
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return serve(t, crm.New(pool, crm.Options{BaseURL: recording.BaseURL}), recording).ask, pool.Config().MaxConns
}

// crowd has eight callers search for a text in the notes without a break, and times a ninth
// person's list of companies meanwhile.
func crowd(t *testing.T, address string, connections int, recording crmtest.Recording) {
	t.Helper()
	ask, size := asking(t, address, connections, nil, recording)
	slow := tool("search", "search", `{"query":"trasmettitore"}`)
	slow.Person, slow.Role = recording.People[0].Email, recording.People[0].Role
	list := tool("companies", "list-companies-tool", `{"include":["peopleCount","opportunitiesCount"]}`)
	list.Person, list.Role = recording.People[1].Email, recording.People[1].Role

	timed := func(call named) time.Duration {
		start := time.Now()
		answered, err := ask(call.question)
		if err != nil || answered.IsError {
			t.Errorf("%s with %d connections: %v %.300v", call.name, connections, err, answered.Value)
		}
		return time.Since(start)
	}
	timed(slow)
	timed(list)
	alone := timed(list)

	var stop atomic.Bool
	var callers sync.WaitGroup
	var searches, total atomic.Int64
	for range 8 {
		callers.Go(func() {
			for !stop.Load() {
				total.Add(int64(timed(slow)))
				searches.Add(1)
			}
		})
	}
	time.Sleep(time.Second)
	took := make([]time.Duration, 5)
	for i := range took {
		took[i] = timed(list)
	}
	stop.Store(true)
	callers.Wait()
	slices.Sort(took)
	t.Logf("CROWD | pool of %d connections | companies alone %d ms | with eight searching: median %d, lowest %d, highest %d ms | a search meanwhile %d ms on average over %d",
		size, alone.Milliseconds(), took[2].Milliseconds(), took[0].Milliseconds(), took[4].Milliseconds(),
		time.Duration(total.Load()/max(searches.Load(), 1)).Milliseconds(), searches.Load())
}

type statement struct {
	sql  string
	args []any
}

// statements keeps what was asked of the database.
type statements struct {
	mu  sync.Mutex
	ran []statement
}

func (s *statements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ran = append(s.ran, statement{data.SQL, data.Args})
	return ctx
}

func (*statements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (s *statements) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ran = nil
}

func (s *statements) taken() []statement {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.ran)
}

// explain runs each statement again under EXPLAIN ANALYZE and logs those that read a whole table of
// a thousand rows or more, with the plan.
func explain(t *testing.T, pool *pgxpool.Pool, name string, ran []statement) {
	t.Helper()
	for i, one := range ran {
		head := strings.ToUpper(strings.TrimSpace(one.sql))
		if strings.HasPrefix(head, "--") {
			head = strings.ToUpper(strings.TrimSpace(one.sql[strings.Index(one.sql, "\n")+1:]))
		}
		if !strings.HasPrefix(head, "SELECT") && !strings.HasPrefix(head, "WITH") {
			continue
		}
		rows, err := pool.Query(t.Context(), "EXPLAIN (ANALYZE, COSTS OFF) "+one.sql, one.args...)
		if err != nil {
			t.Logf("PLAN | %s | statement %d cannot be explained: %v", name, i, err)
			continue
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Logf("PLAN | %s | statement %d: %v", name, i, err)
			continue
		}
		var whole []string
		for _, line := range lines {
			if strings.Contains(line, "Seq Scan on ") && !smallTable(line) {
				whole = append(whole, strings.TrimLeft(line, " ->"))
			}
		}
		if len(whole) > 0 {
			t.Logf("PLAN | %s | statement %d | %s | %s\n%.400s\n%s", name, i, strings.Join(whole, "; "), lines[len(lines)-1],
				strings.Join(strings.Fields(one.sql), " "), strings.Join(lines, "\n"))
		}
	}
}

// smallTable is a table that stays small however many records there are.
func smallTable(line string) bool {
	for _, table := range []string{"custom_fields", "custom_field_options", "workspaces", "workspace_user", "users", "aura_identities"} {
		if strings.Contains(line, "Seq Scan on "+table+" ") {
			return true
		}
	}
	return false
}
