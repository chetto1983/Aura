//go:build db_integration

package crmtest

import (
	"context"
	"fmt"
	"hash/fnv"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/dbtest"
	"github.com/chetto1983/aura/internal/testenv"
)

// EmptyDatabase makes a throwaway database for the test, on the server AURA_DB_MIGRATE_URL names,
// and returns its address. Its text sorts by bytes, as in the image the answers were recorded on.
//
// With a database of its own a test runs beside the others (t.Parallel), except one that bounds
// its time, races calls against each other, takes the process's logger or holds the turn of the
// large texts: those run alone.
func EmptyDatabase(t testing.TB) string {
	t.Helper()
	return throwaway(t, dbtest.DrillDatabaseInByteOrder)
}

// CopyOf makes a throwaway database with all that the one at address holds, and returns its address.
// Nobody may be connected to that one. It is much quicker than to fill another.
func CopyOf(t testing.TB, address string) string {
	t.Helper()
	of, err := url.Parse(address)
	if err != nil {
		t.Fatal("the database to copy has no address")
	}
	return throwaway(t, func(t testing.TB, admin, name string) {
		dbtest.DrillDatabaseCopy(t, admin, name, strings.TrimPrefix(of.Path, "/"))
	})
}

func throwaway(t testing.TB, create func(t testing.TB, admin, name string)) string {
	t.Helper()
	address, err := url.Parse(testenv.Require(t, "AURA_DB_MIGRATE_URL"))
	if err != nil {
		t.Fatal("AURA_DB_MIGRATE_URL is not an address")
	}
	admin := *address
	admin.User = url.UserPassword("aura", testenv.Require(t, "POSTGRES_PASSWORD"))
	digest := fnv.New64a()
	_, _ = digest.Write([]byte(filepath.Base(os.Args[0]) + t.Name())) // two packages may run at once
	name := fmt.Sprintf("aura_crm_test_%x", digest.Sum64())
	create(t, admin.String(), name)
	address.Path = "/" + name
	return address.String()
}

// RecordedDatabase is EmptyDatabase with the service's own tables and the recorded rows.
func RecordedDatabase(t testing.TB) string {
	t.Helper()
	address := EmptyDatabase(t)
	if err := crmdb.Migrate(t.Context(), address); err != nil {
		t.Fatal(err)
	}
	LoadRows(t, address)
	return address
}

// LoadRows fills the 18 empty tables with the recorded rows.
func LoadRows(t testing.TB, address string) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if _, err := conn.Exec(t.Context(), string(File(t, "rows.sql"))); err != nil {
		t.Fatalf("load rows.sql: %v", err)
	}
}

// Open is the service's own pool on address, closed when the test ends.
func Open(t testing.TB, address string) *pgxpool.Pool {
	t.Helper()
	pool, err := crmdb.Open(t.Context(), address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// Rows sums up the rows of each table: how many there are, and the sum of the transactions that last
// wrote them (xmin). A row written again, even with the same values, gets a later transaction and a row
// taken away lowers the count, so any write that began after the first of two readings makes them differ.
func Rows(t testing.TB, db DB) map[string]string {
	t.Helper()
	each := make([]string, len(Tables))
	for i, table := range Tables {
		each[i] = "SELECT '" + table + "', count(*) || ' rows, xmin ' || coalesce(sum(xmin::text::bigint), 0) FROM " + table
	}
	sums := make(map[string]string, len(Tables))
	for _, found := range query[struct{ Table, Sum string }](t, db, strings.Join(each, " UNION ALL ")) {
		sums[found.Table] = found.Sum
	}
	return sums
}
