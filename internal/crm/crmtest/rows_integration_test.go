//go:build db_integration

package crmtest

import (
	"maps"
	"testing"
)

// The tests that say a refusal writes nothing see it through Rows, so Rows must differ after any write.
func TestRowsSeeEveryWrite(t *testing.T) {
	pool := Open(t, RecordedDatabase(t))
	run := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	for _, write := range []string{
		"UPDATE people SET name = name WHERE id = (SELECT min(id) FROM people)",
		"UPDATE people SET name = name",
		"WITH gone AS (DELETE FROM custom_field_values WHERE id = (SELECT min(id) FROM custom_field_values) RETURNING *) " +
			"SELECT set_config('aura.gone', row_to_json(gone)::text, false) FROM gone; " +
			"INSERT INTO custom_field_values SELECT * FROM json_populate_record(NULL::custom_field_values, current_setting('aura.gone')::json)",
		"DELETE FROM custom_field_values WHERE id = (SELECT min(id) FROM custom_field_values)",
	} {
		before := Rows(t, pool)
		if again := Rows(t, pool); !maps.Equal(again, before) {
			t.Fatalf("nothing was written, and %v became %v", before, again)
		}
		run(write)
		if maps.Equal(Rows(t, pool), before) {
			t.Errorf("not seen: %s", write)
		}
	}
}
