package arcadedb

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const resolverIdentity = "10000000-0000-0000-0000-000000000001"

type tenantHTTPRecorder struct {
	testing *testing.T
	server  *httptest.Server

	mu              sync.Mutex
	provisioned     map[string]bool
	databaseCalls   int
	userCalls       int
	schemaRequests  int // command and query requests, counted on arrival
	tenantUsers     map[string]string
	tenantPasswords map[string]string
	blockSchema     <-chan struct{}
	schemaStarted   chan<- struct{}
	existsFails     bool
	version         string   // what GET /api/v1/server answers; "" answers the floor itself
	versionUsers    []string // the Basic-auth user of each GET /api/v1/server
}

func newTenantHTTPRecorder(t *testing.T) *tenantHTTPRecorder {
	t.Helper()
	recorder := &tenantHTTPRecorder{
		testing: t, provisioned: make(map[string]bool),
		tenantUsers: make(map[string]string), tenantPasswords: make(map[string]string),
	}
	recorder.server = httptest.NewServer(http.HandlerFunc(recorder.serveHTTP))
	t.Cleanup(recorder.server.Close)
	return recorder
}

func (r *tenantHTTPRecorder) serveHTTP(w http.ResponseWriter, request *http.Request) {
	if strings.HasPrefix(request.URL.Path, "/api/v1/command/") ||
		strings.HasPrefix(request.URL.Path, "/api/v1/query/") {
		database := strings.TrimPrefix(request.URL.Path, "/api/v1/command/")
		database = strings.TrimPrefix(database, "/api/v1/query/")
		r.mu.Lock()
		r.schemaRequests++
		r.mu.Unlock()
		if r.blockSchema != nil {
			select {
			case r.schemaStarted <- struct{}{}:
			default:
			}
			<-r.blockSchema
		}
		user, password, _ := request.BasicAuth()
		r.mu.Lock()
		ready := r.provisioned[database]
		r.tenantUsers[database] = user
		r.tenantPasswords[database] = password
		r.mu.Unlock()
		if !ready {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "database does not exist"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": []any{}})
		return
	}
	if database, ok := strings.CutPrefix(request.URL.Path, "/api/v1/exists/"); ok {
		r.mu.Lock()
		exists, fails := r.provisioned[database], r.existsFails
		r.mu.Unlock()
		if fails {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "exists failed"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"result": exists})
		return
	}
	if request.URL.Path == "/api/v1/server" && request.Method == http.MethodGet {
		r.mu.Lock()
		user, _, _ := request.BasicAuth()
		r.versionUsers = append(r.versionUsers, user)
		answer := r.version
		r.mu.Unlock()
		if answer == "" {
			answer = "26.12.1 (build test)"
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"version": answer})
		return
	}
	if request.URL.Path != "/api/v1/server" {
		http.NotFound(w, request)
		return
	}
	user, _, _ := request.BasicAuth()
	if user != "root" {
		r.testing.Errorf("server command user = %q, want root", user)
	}
	var payload struct {
		Command string `json:"command"`
	}
	if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
		r.testing.Errorf("decode server command: %v", err)
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	r.mu.Lock()
	switch {
	case strings.HasPrefix(payload.Command, "create database "):
		database := strings.TrimPrefix(payload.Command, "create database ")
		r.provisioned[database] = true
		r.databaseCalls++
	case strings.HasPrefix(payload.Command, "create user "):
		r.userCalls++
	default:
		r.testing.Errorf("unexpected server command %q", payload.Command)
	}
	r.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{"result": []any{}})
}

func (r *tenantHTTPRecorder) counts() (int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.databaseCalls, r.userCalls
}

func (r *tenantHTTPRecorder) schemaRequestCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.schemaRequests
}

func (r *tenantHTTPRecorder) versionReads() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.versionUsers)
}

func (r *tenantHTTPRecorder) versionReaders() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.versionUsers)
}

func (r *tenantHTTPRecorder) config(database, user, password string) Config {
	return Config{BaseURL: r.server.URL, Database: database, User: user, Password: password}
}

func resolverCredentials() *TenantCredentials {
	return &TenantCredentials{secret: []byte(strings.Repeat("s", 32))}
}

