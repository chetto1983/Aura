//go:build db_integration

package crm_test

import (
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

const issuer = "http://issuer.example"

var gina = crm.Claims{Issuer: issuer, Subject: "a7000000-0000-4000-8000-000000000001", Name: "Gina Nuova", Email: "gina@aura-misura.test"}

func openStore(t *testing.T) (*crm.Store, *pgxpool.Pool) {
	t.Helper()
	pool := crmtest.Open(t, crmtest.RecordedDatabase(t))
	return crm.New(pool, crm.Options{}), pool
}

func signIn(t *testing.T, store *crm.Store, claims crm.Claims, role crm.Role) crm.Caller {
	t.Helper()
	caller, err := store.SignIn(t.Context(), claims, role)
	if err != nil {
		t.Fatalf("SignIn(%s): %v", claims.Email, err)
	}
	return caller
}

func value[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var found T
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&found); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return found
}

func recordedClaims(t *testing.T) crm.Claims {
	t.Helper()
	recording := crmtest.ReadRecording(t)
	person := recording.People[0]
	return crm.Claims{Issuer: recording.Issuer, Subject: person.Subject, Name: person.Name, Email: person.Email}
}

func TestFirstSightRace(t *testing.T) {
	store, pool := openStore(t)
	const calls = 8
	callers, failures := make([]crm.Caller, calls), make([]error, calls)
	var racing sync.WaitGroup
	for i := range calls {
		racing.Go(func() { callers[i], failures[i] = store.SignIn(t.Context(), gina, crm.RoleAdmin) })
	}
	racing.Wait()
	if err := errors.Join(failures...); err != nil {
		t.Fatal(err)
	}
	for _, caller := range callers {
		if caller != callers[0] {
			t.Fatalf("two of the calls are different people: %+v, %+v", caller, callers[0])
		}
	}
	for table, sql := range map[string]string{
		"users":           "SELECT count(*) FROM users WHERE email = $1",
		"aura_identities": "SELECT count(*) FROM aura_identities i JOIN users u ON u.id = i.user_id WHERE u.email = $1",
		"workspace_user":  "SELECT count(*) FROM workspace_user m JOIN users u ON u.id = m.user_id WHERE u.email = $1",
	} {
		if rows := value[int](t, pool, sql, gina.Email); rows != 1 {
			t.Errorf("%d rows in %s, want 1", rows, table)
		}
	}
}

func TestFirstSightWritesTheRecordedRows(t *testing.T) {
	t.Parallel()
	address := crmtest.RecordedDatabase(t)
	pool := crmtest.Open(t, address)
	at := time.Date(2026, 12, 27, 23, 59, 59, 999_000_000, time.FixedZone("Rome", 3600))
	store := crm.New(pool, crm.Options{Now: func() time.Time { return at }, Timezone: "Europe/Rome"})
	claims := gina
	claims.Email = "  Gina@Aura-Misura.TEST "
	caller := signIn(t, store, claims, crm.RoleMember)

	want := crm.Caller{
		UserID: caller.UserID, WorkspaceID: value[string](t, pool, "SELECT id FROM workspaces WHERE slug = 'aura'"),
		Name: gina.Name, Email: gina.Email, Timezone: "Europe/Rome", Role: crm.RoleMember,
	}
	if caller != want {
		t.Errorf("caller = %+v, want %+v", caller, want)
	}
	if !regexp.MustCompile(`^[0-7][0-9a-hjkmnp-tv-z]{25}$`).MatchString(caller.UserID) {
		t.Errorf("id %q is not a lower-case ULID", caller.UserID)
	}
	stored := value[string](t, pool, `SELECT concat_ws(' ', email, current_workspace_id = $2, password IS NULL,
		created_at, updated_at, email_verified_at) FROM users WHERE id = $1`, caller.UserID, caller.WorkspaceID)
	const moment = " 2026-12-27 22:59:59"
	if stored != gina.Email+" t t"+moment+moment+moment {
		t.Errorf("the user's row = %q", stored)
	}
}

