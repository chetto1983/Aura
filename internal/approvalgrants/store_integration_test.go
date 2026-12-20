//go:build db_integration

// Live-Postgres test for the standing-grant store. It proves what the gateway's fake cannot:
// one identity cannot read, spend or revoke another's grant, and a connection with no principal
// sees none, enforced by migration 0099's two RLS policies, not by a WHERE clause; and a revoke,
// including the ask policy's RevokeSuspended, removes the rows it reports.
//
//	go test -tags db_integration -run TestGrants ./internal/approvalgrants/
//
// A skipped tier must never pass as green (t.Fatal under $CI, per CLAUDE.md).
package approvalgrants

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/dbtest"
	"github.com/chetto1983/aura/internal/testenv"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func migratedPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pwd := testenv.Require(t, "POSTGRES_PASSWORD")
	migrateURL := dbtest.MigrateURL(t, testenv.Require(t, "AURA_DB_MIGRATE_URL"))
	appURL := testenv.Require(t, "AURA_DB_URL")
	host, port := os.Getenv("PGHOST"), os.Getenv("PGPORT")
	if host == "" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = "5432"
	}
	bootstrap := fmt.Sprintf("postgres://aura:%s@%s:%s/aura?sslmode=disable", pwd, host, port)
	if err := db.EnsureRoles(ctx, bootstrap, pwd); err != nil {
		t.Fatalf("EnsureRoles: %v", err)
	}
	if _, err := db.Migrate(ctx, migrateURL); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	pool, err := db.Open(ctx, &db.Config{URL: appURL})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func seedIdentity(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	id := uuid.NewString()
	if _, err := pool.Exec(ctx,
		`INSERT INTO aura.identities (id, name, kind) VALUES ($1, $2, 'user') ON CONFLICT DO NOTHING`,
		id, "grants-test-"+id[:8]); err != nil {
		t.Fatalf("seed identity: %v", err)
	}
	t.Cleanup(func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer ccancel()
		_, _ = pool.Exec(cctx, `DELETE FROM aura.identities WHERE id = $1`, id)
	})
	return id
}

func grant(t *testing.T, store *Store, identityID, tool, action string) {
	t.Helper()
	if err := store.Grant(context.Background(), identityID, tool, action, "", identityID); err != nil {
		t.Fatalf("Grant %s/%s: %v", tool, action, err)
	}
}

// A grant keeps the title of the card that created it, through Postgres and back; a second grant
// of the subject keeps the first title, and one made with none reads "" (the cockpit then shows the
// tool name, as for a grant older than migration 0186).
func TestGrantsKeepTheirCardsTitle(t *testing.T) {
	pool := migratedPool(t)
	store := New(pool)
	owner := seedIdentity(t, pool)
	ctx := context.Background()
	title := "Invia un messaggio — «prova» ✉"
	if err := store.Grant(ctx, owner, "mail__send_message", "", title, owner); err != nil {
		t.Fatalf("Grant: %v", err)
	}
	if err := store.Grant(ctx, owner, "mail__send_message", "", "another title", owner); err != nil {
		t.Fatalf("second Grant: %v", err)
	}
	grant(t, store, owner, "skill_manage", "delete")
	grants, err := store.List(ctx, owner)
	if err != nil || len(grants) != 2 {
		t.Fatalf("List = %+v, %v; want two grants", grants, err)
	}
	if grants[0].Tool != "mail__send_message" || grants[0].Title != title {
		t.Errorf("grants[0] = %+v, want the first card's title %q", grants[0], title)
	}
	if grants[1].Tool != "skill_manage" || grants[1].Title != "" {
		t.Errorf("grants[1] = %+v, want no title", grants[1])
	}
}