func TestTenantClientsProvisionAndCacheAnIsolatedClient(t *testing.T) {
	recorder := newTenantHTTPRecorder(t)
	credentials := resolverCredentials()
	admin, err := New(recorder.config("admin", "root", "root-password"))
	if err != nil {
		t.Fatalf("admin client: %v", err)
	}
	resolver := NewTenantClients(
		recorder.config("template", "shared", "shared-password"), admin, nil, credentials,
	)

	first, err := resolver.For(t.Context(), resolverIdentity)
	if err != nil {
		t.Fatalf("For: %v", err)
	}
	database, _ := DatabaseFor(resolverIdentity)
	beforeDatabase, beforeUser := recorder.counts()
	second, err := resolver.For(t.Context(), resolverIdentity)
	if err != nil {
		t.Fatalf("cached For: %v", err)
	}
	afterDatabase, afterUser := recorder.counts()
	if first != second || beforeDatabase != 1 || beforeUser != 1 ||
		afterDatabase != beforeDatabase || afterUser != beforeUser {
		t.Fatalf("cache/provision counts = %p %p, before=(%d,%d) after=(%d,%d)",
			first, second, beforeDatabase, beforeUser, afterDatabase, afterUser)
	}
	recorder.mu.Lock()
	user := recorder.tenantUsers[database]
	password := recorder.tenantPasswords[database]
	recorder.mu.Unlock()
	if user != TenantUserFor(database) || password != credentials.PasswordFor(database) {
		t.Fatalf("tenant credential = %q/%q", user, password)
	}
}

func TestTenantClientsFailClosedWithoutIdentityOrProvisioner(t *testing.T) {
	recorder := newTenantHTTPRecorder(t)
	resolver := NewTenantClients(
		recorder.config("template", "shared", "shared-password"), nil, nil, resolverCredentials(),
	)
	if _, err := resolver.For(t.Context(), ""); err == nil {
		t.Fatal("empty identity accepted")
	}
	if _, err := resolver.For(t.Context(), resolverIdentity); err == nil {
		t.Fatal("unprovisioned tenant accepted without an admin")
	}
	if databaseCalls, userCalls := recorder.counts(); databaseCalls != 0 || userCalls != 0 {
		t.Fatalf("unexpected provisioning: database=%d user=%d", databaseCalls, userCalls)
	}
}

func TestTenantClientsUseAPreprovisionedDatabaseWithoutAdmin(t *testing.T) {
	recorder := newTenantHTTPRecorder(t)
	database, _ := DatabaseFor(resolverIdentity)
	recorder.provisioned[database] = true
	resolver := NewTenantClients(
		recorder.config("template", "shared", "shared-password"), nil, nil, resolverCredentials(),
	)
	if _, err := resolver.For(t.Context(), resolverIdentity); err != nil {
		t.Fatalf("For preprovisioned tenant: %v", err)
	}
	if databaseCalls, userCalls := recorder.counts(); databaseCalls != 0 || userCalls != 0 {
		t.Fatalf("unexpected provisioning: database=%d user=%d", databaseCalls, userCalls)
	}
}

func TestTenantClientsRefuseSharedCredentials(t *testing.T) {
	recorder := newTenantHTTPRecorder(t)
	resolver := NewTenantClients(
		recorder.config("template", "shared", "shared-password"), nil, nil, nil,
	)
	if _, err := resolver.For(t.Context(), resolverIdentity); err == nil ||
		!strings.Contains(err.Error(), "tenant credentials") {
		t.Fatalf("missing credential error = %v", err)
	}
}

func TestTenantClientsCoalesceConcurrentColdStarts(t *testing.T) {
	recorder := newTenantHTTPRecorder(t)
	admin, err := New(recorder.config("admin", "root", "root-password"))
	if err != nil {
		t.Fatalf("admin client: %v", err)
	}
	resolver := NewTenantClients(
		recorder.config("template", "shared", "shared-password"), admin, nil, resolverCredentials(),
	)

	const callers = 12
	start := make(chan struct{})
	errors := make(chan error, callers)
	var wait sync.WaitGroup
	for range callers {
		wait.Go(func() {
			<-start
			_, err := resolver.For(context.Background(), resolverIdentity)
			errors <- err
		})
	}
	close(start)
	wait.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatalf("concurrent For: %v", err)
		}
	}
	if databaseCalls, userCalls := recorder.counts(); databaseCalls != 1 || userCalls != 1 {
		t.Fatalf("provisioning counts = database=%d user=%d", databaseCalls, userCalls)
	}
}

func TestTenantClientsWaitingCallerHonorsContext(t *testing.T) {
	recorder := newTenantHTTPRecorder(t)
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	recorder.blockSchema = release
	recorder.schemaStarted = started
	resolver := NewTenantClients(
		recorder.config("template", "shared", "shared-password"), nil, nil, resolverCredentials(),
	)
	firstDone := make(chan error, 1)
	go func() {
		_, err := resolver.For(context.Background(), resolverIdentity)
		firstDone <- err
	}()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := resolver.For(ctx, resolverIdentity); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting For error = %v", err)
	}
	close(release)
	if err := <-firstDone; err == nil {
		t.Fatal("unprovisioned first call unexpectedly succeeded")
	}
}

