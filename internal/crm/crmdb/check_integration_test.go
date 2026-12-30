//go:build db_integration

package crmdb_test

import (
	"maps"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// The updater asks this before it replaces Relaticle: the answer is the one the service would start
// with, and nothing in the database moves for it, neither its migrations nor its seed.
func TestCheckAnswersAsReadyAndOnlyReads(t *testing.T) {
	relaticle := func(changes ...string) func(*testing.T) string {
		return func(t *testing.T) string {
			pool, address := installation(t, neverMigrated)
			for _, change := range changes {
				exec(t, pool, change)
			}
			return address
		}
	}
	// What installation leaves in the tables that go: the cache is Relaticle's own doing.
	favorite := map[string]int64{"favorites": 1}
	for name, c := range map[string]struct {
		address func(*testing.T) string
		leaves  map[string]int64
		refusal string // "" when the service takes the database
	}{
		"as Relaticle left it": {address: relaticle(), leaves: favorite},
		"with more that a person wrote": {
			address: relaticle("INSERT INTO ai_summaries (id) VALUES ('a'), ('b')", "INSERT INTO sessions (id) VALUES ('s')"),
			leaves:  map[string]int64{"favorites": 1, "ai_summaries": 2},
		},
		"somebody's table beside it": {address: relaticle("CREATE TABLE somebodys (user_id char(26) REFERENCES users)"), leaves: favorite},
		"an older Relaticle":         {address: relaticle("ALTER TABLE companies DROP COLUMN account_owner_id"), refusal: "companies.account_owner_id is missing"},
		"a later Relaticle":          {address: relaticle("ALTER TABLE custom_fields RENAME TO custom_attributes"), refusal: "custom_fields.id is missing"},
		"a column of another type":   {address: relaticle("ALTER TABLE media ALTER COLUMN size TYPE text"), refusal: "media.size is text"},
		"a reference to a table that goes": {
			address: relaticle("CREATE TABLE somebodys (import_id char(26) REFERENCES imports)"), refusal: "somebodys holds imports",
		},
		"a table the service keeps, tied to one that goes": {
			address: relaticle("ALTER TABLE companies ADD COLUMN import_id char(26) REFERENCES imports"), refusal: "companies holds imports",
		},
		"a view of a table that goes": {address: relaticle("CREATE VIEW somebodys AS SELECT id FROM imports"), refusal: "somebodys holds imports"},
		"a table made from one that goes": {
			address: relaticle("CREATE TABLE somebodys () INHERITS (imports)"), refusal: "somebodys holds imports",
		},
		"a database without tables": {address: func(t *testing.T) string { return crmtest.EmptyDatabase(t) }},
		"another program's": {address: func(t *testing.T) string {
			address := crmtest.EmptyDatabase(t)
			exec(t, crmtest.Open(t, address), "CREATE TABLE sessions (id text)")
			return address
		}, refusal: "companies.id is missing"},
		"one the service made": {address: func(t *testing.T) string { return crmtest.RecordedDatabase(t) }},
		"one with a later table of the same name": {address: func(t *testing.T) string {
			address := crmtest.RecordedDatabase(t)
			exec(t, crmtest.Open(t, address), "CREATE TABLE favorites (id int)")
			exec(t, crmtest.Open(t, address), "INSERT INTO favorites VALUES (1)")
			return address
		}},
	} {
		t.Run(name, func(t *testing.T) {
			address := c.address(t)
			pool := crmtest.Open(t, address)
			before := relations(t, pool)
			leaves, err := crmdb.Check(t.Context(), address)
			if c.refusal == "" && (err != nil || !maps.Equal(leaves, c.leaves)) {
				t.Errorf("Check = %v, %v, want the database taken, leaving %v", leaves, err, c.leaves)
			}
			if c.refusal != "" && (err == nil || !strings.Contains(err.Error(), c.refusal)) {
				t.Errorf("Check = %v, want %q", err, c.refusal)
			}
			if after := relations(t, pool); !maps.Equal(after, before) {
				t.Errorf("the check changed the database:\n got %v\nwant %v", after, before)
			}
			ready, err := crmdb.Ready(t.Context(), address)
			if err == nil {
				ready.Close()
			}
			if (err == nil) != (c.refusal == "") {
				t.Errorf("Ready = %v, which is not what the check says", err)
			}
		})
	}
}

// The first start drops the unused tables for good: until somebody says that they were copied, the
// service starts on no database that still has one, and leaves it as it is.
func TestCopiedFirst(t *testing.T) {
	for name, c := range map[string]struct {
		address func(*testing.T) string
		refused bool
	}{
		"an old installation": {func(t *testing.T) string { _, a := installation(t, neverMigrated); return a }, true},
		"at version 1":        {func(t *testing.T) string { _, a := installation(t, atVersionOne); return a }, true},
		"a drop that was cut short": {func(t *testing.T) string {
			_, a := installation(t, "UPDATE aura_crm_migrations SET version = 2, dirty = true")
			return a
		}, true},
		"a database without tables": {func(t *testing.T) string { return crmtest.EmptyDatabase(t) }, false},
		"one the service made":      {func(t *testing.T) string { return crmtest.RecordedDatabase(t) }, false},
		"one with a later table of the same name": {func(t *testing.T) string {
			address := crmtest.RecordedDatabase(t)
			exec(t, crmtest.Open(t, address), "CREATE TABLE favorites (id int)")
			return address
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			address := c.address(t)
			pool := crmtest.Open(t, address)
			before := relations(t, pool)
			err := crmdb.CopiedFirst(t.Context(), address)
			if (err != nil) != c.refused || c.refused && !strings.Contains(err.Error(), "AURA_CRM_COPIED=1") {
				t.Errorf("CopiedFirst = %v, want refused %t with what to do", err, c.refused)
			}
			if after := relations(t, pool); !maps.Equal(after, before) {
				t.Errorf("the database was changed:\n got %v\nwant %v", after, before)
			}
		})
	}
}

func TestCheckRefusesADatabaseThatDoesNotAnswer(t *testing.T) {
	const secret = "not-to-be-said"
	_, err := crmdb.Check(t.Context(), "postgres://aura_crm:"+secret+"@127.0.0.1:1/aura_crm?sslmode=disable")
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("Check = %v, want a refusal without the password", err)
	}
}
