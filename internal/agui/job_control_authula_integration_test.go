//go:build db_integration

package agui

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/chetto1983/aura/internal/swarm"
	"github.com/chetto1983/aura/internal/testenv"
	"github.com/chetto1983/aura/internal/webauth"
	"github.com/google/uuid"
)

func TestStopJobWithRealAuthulaCookies(t *testing.T) {
	pool := migratedPool(t)
	ctx := ownerCtx()
	provider, err := webauth.New(webauth.Config{
		DSN:            testenv.Require(t, "AURA_DB_URL"),
		Secret:         "00000000000000000000000000000000000000000000000000000000000000a1",
		TrustedOrigins: []string{"https://127.0.0.1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := provider.Close(); err != nil {
			t.Error(err)
		}
	})
	linker := webauth.NewIdentityLinker(pool)
	foreignID := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO aura.identities (id,name,kind) VALUES ($1,$2,'user')`, foreignID, "job-auth-"+foreignID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ownerCtx(), `DELETE FROM aura.identities WHERE id=$1`, foreignID) })

	mintCookie := func(identityID string) *http.Cookie {
		t.Helper()
		core := provider.CoreServices()
		user, err := core.UserService.Create(ctx, "job-control-test", uuid.NewString()+"@aura.local", true, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(ownerCtx(), `DELETE FROM aura.identity_auth_links WHERE authula_user_id=$1`, user.ID)
			_ = core.UserService.Delete(context.Background(), user.ID)
		})
		if err := linker.LinkOperator(ctx, identityID, user.ID); err != nil {
			t.Fatal(err)
		}
		token, err := core.TokenService.Generate()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := core.SessionService.Create(ctx, user.ID, core.TokenService.Hash(token), nil, nil, time.Hour); err != nil {
			t.Fatal(err)
		}
		return &http.Cookie{Name: webauth.SessionCookieName, Value: token, Secure: true, HttpOnly: true, Path: "/"}
	}
	ownerCookie, foreignCookie := mintCookie(localIdentityID), mintCookie(foreignID)
	convStore := conversations.New(pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
	conv := seedConversation(t, convStore, pool, nil)
	s := NewServer(&scriptedRunner{}, convStore, ServerConfig{})
	s.runs = NewRunRegistry(ServerConfig{})
	t.Cleanup(s.runs.Close)
	inbox := steer.NewPostgresStore(pool, steer.Config{MaxBytes: 64})
	s.SetSteerInbox(inbox)
	s.SetOperationRegistry(idempotency.New(pool, idempotency.Config{}))
	jobs := documents.NewPostgresIngestionJobStore(pool)
	s.SetJobControls(swarm.JobControls{Pool: pool, Jobs: jobs, Pauses: askuser.New(pool)}, func(context.Context, string) *time.Location { return time.UTC })
	workerCtx, cancel := context.WithCancel(ctx)
	t.Cleanup(cancel)
	var stops atomic.Int32
	control, err := s.runs.StartWorker(ctx, agent.WorkerControlParams{
		ConversationID: conv, ChildID: "auth-running", SteerEnabled: true, Cancel: cancel,
		Stop: func() { stops.Add(1); cancel() },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = control.Finish() })
	job := "f-" + conv
	for child, goal := range map[string]string{"auth-running": "one", "auth-queued": "two"} {
		row, err := jobs.Create(ctx, documents.CreateIngestionJobRequest{
			IdentityID: localIdentityID, JobType: "swarm_delegation", Status: "queued", MaxAttempts: 3,
			IdempotencyKey: child + conv,
			Payload:        map[string]any{"conversation_id": conv, "child_id": child, "goal": goal, "title": "Prezzi", "fanout_key": job},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			seedAsOwner(t, pool, localIdentityID, `DELETE FROM aura.ingestion_jobs WHERE id=$1`, row.ID)
		})
	}
	t.Cleanup(func() {
		seedAsOwner(t, pool, localIdentityID, `DELETE FROM aura.steer_queue WHERE conversation_id=$1`, conv)
	})
	states := func() []string {
		t.Helper()
		workers, err := jobs.ChatDelegationWorkers(ctx, localIdentityID, conv, job)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, len(workers))
		for i, worker := range workers {
			got[i] = worker.Status
		}
		return got
	}
	validator := webauth.NewValidator(provider, linker)
	server := httptest.NewTLSServer(RequireAuth(s.Mux(), AuthDeps{
		SecretConfigured: true, Identities: storeChecker{store: identity.New(pool)},
		SessionValidator: func(r *http.Request) (string, bool) { id, err := validator.Validate(r); return id, err == nil },
	}))
	t.Cleanup(server.Close)
	stop := func(cookie *http.Cookie, key string) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, server.URL+"/api/conversations/"+conv+"/jobs/"+job+"/stop", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(cookie)
		// The operation registry is durable: one conversation per run keeps the replays within a run.
		req.Header.Set("Idempotency-Key", key+"-"+conv)
		// A client assertion cannot override the principal from its real session.
		req.Header.Set("X-Aura-Identity", localIdentityID)
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		_, _ = io.Copy(io.Discard, response.Body)
		return response.StatusCode
	}
	if status := stop(foreignCookie, "foreign"); status != http.StatusNotFound {
		t.Fatalf("another person's stop: %d, want 404", status)
	}
	if status := stop(&http.Cookie{Name: webauth.SessionCookieName, Value: "invalid-session"}, "invalid"); status != http.StatusUnauthorized {
		t.Fatalf("a stop with no session: %d, want 401", status)
	}
	if got := states(); stops.Load() != 0 || !slices.Equal(got, []string{"queued", "queued"}) {
		t.Fatalf("a stop that was refused did something: %v, %d interrupted", got, stops.Load())
	}
	// Pressed, its answer lost and asked again, then pressed once more.
	for _, key := range []string{"press", "press", "again"} {
		if status := stop(ownerCookie, key); status != http.StatusOK {
			t.Fatalf("the owner's stop: %d", status)
		}
	}
	if got := states(); stops.Load() == 0 || workerCtx.Err() == nil || !slices.Equal(got, []string{"canceled", "canceled"}) {
		t.Fatalf("the owner's stop left %v, %d interrupted", got, stops.Load())
	}
}
