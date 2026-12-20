//go:build db_integration

package agui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/identityctx"
)

// heldNotice seeds a person, their task in Rome and one notice held for eight hours.
func heldNotice(t *testing.T, ctx context.Context, pool *pgxpool.Pool) (person, noticeID string) {
	t.Helper()
	person = uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES ($1, $2, 'user')`, person, "quiet-api-"+person[:8]); err != nil {
		t.Fatalf("seed identity: %v", err)
	}
	store := cron.New(pool)
	spec, err := cron.ParseSchedule(string(cron.KindEvery), "", cron.MinScheduleEveryMinutes, time.Time{}, "Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateTask(ctx, cron.CreateTaskParams{
		Kind: cron.KindMailAlert, Spec: spec, Payload: []byte(`{"text":"Posta importante"}`),
		NextRunAt: time.Now().Add(time.Hour), NotifyRoute: string(cron.RouteStdout), IdentityID: person,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM aura.scheduler_tasks WHERE id = $1`, task.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM aura.identities WHERE id = $1`, person)
	})
	runID := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO aura.agent_job_runs (id, task_id, status, identity_id, task_kind) SELECT $1::uuid, id, 'completed', identity_id, kind FROM aura.scheduler_tasks WHERE id = $2`, runID, task.ID); err != nil {
		t.Fatalf("seed run: %v", err)
	}
	row, err := store.InsertPendingNotification(ctx, cron.InsertPendingNotificationParams{
		RunID: runID, NotifyRoute: string(cron.RouteStdout), Body: "📬 Gmail · Bob — Perché", IdentityID: person,
		NotifyAfter: time.Now().Add(8 * time.Hour), Status: "pending",
	})
	if err != nil {
		t.Fatalf("seed held notice: %v", err)
	}
	return person, row.ID
}

// Through the route: a moved window re-stamps the held notice to the new end, and "off" makes it
// due now.
func TestQuietHoursAPIMovesTheHeldNotices(t *testing.T) {
	pool := migratedPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	person, notice := heldNotice(t, ctx, pool)
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(&scriptedRunner{}, nil, ServerConfig{})
	s.SetQuietHours(cron.QuietHours{Store: cron.New(pool), Zone: func(context.Context, string) *time.Location { return rome }})
	put := func(body string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/api/quiet-hours", strings.NewReader(body))
		rec := httptest.NewRecorder()
		s.Mux().ServeHTTP(rec, req.WithContext(identityctx.WithIdentityID(req.Context(), person)))
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT %s = %d %s", body, rec.Code, rec.Body)
		}
	}
	heldUntil := func() time.Time {
		t.Helper()
		var at time.Time
		if err := pool.QueryRow(ctx, `SELECT notify_after FROM aura.pending_notifications WHERE id = $1`, notice).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at.UTC()
	}

	now := time.Now().In(rome)
	start, end := now.Add(-time.Minute).Format("15:04"), now.Add(20*time.Minute).Format("15:04")
	put(`{"start":"` + start + `","end":"` + end + `"}`)
	window, err := cron.ParseQuietWindow(start, end)
	if err != nil {
		t.Fatal(err)
	}
	endAt := time.Date(now.Year(), now.Month(), now.Day(), window.End/60, window.End%60, 0, 0, rome)
	if endAt.Before(now) {
		endAt = endAt.AddDate(0, 0, 1)
	}
	if got := heldUntil(); !got.Equal(endAt.UTC()) {
		t.Fatalf("after moving the window the notice waits until %s, want %s", got, endAt.UTC())
	}

	put(`{}`)
	if got := heldUntil(); got.After(time.Now()) {
		t.Fatalf("after turning it off the notice still waits until %s", got)
	}
}