func TestRoleFollowsEachCall(t *testing.T) {
	t.Parallel()
	store, pool := openStore(t)
	for _, step := range []struct {
		header string
		want   crm.Role
	}{{"admin", crm.RoleAdmin}, {"member", crm.RoleMember}, {"admin", crm.RoleAdmin}, {"", crm.RoleMember}, {"owner", crm.RoleMember}, {"Admin", crm.RoleMember}} {
		caller := signIn(t, store, gina, crm.ParseRole(step.header))
		stored := value[string](t, pool, "SELECT role FROM workspace_user WHERE user_id = $1", caller.UserID)
		if caller.Role != step.want || stored != string(step.want) {
			t.Errorf("header %q: the caller is %q and the table says %q, want %q", step.header, caller.Role, stored, step.want)
		}
	}
}

func TestEmailHeldByAnotherAccount(t *testing.T) {
	t.Parallel()
	store, pool := openStore(t)
	known := recordedClaims(t)
	before := crmtest.Rows(t, pool)
	stranger := gina
	stranger.Email = strings.ToUpper(known.Email)
	if _, err := store.SignIn(t.Context(), stranger, crm.RoleAdmin); !errors.Is(err, crm.ErrEmailTaken) {
		t.Fatalf("a new person with the email of another = %v, want ErrEmailTaken", err)
	}
	if !maps.Equal(crmtest.Rows(t, pool), before) {
		t.Fatal("the refused person left something in the tables")
	}

	// An account an installation already had keeps its email as it was typed.
	if _, err := pool.Exec(t.Context(), "UPDATE users SET email = 'Owner@Aura-CRM.invalid' WHERE email = 'owner@aura-crm.invalid'"); err != nil {
		t.Fatal(err)
	}
	stranger.Email = "owner@aura-crm.invalid"
	if _, err := store.SignIn(t.Context(), stranger, crm.RoleAdmin); !errors.Is(err, crm.ErrEmailTaken) {
		t.Fatalf("a new person with another's email in other letters = %v, want ErrEmailTaken", err)
	}

	own := signIn(t, store, known, crm.RoleMember)
	renamed := known
	renamed.Name, renamed.Email = "Un Altro Nome", "owner@aura-crm.invalid"
	kept := signIn(t, store, renamed, crm.RoleMember)
	if kept.UserID != own.UserID || kept.Email != known.Email || kept.Name != renamed.Name {
		t.Fatalf("caller = %+v, want the same person with the old email and the new name", kept)
	}
	before = crmtest.Rows(t, pool)
	signIn(t, store, renamed, crm.RoleMember)
	if !maps.Equal(crmtest.Rows(t, pool), before) {
		t.Fatal("the kept email is written again at every call")
	}

	renamed.Email = "Nuovo@Aura-Misura.test"
	if moved := signIn(t, store, renamed, crm.RoleMember); moved.Email != "nuovo@aura-misura.test" {
		t.Fatalf("a free email was not taken: %+v", moved)
	}
}

// Two people whose first call names one email hold two locks, so only the table's own rule stops them.
func TestTwoNewPeopleWithOneEmail(t *testing.T) {
	store, pool := openStore(t)
	failures := make([]error, 8)
	var racing sync.WaitGroup
	for i := range failures {
		person := gina
		person.Subject = "race-" + string(rune('a'+i))
		racing.Go(func() { _, failures[i] = store.SignIn(t.Context(), person, crm.RoleMember) })
	}
	racing.Wait()
	refused := 0
	for _, err := range failures {
		if errors.Is(err, crm.ErrEmailTaken) {
			refused++
		} else if err != nil {
			t.Errorf("SignIn = %v, want nothing or ErrEmailTaken", err)
		}
	}
	if rows := value[int](t, pool, "SELECT count(*) FROM users WHERE email = $1", gina.Email); rows != 1 || refused != len(failures)-1 {
		t.Fatalf("%d users and %d refused, want 1 and %d", rows, refused, len(failures)-1)
	}
}

