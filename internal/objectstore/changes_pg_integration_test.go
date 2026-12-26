//go:build db_integration

package objectstore

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/testenv"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type objectChangeRow struct {
	seq        int64
	identityID string
	eventID    string
	eventName  string
	key        string
	value      string
	queuedAtMS int64
}

func readObjectChanges(t *testing.T, pool *pgxpool.Pool, identityID string) []objectChangeRow {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var out []objectChangeRow
	err := db.WithIdentityTxRaw(ctx, pool, identityID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT seq, identity_id::text, event_id, event_name, key, value::text, queued_at_ms
			FROM aura.object_changes ORDER BY seq`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (objectChangeRow, error) {
			var r objectChangeRow
			err := row.Scan(&r.seq, &r.identityID, &r.eventID, &r.eventName, &r.key, &r.value, &r.queuedAtMS)
			return r, err
		})
		return err
	})
	if err != nil {
		t.Fatalf("read object changes for %s: %v", identityID, err)
	}
	return out
}

func listenObjectChanges(t *testing.T) *pgx.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, testenv.Require(t, "AURA_DB_URL"))
	if err != nil {
		t.Fatalf("connect listener: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	if _, err := conn.Exec(ctx, "LISTEN aura_object_changes"); err != nil {
		t.Fatalf("LISTEN: %v", err)
	}
	return conn
}

func waitForObjectChange(t *testing.T, conn *pgx.Conn, identityID string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			t.Fatalf("no notification for %s: %v", identityID, err)
		}
		if n.Channel == "aura_object_changes" && n.Payload == identityID {
			return
		}
	}
}

func TestPgChangeLogRecordsAndNotifies(t *testing.T) {
	pool := migratedObjPool(t)
	a := seedIdentity(t, pool)
	b := seedIdentity(t, pool)
	listener := listenObjectChanges(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	before := time.Now().UnixMilli()
	if err := NewPgChangeLog(pool).Record(ctx, a, ObjectRef{Bucket: "bucket-a", Key: "x/one.txt"}, EventPut); err != nil {
		t.Fatalf("Record: %v", err)
	}
	waitForObjectChange(t, listener, a)

	rows := readObjectChanges(t, pool, a)
	if len(rows) != 1 {
		t.Fatalf("rows under A = %+v, want 1", rows)
	}
	row := rows[0]
	if row.identityID != a || row.key != "bucket-a/x/one.txt" || row.eventName != EventPut ||
		row.value != "{}" || row.queuedAtMS < before || row.eventID == "" {
		t.Fatalf("row = %+v, want A's put of bucket-a/x/one.txt", row)
	}
	if got := readObjectChanges(t, pool, b); len(got) != 0 {
		t.Fatalf("rows under B = %+v, want none of A's", got)
	}
}

func TestPgChangeLogKeepsTheKeyExactly(t *testing.T) {
	pool := migratedObjPool(t)
	a := seedIdentity(t, pool)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	ref := ObjectRef{Bucket: "aura-" + a, Key: "Documenti/una cartella/perché è così.txt"}
	if err := NewPgChangeLog(pool).Record(ctx, a, ref, EventDelete); err != nil {
		t.Fatalf("Record: %v", err)
	}
	rows := readObjectChanges(t, pool, a)
	if len(rows) != 1 || rows[0].key != ref.Bucket+"/"+ref.Key || rows[0].eventName != EventDelete {
		t.Fatalf("rows = %+v, want one delete keyed %q", rows, ref.Bucket+"/"+ref.Key)
	}
}

func TestPgChangeLogRefusesARowForAnotherIdentity(t *testing.T) {
	pool := migratedObjPool(t)
	a := seedIdentity(t, pool)
	b := seedIdentity(t, pool)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	err := db.WithIdentityTxRaw(ctx, pool, b, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO aura.object_changes (identity_id, event_id, event_name, key, queued_at_ms)
			VALUES ($1, $2, $3, $4, $5)`, a, uuid.NewString(), EventPut, "bucket-a/x.txt", time.Now().UnixMilli())
		return err
	})
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "42501" {
		t.Fatalf("B inserting a row for A = %v, want the RLS check's insufficient_privilege", err)
	}
	if got := readObjectChanges(t, pool, a); len(got) != 0 {
		t.Fatalf("rows under A = %+v, want none", got)
	}
}