func TestGrantsAreIdentityScoped(t *testing.T) {
	pool := migratedPool(t)
	store := New(pool)
	owner, other := seedIdentity(t, pool), seedIdentity(t, pool)
	ctx := context.Background()
	grant(t, store, owner, "skill_manage", "delete")

	if ok, err := store.Has(ctx, other, "skill_manage", "delete"); err != nil || ok {
		t.Fatalf("another identity holds the owner's grant: %v, %v", ok, err)
	}
	if grants, err := store.List(ctx, other); err != nil || len(grants) != 0 {
		t.Fatalf("another identity lists the owner's grants: %+v, %v", grants, err)
	}
	if removed, err := store.Revoke(ctx, other, "skill_manage", "delete"); err != nil || removed {
		t.Fatalf("another identity revoked the owner's grant: %v, %v", removed, err)
	}
	if removed, err := RevokeSuspended(ctx, store, other, "skill_manage", ""); err != nil || removed {
		t.Fatalf("another identity's ask revoked the owner's grant: %v, %v", removed, err)
	}
	if ok, err := store.Has(ctx, owner, "skill_manage", "delete"); err != nil || !ok {
		t.Fatalf("the owner's grant is gone: %v, %v", ok, err)
	}
}

// The store's queries also name the identity, so the scoped test above would pass on a WHERE
// clause alone; this one reads the table with no principal bound and no WHERE at all.
func TestGrantsAreInvisibleWithoutAnIdentity(t *testing.T) {
	pool := migratedPool(t)
	store := New(pool)
	owner := seedIdentity(t, pool)
	grant(t, store, owner, "skill_manage", "delete")
	var visible int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM aura.gateway_approval_grants`).Scan(&visible); err != nil {
		t.Fatalf("count with no principal: %v", err)
	}
	if visible != 0 {
		t.Fatalf("a connection with no app.current_identity sees %d grants, want 0", visible)
	}
}

func TestGrantsRevokeAtTheStore(t *testing.T) {
	pool := migratedPool(t)
	store := New(pool)
	owner := seedIdentity(t, pool)
	ctx := context.Background()
	grant(t, store, owner, "skill_manage", "delete")
	grant(t, store, owner, "skill_manage", "delete") // idempotent: still one row

	if removed, err := store.Revoke(ctx, owner, "skill_manage", "delete"); err != nil || !removed {
		t.Fatalf("Revoke = %v, %v; want removed", removed, err)
	}
	if removed, err := store.Revoke(ctx, owner, "skill_manage", "delete"); err != nil || removed {
		t.Fatalf("second Revoke = %v, %v; want nothing removed", removed, err)
	}
	if ok, err := store.Has(ctx, owner, "skill_manage", "delete"); err != nil || ok {
		t.Fatalf("a revoked grant still answers: %v, %v", ok, err)
	}
}

// An ask on the whole tool revokes each of its grants, the shell's command grants included; an
// ask on one verb revokes that verb only; another tool's grant stays.
func TestGrantsRevokeSuspendedAtTheStore(t *testing.T) {
	pool := migratedPool(t)
	store := New(pool)
	owner := seedIdentity(t, pool)
	ctx := context.Background()
	grant(t, store, owner, "shell_exec", "mkfs.ext4 /dev/sdb in /workspace #ab12")
	grant(t, store, owner, "shell_exec", "dd if=/dev/zero of=/dev/sdb in /workspace #cd34")
	grant(t, store, owner, "task", "cancel")
	grant(t, store, owner, "task", "run_now")
	grant(t, store, owner, "calendar__send_email", "")

	if removed, err := RevokeSuspended(ctx, store, owner, "shell_exec", ""); err != nil || !removed {
		t.Fatalf("RevokeSuspended(shell_exec) = %v, %v; want removed", removed, err)
	}
	if removed, err := RevokeSuspended(ctx, store, owner, "task", "cancel"); err != nil || !removed {
		t.Fatalf("RevokeSuspended(task cancel) = %v, %v; want removed", removed, err)
	}
	if removed, err := RevokeSuspended(ctx, store, owner, "shell_exec", ""); err != nil || removed {
		t.Fatalf("a second RevokeSuspended = %v, %v; want nothing removed", removed, err)
	}
	grants, err := store.List(ctx, owner)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(grants) != 2 || grants[0].Subject() != "calendar__send_email" || grants[1].Subject() != "task run_now" {
		t.Fatalf("left = %+v; want calendar__send_email and task run_now", grants)
	}
}
