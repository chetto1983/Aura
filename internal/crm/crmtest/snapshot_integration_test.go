//go:build db_integration

package crmtest

import (
	"runtime"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// refusing is a test that remembers what stopped it.
type refusing struct {
	testing.TB
	said string
}

func (r *refusing) Fatalf(format string, _ ...any) {
	r.said = format
	runtime.Goexit()
}

// A JSON null and no value at all are written the same way in a row's JSON, and a service that left the
// one for the other would look right.
func TestSnapshotRefusesAJSONNull(t *testing.T) {
	conn, err := pgx.Connect(t.Context(), RecordedDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	refusal := func() string {
		seen := &refusing{TB: t}
		done := make(chan struct{})
		go func() {
			defer close(done)
			TakeSnapshot(seen, conn)
		}()
		<-done
		return seen.said
	}
	if said := refusal(); said != "" {
		t.Fatalf("the recorded rows are refused: %s", said)
	}
	for table, columns := range jsonColumns {
		for column := range strings.FieldsSeq(columns) {
			tx, err := conn.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			changed, err := tx.Exec(t.Context(), "UPDATE "+table+" SET "+column+" = 'null'")
			if err != nil {
				t.Fatalf("%s.%s: %v", table, column, err)
			}
			if said := refusal(); changed.RowsAffected() > 0 && !strings.Contains(said, "JSON null") {
				t.Errorf("a JSON null in %s.%s is not seen", table, column)
			}
			if err := tx.Rollback(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	// A column the list lacks would hide one.
	for _, table := range Tables {
		for _, column := range ReadColumns(t, conn, table) {
			listed := strings.Contains(" "+jsonColumns[table]+" ", " "+column.Name+" ")
			if strings.HasPrefix(column.Type, "json") != listed {
				t.Errorf("%s.%s is %s: jsonColumns says otherwise", table, column.Name, column.Type)
			}
		}
	}
}