func TestPgChangeLogRacingRecordsGetTheirOwnRows(t *testing.T) {
	pool := migratedObjPool(t)
	a := seedIdentity(t, pool)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	log := NewPgChangeLog(pool)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, key := range []string{"x/one.txt", "x/two.txt"} {
		wg.Go(func() {
			errs <- log.Record(ctx, a, ObjectRef{Bucket: "bucket-a", Key: key}, EventPut)
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	rows := readObjectChanges(t, pool, a)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want 2", rows)
	}
	if rows[0].eventID == rows[1].eventID || rows[0].seq >= rows[1].seq {
		t.Fatalf("rows = %+v, want distinct event ids and increasing seq", rows)
	}
}

func TestPgChangeLogSeqOrderIsCommitOrder(t *testing.T) {
	pool := migratedObjPool(t)
	a := seedIdentity(t, pool)
	b := seedIdentity(t, pool)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	held, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = held.Rollback(context.Background()) }()
	if _, err := held.Exec(ctx, "SELECT set_config('app.current_identity', $1, true)", a); err != nil {
		t.Fatalf("set identity: %v", err)
	}
	if _, err := held.Exec(ctx, lockIdentityChanges, a); err != nil {
		t.Fatalf("lock: %v", err)
	}
	var first int64
	if err := held.QueryRow(ctx, `INSERT INTO aura.object_changes (identity_id, event_id, event_name, key, queued_at_ms)
		VALUES ($1, $2, $3, $4, $5) RETURNING seq`,
		a, uuid.NewString(), EventPut, "bucket-a/first.txt", time.Now().UnixMilli()).Scan(&first); err != nil {
		t.Fatalf("insert first: %v", err)
	}

	log := NewPgChangeLog(pool)
	if err := log.Record(ctx, b, ObjectRef{Bucket: "bucket-b", Key: "other.txt"}, EventPut); err != nil {
		t.Fatalf("another identity's Record waited on A's lock: %v", err)
	}
	second := make(chan error, 1)
	go func() { second <- log.Record(ctx, a, ObjectRef{Bucket: "bucket-a", Key: "second.txt"}, EventPut) }()
	select {
	case err := <-second:
		t.Fatalf("Record returned (%v) while an earlier change of the same identity was uncommitted", err)
	case <-time.After(500 * time.Millisecond):
	}
	if err := held.Commit(ctx); err != nil {
		t.Fatalf("commit first: %v", err)
	}
	if err := <-second; err != nil {
		t.Fatalf("Record: %v", err)
	}

	rows := readObjectChanges(t, pool, a)
	if len(rows) != 2 || rows[0].seq != first || rows[1].key != "bucket-a/second.txt" || rows[1].seq <= first {
		t.Fatalf("rows = %+v, want the first change at seq %d before the second", rows, first)
	}
}

func TestObjectChangesGrantsAuraAppNoUpdate(t *testing.T) {
	pool := migratedObjPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	for privilege, want := range map[string]bool{"SELECT": true, "INSERT": true, "DELETE": true, "UPDATE": false, "TRUNCATE": false} {
		var got bool
		if err := pool.QueryRow(ctx, `SELECT has_table_privilege('aura_app', 'aura.object_changes', $1)`, privilege).Scan(&got); err != nil {
			t.Fatalf("has_table_privilege %s: %v", privilege, err)
		}
		if got != want {
			t.Errorf("aura_app %s on aura.object_changes = %v, want %v", privilege, got, want)
		}
	}
}

func TestPgChangeLogMaxSeqIsEachIdentitysOwn(t *testing.T) {
	pool := migratedObjPool(t)
	a, b, empty := seedIdentity(t, pool), seedIdentity(t, pool), seedIdentity(t, pool)
	log := NewPgChangeLog(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, write := range []struct{ id, key string }{{a, "one"}, {b, "two"}, {a, "three"}} {
		if err := log.Record(ctx, write.id, ObjectRef{Bucket: "bucket", Key: write.key}, EventPut); err != nil {
			t.Fatalf("Record %s: %v", write.key, err)
		}
	}
	for _, want := range []struct {
		id   string
		rows []objectChangeRow
	}{{a, readObjectChanges(t, pool, a)}, {b, readObjectChanges(t, pool, b)}, {empty, nil}} {
		got, err := log.MaxSeq(ctx, want.id)
		if err != nil {
			t.Fatalf("MaxSeq: %v", err)
		}
		var last int64
		if n := len(want.rows); n > 0 {
			last = want.rows[n-1].seq
		}
		if got != last {
			t.Fatalf("MaxSeq(%s) = %d, want %d, its own last row", want.id, got, last)
		}
	}
}

func TestPgChangeLogListenWakesOnCommitAndStopsWithItsContext(t *testing.T) {
	pool := migratedObjPool(t)
	a := seedIdentity(t, pool)
	log := NewPgChangeLog(pool)
	ctx, cancel := context.WithCancel(context.Background())
	woken := make(chan string, 16)
	stopped := make(chan error, 1)
	go func() { stopped <- log.Listen(ctx, func(id string) { woken <- id }) }()

	deadline := time.After(10 * time.Second)
	// Listen has no ready signal: a write before its LISTEN is not notified to it, so write
	// until one is.
	for got := ""; got != a; {
		if err := log.Record(ctx, a, ObjectRef{Bucket: "bucket", Key: "k"}, EventPut); err != nil {
			t.Fatalf("Record: %v", err)
		}
		select {
		case got = <-woken:
		case <-time.After(200 * time.Millisecond):
		case <-deadline:
			t.Fatal("no wake within 10 s of the writes")
		}
	}
	cancel()
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Listen returned %v, want context.Canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Listen did not return after its context ended")
	}
}
