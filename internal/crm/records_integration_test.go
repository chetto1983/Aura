//go:build db_integration

package crm_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// counter counts the queries a pool sends.
type counter struct{ sent atomic.Int64 }

func (c *counter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.sent.Add(1)
	return ctx
}

func (*counter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// recorded is a Store on the recorded rows, with a caller of their workspace and the count of the
// queries it sends.
func recorded(t *testing.T) (*crm.Store, crm.Caller, *pgxpool.Pool, *counter) {
	t.Helper()
	address := crmtest.RecordedDatabase(t)
	config, err := pgxpool.ParseConfig(address)
	if err != nil {
		t.Fatal(err)
	}
	queries := &counter{}
	config.ConnConfig.Tracer = queries
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var caller crm.Caller
	if err := pool.QueryRow(t.Context(), "SELECT id FROM workspaces WHERE slug = 'aura'").Scan(&caller.WorkspaceID); err != nil {
		t.Fatal(err)
	}
	return crm.New(pool, crm.Options{BaseURL: "http://crm.test"}), caller, pool, queries
}

func kind(t *testing.T, name string) crm.Entity {
	t.Helper()
	entity, ok := crm.EntityOf(name)
	if !ok {
		t.Fatalf("no kind %q", name)
	}
	return entity
}

// everyListInclude is every name a list of each kind accepts.
var everyListInclude = map[string][]string{
	"company": {"creator", "accountOwner", "creatorCount", "accountOwnerCount", "peopleCount", "opportunitiesCount",
		"creatorExists", "accountOwnerExists", "peopleExists", "opportunitiesExists", "tasksCount", "notesCount"},
	"people":      {"creator", "company", "creatorCount", "companyCount", "tasksCount", "notesCount"},
	"opportunity": {"creator", "company", "contact", "companyCount", "contactCount", "tasksCount", "notesCount"},
	"task": {"creator", "creatorCount", "assigneesCount", "companiesCount", "peopleCount", "opportunitiesCount",
		"assigneesExists"},
	"note": {"creator", "creatorCount", "companiesCount", "peopleCount", "opportunitiesCount"},
}

func TestListCostsTheSameForOneAndTwentyFive(t *testing.T) {
	t.Parallel()
	store, caller, _, queries := recorded(t)
	for name, include := range everyListInclude {
		cost := map[int]int64{}
		for _, perPage := range []int{1, 25} {
			before := queries.sent.Load()
			page, err := store.List(t.Context(), caller, kind(t, name), crm.ListQuery{Include: include, PerPage: perPage})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if len(page.Items) == 0 || (perPage == 25 && len(page.Items) < 10) {
				t.Fatalf("%s: %d items, too few to prove anything", name, len(page.Items))
			}
			cost[perPage] = queries.sent.Load() - before
		}
		t.Logf("%s: %d queries for 1 record, %d for 25", name, cost[1], cost[25])
		if cost[1] != cost[25] || cost[25] > 6 {
			t.Errorf("%s: %d queries for 1 record and %d for 25, want the same and at most 6", name, cost[1], cost[25])
		}
	}
}

func TestHiddenFieldAndLostOptionStillRead(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := recorded(t)
	companies, opportunities := kind(t, "company"), kind(t, "opportunity")
	// Every field of the companies hidden but one, and every stage deleted by hand.
	for _, statement := range []string{
		"UPDATE custom_fields SET active = false WHERE entity_type = 'company' AND code <> 'settore'",
		"DELETE FROM custom_field_options o USING custom_fields f WHERE f.id = o.custom_field_id AND f.code = 'stage'",
	} {
		if _, err := pool.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	page, err := store.List(t.Context(), caller, companies, crm.ListQuery{PerPage: 25})
	if err != nil {
		t.Fatal(err)
	}
	shown := map[bool]int{}
	for _, listed := range page.Items {
		alone, err := store.Get(t.Context(), caller, companies, listed.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		for single, record := range map[bool]crm.Record{false: listed, true: alone} {
			fields, _ := record.Attributes["custom_fields"].(map[string]any)
			for code := range fields {
				if code != "settore" {
					t.Fatalf("%s answers the hidden field %s", record.ID, code)
				}
				shown[single]++
			}
		}
	}
	if shown[false] == 0 || shown[true] == 0 {
		t.Fatalf("settore is answered on %d records of the list and %d alone: nothing is proven", shown[false], shown[true])
	}
	for _, sort := range []crm.Sort{{}, {Field: "stage"}} {
		deals, err := store.List(t.Context(), caller, opportunities, crm.ListQuery{Sort: sort, PerPage: 25})
		if err != nil {
			t.Fatal(err)
		}
		lost := 0
		for _, deal := range deals.Items {
			written, err := json.Marshal(deal)
			if err != nil {
				t.Fatal(err)
			}
			var read struct {
				Attributes struct {
					CustomFields struct {
						Stage *struct{ ID, Label string }
					} `json:"custom_fields"`
				}
			}
			if err := json.Unmarshal(written, &read); err != nil {
				t.Fatal(err)
			}
			if stage := read.Attributes.CustomFields.Stage; stage != nil {
				lost++
				if stage.Label != "Opzione eliminata" || stage.ID == "" {
					t.Fatalf("the stage of a deleted option is %q, called %q", stage.ID, stage.Label)
				}
			}
		}
		if lost == 0 || deals.Total != 30 {
			t.Fatalf("%d deals carry a stage, %d in all: the deals on a lost stage are not all there", lost, deals.Total)
		}
	}
}

// A value whose option is gone keeps the id in `id` and no person reads it as a name: of a single
// choice and of one of several. A tag, which is its own name, is left as it is.
func TestAGoneOptionIsNotCalledByItsID(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := recorded(t)
	var company, zone, lights string
	if err := pool.QueryRow(t.Context(), `SELECT c.id, z.id, l.id FROM companies c, custom_field_options z, custom_field_options l
		WHERE c.name = 'Società Àgorà & Figli' AND z.name = 'Centro' AND l.name = 'Luci'`).Scan(&company, &zone, &lights); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "DELETE FROM custom_field_options WHERE id IN ('"+zone+"', '"+lights+"')"); err != nil {
		t.Fatal(err)
	}
	record, err := store.Get(t.Context(), caller, kind(t, "company"), company, nil)
	if err != nil {
		t.Fatal(err)
	}
	written, err := json.Marshal(record.Attributes["custom_fields"])
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"zona":{"id":"` + zone + `","label":"Opzione eliminata"}`,
		`"interessi":[{"id":"` + lights + `","label":"Opzione eliminata"}]`,
		`{"id":"vip","label":"vip"}`,
	} {
		if !strings.Contains(string(written), want) {
			t.Errorf("no %s in %s", want, written)
		}
	}
}

// refusal is the text of the InputError a call must give.
func refusal(t *testing.T, err error) string {
	t.Helper()
	refused, ok := errors.AsType[*crm.InputError](err)
	if !ok {
		t.Fatalf("got %v, want an InputError", err)
	}
	return refused.Text
}

func TestUnknownIncludeAndSortAreRefusedByName(t *testing.T) {
	t.Parallel()
	store, caller, _, _ := recorded(t)
	list := func(name string, query crm.ListQuery) string {
		t.Helper()
		_, err := store.List(t.Context(), caller, kind(t, name), query)
		return refusal(t, err)
	}
	for said, want := range map[string]string{
		list("note", crm.ListQuery{Include: []string{"creator", "email"}}): "Include non ammessi: email. Ammessi: creator, creatorCount, " +
			"creatorExists, companies, companiesCount, companiesExists, people, peopleCount, peopleExists, opportunities, " +
			"opportunitiesCount, opportunitiesExists.",
		list("people", crm.ListQuery{Include: []string{"tasks"}}): "Include non ammessi: tasks. Ammessi: creator, creatorCount, " +
			"creatorExists, company, companyCount, companyExists, tasksCount, notesCount.",
		list("company", crm.ListQuery{Include: []string{"people"}}): "Un elenco non riporta le liste collegate (people): chiedi il singolo " +
			"record, oppure il relativo conteggio.",
		list("task", crm.ListQuery{Sort: crm.Sort{Field: "description"}}): `Non si può ordinare per "description". Campi ammessi: ` +
			"title, created_at, updated_at, status, priority, due_date.",
		list("company", crm.ListQuery{Sort: crm.Sort{Field: "vecchio_codice"}}): `Non si può ordinare per "vecchio_codice". Campi ammessi: ` +
			"name, created_at, updated_at, icp, settore, dipendenti, fatturato, cliente_dal, ultima_visita, fornitore, " +
			"contratto_firmato, zona, pagamento, dimensione.",
		list("company", crm.ListQuery{PerPage: 26}): "La pagina va da 1 a 1000000, con al massimo 25 record per pagina.",
	} {
		if said != want {
			t.Errorf("said %q\nwant %q", said, want)
		}
	}
}

// R10: a choice sorts as people see its options, which are the first made first when they have one
// rank, empty last both ways, equal ones by id.
func TestSortByChoiceFollowsTheOptionsOrder(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := recorded(t)
	if _, err := pool.Exec(t.Context(), `UPDATE custom_field_options SET sort_order = 3 WHERE sort_order IN (4, 5)
		AND custom_field_id = (SELECT id FROM custom_fields WHERE code = 'stage')`); err != nil {
		t.Fatal(err)
	}
	for _, desc := range []bool{false, true} {
		direction := "ASC"
		if desc {
			direction = "DESC"
		}
		rows, err := pool.Query(t.Context(), `SELECT d.id FROM opportunities d
			LEFT JOIN custom_field_values v ON v.entity_id = d.id
			  AND v.custom_field_id = (SELECT id FROM custom_fields WHERE code = 'stage')
			LEFT JOIN custom_field_options o ON o.id = v.string_value
			WHERE d.deleted_at IS NULL
			ORDER BY o.sort_order `+direction+` NULLS LAST, o.id `+direction+`, d.id`)
		if err != nil {
			t.Fatal(err)
		}
		want, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for page := 1; page <= 2; page++ {
			answered, err := store.List(t.Context(), caller, kind(t, "opportunity"),
				crm.ListQuery{Sort: crm.Sort{Field: "stage", Desc: desc}, Page: page, PerPage: 25})
			if err != nil {
				t.Fatal(err)
			}
			for _, deal := range answered.Items {
				got = append(got, deal.ID)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("desc %t: %v\nwant %v", desc, got, want)
		}
	}
}

func TestAnotherWorkspaceAndBadIDsReadNothing(t *testing.T) {
	t.Parallel()
	store, caller, _, queries := recorded(t)
	companies := kind(t, "company")
	page, err := store.List(t.Context(), caller, companies, crm.ListQuery{PerPage: 1})
	if err != nil {
		t.Fatal(err)
	}
	id := page.Items[0].ID
	stranger := caller
	stranger.WorkspaceID = strings.Repeat("0", 26)
	if _, err := store.Get(t.Context(), stranger, companies, id, nil); !errors.Is(err, crm.ErrNotFound) {
		t.Errorf("another workspace reads the record: %v", err)
	}
	others, err := store.List(t.Context(), stranger, companies, crm.ListQuery{})
	if err != nil || others.Total != 0 || len(others.Items) != 0 {
		t.Errorf("another workspace lists %d records of %d: %v", len(others.Items), others.Total, err)
	}
	before := queries.sent.Load()
	for _, bad := range []string{"", "42", id + " ", strings.ToUpper(id), id[:25] + "\x00", id[:24] + "é", "'; DROP TABLE companies;--x"} {
		if _, err := store.Get(t.Context(), caller, companies, bad, nil); !errors.Is(err, crm.ErrNotFound) {
			t.Errorf("%q: %v, want not found", bad, err)
		}
	}
	if sent := queries.sent.Load() - before; sent != 0 {
		t.Errorf("%d queries for ids of another shape", sent)
	}
}

func TestACallAfterTheDatabaseFailsSaysNoMore(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := recorded(t)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := store.List(cancelled, caller, kind(t, "note"), crm.ListQuery{}); err == nil {
		t.Error("a list with no context answered")
	}
	for _, table := range []string{"custom_field_values", "users", "noteables"} {
		if _, err := pool.Exec(t.Context(), "ALTER TABLE "+table+" RENAME TO gone_"+table); err != nil {
			t.Fatal(err)
		}
		_, err := store.List(t.Context(), caller, kind(t, "note"), crm.ListQuery{Include: []string{"creator", "peopleCount"}})
		if _, told := errors.AsType[*crm.InputError](err); err == nil || told {
			t.Errorf("without %s: %v, want a failure that is not the caller's", table, err)
		}
		if _, err := pool.Exec(t.Context(), "ALTER TABLE gone_"+table+" RENAME TO "+table); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCallsAtOnceAnswerTheSame(t *testing.T) {
	store, caller, _, _ := recorded(t)
	everything := []string{"creator", "assignees", "companies", "people", "opportunities", "peopleCount"}
	tasks := kind(t, "task")
	page, err := store.List(t.Context(), caller, tasks, crm.ListQuery{PerPage: 1})
	if err != nil {
		t.Fatal(err)
	}
	ask := func() (string, error) {
		record, err := store.Get(t.Context(), caller, tasks, page.Items[0].ID, everything)
		if err != nil {
			return "", err
		}
		written, err := json.Marshal(record)
		return string(written), err
	}
	want, err := ask()
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			if got, err := ask(); err != nil || got != want {
				t.Errorf("at once: %v, %s", err, got)
			}
		})
	}
	group.Wait()
}