func TestSignInReadsOnly(t *testing.T) {
	t.Parallel()
	address := crmtest.RecordedDatabase(t)
	pool := crmtest.Open(t, address)
	first := signIn(t, crm.New(pool, crm.Options{}), gina, crm.RoleAdmin)
	rows := crmtest.Rows(t, pool)

	readOnly := crm.New(crmtest.Open(t, address+"&default_transaction_read_only=on"), crm.Options{})
	if second := signIn(t, readOnly, gina, crm.RoleAdmin); second != first {
		t.Errorf("the second call is %+v, the first was %+v", second, first)
	}
	if !maps.Equal(crmtest.Rows(t, pool), rows) {
		t.Error("the second call wrote")
	}
	if _, err := readOnly.SignIn(t.Context(), gina, crm.RoleMember); err == nil {
		t.Error("a new role on a database that takes no writes was signed in")
	}
}

func TestSignInWithoutAWorkspace(t *testing.T) {
	t.Parallel()
	address := crmtest.EmptyDatabase(t)
	if err := crmdb.Migrate(t.Context(), address); err != nil {
		t.Fatal(err)
	}
	pool := crmtest.Open(t, address)
	store := crm.New(pool, crm.Options{})
	if _, err := store.SignIn(t.Context(), gina, crm.RoleAdmin); !errors.Is(err, crm.ErrNoWorkspace) {
		t.Fatalf("SignIn = %v, want ErrNoWorkspace", err)
	}
	pool.Close()
	if _, err := store.SignIn(t.Context(), gina, crm.RoleAdmin); err == nil || errors.Is(err, crm.ErrNoWorkspace) || errors.Is(err, crm.ErrEmailTaken) {
		t.Fatalf("SignIn without a database = %v, want an error of its own", err)
	}
}

// A seat taken away by hand comes back, and nobody else's changes.
func TestSignInSeatsAgain(t *testing.T) {
	t.Parallel()
	store, pool := openStore(t)
	caller := signIn(t, store, gina, crm.RoleAdmin)
	if _, err := pool.Exec(t.Context(), "DELETE FROM workspace_user WHERE user_id = $1", caller.UserID); err != nil {
		t.Fatal(err)
	}
	if again := signIn(t, store, gina, crm.RoleAdmin); again != caller {
		t.Fatalf("caller = %+v, want %+v", again, caller)
	}
}

func TestAccount(t *testing.T) {
	t.Parallel()
	store, pool := openStore(t)
	caller := signIn(t, store, gina, crm.RoleMember)
	account, err := store.Account(t.Context(), caller)
	if err != nil {
		t.Fatal(err)
	}
	if account.User != (crm.AccountUser{ID: caller.UserID, Name: gina.Name, Email: gina.Email, Timezone: "UTC"}) {
		t.Errorf("user = %+v", account.User)
	}
	if account.Workspace.Role != "Membro" || slices.Contains(account.Workspace.Capabilities, "fields.manage") {
		t.Errorf("workspace = %+v, want a member's", account.Workspace)
	}
	members := account.Members
	if len(members) != value[int](t, pool, "SELECT count(*) + 1 FROM workspace_user") {
		t.Fatalf("%d colleagues, want everybody seated and the owner", len(members))
	}
	if members[len(members)-2].ID != caller.UserID || members[len(members)-1].Email != "owner@aura-crm.invalid" {
		t.Errorf("colleagues = %+v, want the newest and then the owner at the end", members)
	}
	pool.Close()
	if _, err := store.Account(t.Context(), caller); err == nil {
		t.Error("Account answers without a database")
	}
}

// The two services may share a database for a while, and take the same lock for the same person.
func TestSignInWaitsForThePersonsLock(t *testing.T) {
	store, pool := openStore(t)
	other, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Release()
	lock := "aura-identity " + gina.Issuer + " " + gina.Subject
	if _, err := other.Exec(t.Context(), "SELECT pg_advisory_lock(hashtextextended($1, 0))", lock); err != nil {
		t.Fatal(err)
	}
	impatient, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if _, err := store.SignIn(impatient, gina, crm.RoleMember); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("SignIn while another sign-in holds the lock = %v, want it to wait", err)
	}
	if _, err := other.Exec(t.Context(), "SELECT pg_advisory_unlock(hashtextextended($1, 0))", lock); err != nil {
		t.Fatal(err)
	}
	signIn(t, store, gina, crm.RoleMember)
}
