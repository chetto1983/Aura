//go:build db_integration

package crm_test

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// The changes that make every statement one can: a record whose name, owner, values and new tag change and
// whose missing rows are made, a task whose links go and come, one attach, a row of an import that makes a
// record and one that changes it, and one delete.
func TestAChangeIsWholeOrNothing(t *testing.T) {
	t.Parallel()
	store, caller, pool, broken := writing(t)
	company, task := kind(t, "company"), kind(t, "task")
	one := func(e crm.Entity, text string) string {
		record, err := store.Create(t.Context(), caller, byHand, e, write(t, e, text))
		if err != nil {
			t.Fatal(err)
		}
		return record.ID
	}
	elena := single(t, pool, "SELECT id FROM users WHERE name = 'Elena Prova'")
	acme := single(t, pool, "SELECT id FROM companies WHERE name = 'Acme Nord'")
	bare := one(company, `{"name":"Nuda"}`)
	full := one(company, `{"name":"Piena","custom_fields":{"settore":"a","dipendenti":1}}`)
	linked := one(task, `{"title":"Legata","assignee_ids":["`+elena+`"]}`)
	// Two files that Bruno has stored: the note has the first, and an update gives it the other in its place.
	const first, second = "0a11ce00-0000-4000-8000-000000000001", "0a11ce00-0000-4000-8000-000000000002"
	if _, err := pool.Exec(t.Context(), `INSERT INTO media (model_type, model_id, uuid, collection_name, name, file_name, mime_type, disk, size, manipulations,
		   custom_properties, generated_conversions, responsive_images, order_column, workspace_id)
		 SELECT 'workspace', $1::text, one::uuid, 'pending-uploads', 'a.pdf', 'A.pdf', 'application/pdf', 's3', 1, '[]', json_build_object('uploaded_by', $2::text), '[]', '[]', 1, $1::text
		 FROM unnest($3::text[]) one`, caller.WorkspaceID, caller.UserID, []string{first, second}); err != nil {
		t.Fatal(err)
	}
	note := kind(t, "note")
	linking := func(id string) string {
		return `{"title":"Con file","custom_fields":{"body":"[a](/media/` + id + `)"}}`
	}
	filed := one(note, linking(first))
	parsed := func(e crm.Entity, text string) map[string][]string { return write(t, e, text).Links }

	changes := map[string]func(ctx context.Context) error{
		"update with missing rows": func(ctx context.Context) error {
			_, err := store.Update(ctx, caller, byHand, company, bare, write(t, company,
				`{"name":"Vestita","account_owner_id":"`+elena+`","custom_fields":{"settore":"b","etichette":["inedita"],"domains":["vestita.example"]}}`))
			return err
		},
		"update": func(ctx context.Context) error {
			_, err := store.Update(ctx, caller, byHand, company, full, write(t, company,
				`{"account_owner_id":"`+elena+`","custom_fields":{"settore":"c","dipendenti":null,"etichette":["altra inedita"]}}`))
			return err
		},
		"update of links": func(ctx context.Context) error {
			_, err := store.Update(ctx, caller, byHand, task, linked, write(t, task, `{"title":"Slegata","assignee_ids":[],"company_ids":["`+acme+`"]}`))
			return err
		},
		"update of files": func(ctx context.Context) error {
			_, err := store.Update(ctx, caller, byHand, note, filed, write(t, note, linking(second)))
			return err
		},
		"attach": func(ctx context.Context) error {
			_, err := store.Link(ctx, caller, byHand, task, linked, parsed(task, `{"assignee_ids":["`+elena+`"]}`), true)
			return err
		},
		"detach": func(ctx context.Context) error {
			_, err := store.Link(ctx, caller, byHand, task, linked, parsed(task, `{"company_ids":["`+acme+`"]}`), false)
			return err
		},
		"row that makes one": func(ctx context.Context) error {
			_, err := store.Upsert(ctx, caller, fromAFile, company, "riga.example", true, write(t, company,
				`{"name":"Di riga","custom_fields":{"domains":["riga.example","altra-riga.example"],"etichette":["mai in fila"],"profilo":"Uno"}}`))
			return err
		},
		"row that changes one": func(ctx context.Context) error {
			_, err := store.Upsert(ctx, caller, fromAFile, company, "RIGA.example", true, write(t, company,
				`{"name":"Di riga due","custom_fields":{"domains":["terza-riga.example"],"etichette":["mai in fila due"],"profilo":"Due","dipendenti":3}}`))
			return err
		},
		"delete": func(ctx context.Context) error {
			_, err := store.Delete(ctx, caller, byHand, company, full)
			return err
		},
	}
	ways := brokenWays(t, pool)
	// Each in its turn, broken at each of its statements in both ways, until it is made whole.
	for _, name := range []string{"update with missing rows", "update", "update of links", "update of files", "attach", "detach", "row that makes one", "row that changes one", "delete"} {
		before := crmtest.Rows(t, pool)
		for at, made := int64(1), false; !made; at++ {
			for _, how := range ways {
				broken.fault, broken.at = how, at
				broken.sent.Store(0)
				err := changes[name](t.Context())
				if broken.sent.Load() < at {
					if err != nil || maps.Equal(crmtest.Rows(t, pool), before) {
						t.Fatalf("%s, nothing broken: %v", name, err)
					}
					t.Logf("%s: %d statements", name, at-1)
					made = true
					break
				}
				if err == nil || at > 40 {
					t.Fatalf("%s broken at statement %d: %v", name, at, err)
				}
				if _, correctable := errors.AsType[*crm.InputError](err); correctable {
					t.Errorf("%s broken at statement %d, a person is told %v", name, at, err)
				}
				if after := crmtest.Rows(t, pool); !maps.Equal(after, before) {
					t.Fatalf("%s broken at statement %d, rows are left: %v\nbefore %v", name, at, after, before)
				}
			}
		}
		broken.at = 0
	}
}