// A caller that gives up must not abort the open it started. The readiness probe's 2 s budget
// cancelled the schema DDL of a cold ArcadeDB half-way, nothing was cached, and every probe
// after it started again from the first statement: 6.5 minutes unready after a lab VM reboot,
// long enough for compose to leave caddy Created (measured 2026-10-28 and 2026-10-29).
func TestTenantClientsOpenOutlivesACallerThatGivesUp(t *testing.T) {
	database, _ := DatabaseFor(resolverIdentity)
	uninterrupted := newTenantHTTPRecorder(t)
	uninterrupted.provisioned[database] = true
	if _, err := NewTenantClients(
		uninterrupted.config("template", "shared", "shared-password"), nil, nil, resolverCredentials(),
	).For(t.Context(), resolverIdentity); err != nil {
		t.Fatalf("uninterrupted For: %v", err)
	}

	recorder := newTenantHTTPRecorder(t)
	recorder.provisioned[database] = true
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	recorder.blockSchema = release
	recorder.schemaStarted = started
	resolver := NewTenantClients(
		recorder.config("template", "shared", "shared-password"), nil, nil, resolverCredentials(),
	)
	ctx, giveUp := context.WithCancel(t.Context())
	gaveUp := make(chan error, 1)
	go func() {
		_, err := resolver.For(ctx, resolverIdentity)
		gaveUp <- err
	}()
	<-started
	giveUp()
	if err := <-gaveUp; err == nil {
		t.Fatal("For succeeded although its caller gave up mid-schema")
	}
	close(release)

	if _, err := resolver.For(t.Context(), resolverIdentity); err != nil {
		t.Fatalf("For after the open finished: %v", err)
	}
	if got, want := recorder.schemaRequestCount(), uninterrupted.schemaRequestCount(); got != want {
		t.Fatalf("schema requests = %d, want the %d of one uninterrupted open", got, want)
	}
}

// A second resolver in the same process waits for the first one's open of the same database
// (tenant_schema_race_live_test.go measures why), and gives up when its context does.
func TestIndependentResolverWaitsAndHonorsContext(t *testing.T) {
	recorder := newTenantHTTPRecorder(t)
	release := make(chan struct{})
	started := make(chan struct{}, 2)
	recorder.blockSchema = release
	recorder.schemaStarted = started
	first := NewTenantClients(
		recorder.config("template", "shared", "shared-password"), nil, nil, resolverCredentials(),
	)
	second := NewTenantClients(
		recorder.config("template", "shared", "shared-password"), nil, nil, resolverCredentials(),
	)
	firstDone := make(chan error, 1)
	go func() {
		_, err := first.For(context.Background(), resolverIdentity)
		firstDone <- err
	}()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := second.For(ctx, resolverIdentity)
	secondReachedSchema := len(started) > 0
	close(release)
	<-firstDone
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second resolver's For error = %v, want it to wait and give up", err)
	}
	if secondReachedSchema {
		t.Fatal("the second resolver ran schema DDL while the first was still running it")
	}
}

func TestTenantClientsExistingNeverProvisions(t *testing.T) {
	recorder := newTenantHTTPRecorder(t)
	admin, err := New(recorder.config("admin", "root", "root-password"))
	if err != nil {
		t.Fatalf("admin client: %v", err)
	}
	resolver := NewTenantClients(
		recorder.config("template", "shared", "shared-password"), admin, nil, resolverCredentials(),
	)

	if client, ok, err := resolver.Existing(t.Context(), resolverIdentity); err != nil || ok || client != nil {
		t.Fatalf("Existing without memory = %v, %v, %v; want nil, false, nil", client, ok, err)
	}
	database, _ := DatabaseFor(resolverIdentity)
	recorder.mu.Lock()
	recorder.provisioned[database] = true
	recorder.mu.Unlock()
	if client, ok, err := resolver.Existing(t.Context(), resolverIdentity); err != nil || !ok || client == nil {
		t.Fatalf("Existing with memory = %v, %v, %v; want its client", client, ok, err)
	}
	if databaseCalls, userCalls := recorder.counts(); databaseCalls != 0 || userCalls != 0 {
		t.Fatalf("Existing provisioned: database=%d user=%d", databaseCalls, userCalls)
	}
}

