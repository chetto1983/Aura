//go:build crm_oracle && db_integration

package crmserver_test

import (
	"net"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
	"github.com/chetto1983/aura/internal/testenv"
)

// TestTheWayBack is run by scripts/crm_oracle.sh back, with Relaticle running on its own database and
// the Go service made but not started, both on one address.
func TestTheWayBack(t *testing.T) {
	base := testenv.Require(t, "AURA_CRM_ORACLE_BASE_URL")
	relaticle, service := testenv.Require(t, "AURA_CRM_ORACLE_CONTAINER"), testenv.Require(t, "AURA_CRM_ORACLE_GO_CONTAINER")
	database := testenv.Require(t, "AURA_CRM_ORACLE_DB_URL")
	pool := crmtest.Open(t, database)
	s := newService(t, testenv.Require(t, "AURA_CRM_ORACLE_ISSUER"), base+"/mcp")
	s.url = base
	listenForKeys(t, s, testenv.Require(t, "AURA_CRM_ORACLE_LISTEN"))
	s.meet(t, "old", map[string]any{"sub": "0a000000-0000-4000-8000-000000000001", "email": "olga@aura-misura.test", "name": "Olga Prima"})
	s.meet(t, "new", map[string]any{"sub": "0b000000-0000-4000-8000-000000000002", "email": "nino@aura-misura.test", "name": "Nino D'Àvila"})

	metByRelaticle := waitForAccount(t, s, "old", "admin")
	structure, rows := crmtest.ReadStructure(t, pool), crmtest.Rows(t, pool)

	swap(t, relaticle, service, base+"/health")
	if !reflect.DeepEqual(crmtest.ReadStructure(t, pool), structure) || !reflect.DeepEqual(crmtest.Rows(t, pool), rows) {
		t.Error("the Go service changed Relaticle's tables by starting on them")
	}
	if known := waitForAccount(t, s, "old", "admin"); !reflect.DeepEqual(known, metByRelaticle) {
		t.Errorf("the Go service says %+v, Relaticle said %+v", known, metByRelaticle)
	}
	metByGo := waitForAccount(t, s, "new", "admin")
	t.Logf("memory of the Go service: %s", docker(t, "stats", "--no-stream", "--format", "{{.MemUsage}}", service))
	if tokens := tokensOf(t, pool, metByGo.User.ID); tokens != 0 {
		t.Fatalf("the person the Go service met already has %d of Relaticle's tokens", tokens)
	}

	swap(t, service, relaticle, base+"/up")
	back := waitForAccount(t, s, "new", "admin")
	if !reflect.DeepEqual(back, metByGo) || back.User.Name != "Nino D'Àvila" {
		t.Errorf("Relaticle says %+v, the Go service said %+v", back, metByGo)
	}
	t.Logf("Relaticle signs in %q, met by the Go service, as %s", back.User.Name, back.User.ID)
	if tokens := tokensOf(t, pool, metByGo.User.ID); tokens != 1 {
		t.Errorf("Relaticle made %d tokens for them, want 1", tokens)
	}
	if member := waitForAccount(t, s, "new", "member"); member.Workspace.Role != "Membro" {
		t.Errorf("Relaticle does not change the role of the person the Go service seated: %+v", member.Workspace)
	}
	if old := waitForAccount(t, s, "old", "admin"); old.User != metByRelaticle.User {
		t.Errorf("Relaticle says %+v, and said %+v", old.User, metByRelaticle.User)
	}

	// Each leaves Relaticle up, for the one after it.
	t.Run("records", func(t *testing.T) {
		theRecordsComeBack(t, s, pool, database, relaticle, service, base, "create-", "link-", "update-", "upsert-", "delete-")
	})
	t.Run("files", func(t *testing.T) { theFilesComeBack(t, s, pool, relaticle, service, base) })
	// Apart from the records: these change the fields the others are about. With it the whole run is longer
	// than 25 minutes, so it is asked for.
	t.Run("files and settings", func(t *testing.T) {
		if os.Getenv("AURA_CRM_ORACLE_SETTINGS") != "1" {
			t.Skip("AURA_CRM_ORACLE_SETTINGS is not 1")
		}
		theRecordsComeBack(t, s, pool, database, relaticle, service, base, "files-", "settings-")
	})
}

func listenForKeys(t *testing.T, s *service, address string) {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: s.issuer, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
}

// waitForAccount waits out a 503: Docker Desktop takes a moment to forward the port of the keys.
func waitForAccount(t *testing.T, s *service, person, role string) crm.Account {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		status, body, account := s.whoAmI(t, person, role)
		if status == http.StatusOK && account.User.ID != "" {
			return account
		}
		if status != http.StatusServiceUnavailable || time.Now().After(deadline) {
			t.Fatalf("%s: %d %s", person, status, body)
		}
		time.Sleep(time.Second)
	}
}

func swap(t *testing.T, stop, start, health string) {
	t.Helper()
	docker(t, "stop", stop)
	docker(t, "start", start)
	deadline := time.Now().Add(2 * time.Minute)
	for {
		response, err := http.Get(health)
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s does not answer at %s: %v", start, health, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func tokensOf(t *testing.T, pool *pgxpool.Pool, user string) int {
	t.Helper()
	var tokens int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM personal_access_tokens WHERE tokenable_id = $1", user).Scan(&tokens); err != nil {
		t.Fatal(err)
	}
	return tokens
}