// brokenWays are the two ways a statement does not reach the database: its caller gives up, or its
// connection is lost.
func brokenWays(t *testing.T, pool *pgxpool.Pool) []func(ctx context.Context, conn *pgx.Conn) context.Context {
	return []func(ctx context.Context, conn *pgx.Conn) context.Context{
		func(ctx context.Context, _ *pgx.Conn) context.Context {
			ctx, cancel := context.WithCancel(ctx)
			cancel()
			return ctx
		},
		func(ctx context.Context, conn *pgx.Conn) context.Context {
			if _, err := pool.Exec(ctx, "SELECT pg_terminate_backend($1)", conn.PgConn().PID()); err != nil {
				t.Error(err)
			}
			return ctx
		},
	}
}

// An update costs the same statements however many fields it changes.
func TestAnUpdateCostsTheSameForOneFieldAndTen(t *testing.T) {
	t.Parallel()
	store, caller, _, statements := writing(t)
	company := kind(t, "company")
	record, err := store.Create(t.Context(), caller, byHand, company, write(t, company, `{"name":"Conto","custom_fields":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	cost := func(text string) int64 {
		statements.sent.Store(0)
		if _, err := store.Update(t.Context(), caller, byHand, company, record.ID, write(t, company, text)); err != nil {
			t.Fatal(err)
		}
		return statements.sent.Load()
	}
	ten := `{"custom_fields":{"icp":true,"linkedin":["https://linkedin.example/company/x"],"settore":"Impianti","dipendenti":12,
		"fatturato":1500.5,"cliente_dal":"2025-03-04","ultima_visita":"2026-11-05","fornitore":false,"zona":"Sud","colore":"#fff"}}`
	one, more, same := cost(`{"custom_fields":{"icp":false}}`), cost(ten), cost(ten)
	name := cost(`{"name":"Conto due"}`)
	t.Logf("one field %d, ten %d, nothing new %d, the name %d", one, more, same, name)
	if one != more || one != 13 || same != 10 || name != 9 {
		t.Errorf("one field %d, ten %d, nothing new %d, the name %d", one, more, same, name)
	}
}