func TestTenantClientsExistingFailsClosed(t *testing.T) {
	recorder := newTenantHTTPRecorder(t)
	admin, err := New(recorder.config("admin", "root", "root-password"))
	if err != nil {
		t.Fatalf("admin client: %v", err)
	}
	withAdmin := NewTenantClients(
		recorder.config("template", "shared", "shared-password"), admin, nil, resolverCredentials(),
	)
	if _, _, err := withAdmin.Existing(t.Context(), ""); err == nil {
		t.Fatal("empty identity accepted")
	}
	recorder.mu.Lock()
	recorder.existsFails = true
	recorder.mu.Unlock()
	if _, ok, err := withAdmin.Existing(t.Context(), resolverIdentity); err == nil || ok {
		t.Fatalf("unreadable existence = %v, %v; want an error", ok, err)
	}

	withoutAdmin := NewTenantClients(
		recorder.config("template", "shared", "shared-password"), nil, nil, resolverCredentials(),
	)
	if _, ok, err := withoutAdmin.Existing(t.Context(), resolverIdentity); err == nil || ok {
		t.Fatalf("unprovisioned tenant without an admin = %v, %v; want an error", ok, err)
	}
	if databaseCalls, userCalls := recorder.counts(); databaseCalls != 0 || userCalls != 0 {
		t.Fatalf("Existing provisioned: database=%d user=%d", databaseCalls, userCalls)
	}
}

func TestTenantAlreadyExistsClassification(t *testing.T) {
	if !tenantAlreadyExists(errors.New("User ALREADY EXISTS")) {
		t.Fatal("already-exists error not recognized")
	}
	if tenantAlreadyExists(nil) || tenantAlreadyExists(errors.New("permission denied")) {
		t.Fatal("unrelated error recognized as already-exists")
	}
}

// A server below the floor is refused before anything is provisioned on it, and the refusal
// is not cached: an upgraded server is accepted without a restart. 26.11.1 is the release a
// host still runs when its ArcadeDB was not recreated with the new binary.
func TestTenantClientsRefuseAServerBelowTheFloor(t *testing.T) {
	recorder := newTenantHTTPRecorder(t)
	recorder.version = "26.11.1 (build a3a5d124572608412aa187f9c4b290e071699473/1793826579842/main)"
	admin, err := New(recorder.config("admin", "root", "root-password"))
	if err != nil {
		t.Fatalf("admin client: %v", err)
	}
	resolver := NewTenantClients(recorder.config("template", "shared", "shared-password"), admin, nil, resolverCredentials())

	for range 2 {
		if _, err := resolver.For(t.Context(), resolverIdentity); err == nil || !strings.Contains(err.Error(), "26.12.1") {
			t.Fatalf("For on 26.11.1 = %v, want the version floor refusal", err)
		}
	}
	if databases, users := recorder.counts(); databases != 0 || users != 0 {
		t.Fatalf("a refused server got %d databases and %d users", databases, users)
	}
	if reads := recorder.versionReads(); reads != 2 {
		t.Fatalf("version reads = %d, want the refusal re-checked on every call", reads)
	}

	recorder.mu.Lock()
	recorder.version = "26.12.1"
	recorder.mu.Unlock()
	if _, err := resolver.For(t.Context(), resolverIdentity); err != nil {
		t.Fatalf("For after the upgrade: %v", err)
	}
}

// The floor is read once per resolver, not once per identity or per call, and by the one
// credential that can answer: the admin's when there is one (an unprovisioned tenant's own
// bind would be refused and counted against it), the tenant's own otherwise.
func TestTenantClientsVerifyTheServerOnce(t *testing.T) {
	identities := []string{resolverIdentity, "10000000-0000-0000-0000-000000000002", resolverIdentity}
	firstDatabase, _ := DatabaseFor(resolverIdentity)
	cases := map[string]struct {
		admin      bool
		version    string
		wantReader string
		wantRefuse bool
	}{
		"with an admin":                {admin: true, wantReader: "root"},
		"without an admin":             {wantReader: TenantUserFor(firstDatabase)},
		"without an admin below floor": {version: "26.9.1", wantReader: TenantUserFor(firstDatabase), wantRefuse: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			recorder := newTenantHTTPRecorder(t)
			recorder.version = tc.version
			var admin *Client
			if tc.admin {
				var err error
				if admin, err = New(recorder.config("admin", "root", "root-password")); err != nil {
					t.Fatalf("admin client: %v", err)
				}
			} else {
				for _, identity := range identities {
					database, _ := DatabaseFor(identity)
					recorder.provisioned[database] = true
				}
			}
			resolver := NewTenantClients(recorder.config("template", "shared", "shared-password"), admin, nil, resolverCredentials())
			if tc.wantRefuse {
				if _, err := resolver.For(t.Context(), resolverIdentity); err == nil || !strings.Contains(err.Error(), "26.12.1") {
					t.Fatalf("For on %s = %v, want the version floor refusal", tc.version, err)
				}
			} else {
				for _, identity := range identities {
					if _, err := resolver.For(t.Context(), identity); err != nil {
						t.Fatalf("For(%s): %v", identity, err)
					}
				}
			}
			if readers := recorder.versionReaders(); !slices.Equal(readers, []string{tc.wantReader}) {
				t.Fatalf("version read by %q, want exactly one read by %q", readers, tc.wantReader)
			}
		})
	}
}
