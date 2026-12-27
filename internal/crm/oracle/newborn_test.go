//go:build crm_oracle

package oracle

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// askNewInstallation records what an installation just born holds and shows: new.sql, its rows
// before anybody signs in, and answers/new. It must run before the first request, which makes a person.
func askNewInstallation(t *testing.T, c *client, db *pgx.Conn) map[string]any {
	t.Helper()
	exec(t, db, "UPDATE users SET password = ''")
	if n := one[int64](t, db, "SELECT count(*) FROM workspaces"); n != 1 {
		t.Fatalf("an installation just born has %d workspaces, want one", n)
	}
	rows := readRows(t, db)
	if strings.Contains(rows, "$2y$") {
		t.Fatal("new.sql holds a password's hash")
	}
	checkRowsLoad(t, db, rows)
	files := map[string]any{"new.sql": []byte(rows)}

	c.waitForKeys(t)
	ask := func(name, call string, args m) {
		q := question{folder: "new", name: name, call: call, args: args, by: anna, want: some}
		answered := q.put(t, c)
		if got := outcomeOf(answered); got != q.want {
			t.Fatalf("new/%s: %s %v answered %s: %.600v", name, call, args, got, answered.Answer)
		}
		files[filepath.Join("answers", "new", name+".json")] = saved{
			Person: anna.Email, Role: anna.Role, Call: call, Arguments: args, IsError: answered.IsError, Answer: answered.Answer,
		}
	}
	for _, entity := range []string{"company", "people", "opportunity", "task", "note"} {
		ask("schema-of-"+entity, schemaTool, m{"entity_type": entity})
	}
	ask("stages", "GET /api/v1/aura/stages", m{})
	for _, entity := range []string{"company", "people", "opportunity"} {
		ask("fields-of-"+entity, "GET /api/v1/aura/fields/"+entity, m{})
	}
	// Relaticle keeps a schema for a while, and what is written next changes it.
	exec(t, db, "DELETE FROM cache")
	return files
}

// TestRecordNewInstallation records only new.sql and answers/new, and leaves the rest as it is.
func TestRecordNewInstallation(t *testing.T) {
	c, db, out := startRecording(t)
	save(t, out, []string{"answers/new", "new.sql"}, askNewInstallation(t, c, db))
}
