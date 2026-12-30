//go:build db_integration

package activity

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

func (s *approvalSeed) job(owner, status string, at time.Time, payload map[string]any, ended ...time.Time) {
	s.t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		s.t.Fatal(err)
	}
	var completed *time.Time
	switch {
	case len(ended) > 0:
		completed = &ended[0]
	case status == "succeeded" || status == "failed":
		completed = &at
	}
	s.exec(owner, `INSERT INTO aura.ingestion_jobs (identity_id, job_type, status, idempotency_key, payload, created_at, completed_at)
		VALUES ($1, 'swarm_delegation', $2, $3, $4, $5, $6)`, owner, status, uuid.NewString(), raw, at, completed)
}

func TestActivityJobsAreTheCallersOwn(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := context.Background()
	seed := &approvalSeed{t: t, ctx: ctx, pool: pool, store: toolapprovals.NewStore(pool)}
	a, b := pgtest.SeedIdentity(t, pool, "jobs-a"), pgtest.SeedIdentity(t, pool, "jobs-b")
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, loc)
	today, yesterday := Days(now, loc)
	conv, convB := seed.conversation(a), seed.conversation(b)
	title := `«Prezzi» ✉ 🧪 "400€"`
	payload := func(key, child string, index int, extra map[string]any) map[string]any {
		p := map[string]any{"fanout_key": key, "child_id": child, "goal_index": index, "conversation_id": conv,
			"goal": "cerca " + child, "resume": map[string]any{"history": []any{"long"}}}
		for k, v := range extra {
			p[k] = v
		}
		return p
	}
	old := yesterday.From.AddDate(0, 0, -3)
	seed.job(a, "running", old, payload("f-old", "w2", 1, map[string]any{"title": "\n\t " + title + " \n"}))
	seed.job(a, "succeeded", old, payload("f-old", "w1", 0, map[string]any{"title": "\n\t " + title + " \n"}))
	seed.job(a, "failed", today.From.Add(time.Hour), payload("f-notitle", "w3", 0, map[string]any{"goal": strings.Repeat("🧪", 70), "title": 12}))
	seed.job(a, "succeeded", yesterday.From.Add(time.Hour), payload("f-done", "w4", 0, map[string]any{"title": " \n\t", "goal": "\n\t cerca w4 \n"}))
	seed.job(a, "succeeded", old, payload("f-long-gone", "w5", 0, nil))
	seed.job(a, "succeeded", old, payload("f-late", "w9", 0, nil), today.From.Add(2*time.Hour))
	seed.job(a, "succeeded", old, payload("f-late", "w10", 1, nil), old)
	inB := map[string]any{"conversation_id": convB}
	seed.job(b, "running", today.From.Add(time.Hour), payload("f-b", "w7", 0, inB))
	seed.job(b, "running", old, payload("f-old", "w8", 0, inB)) // the same key under another owner
	// A job of a chat that is gone, or that is another person's, is not listed.
	seed.job(a, "running", today.From, payload("f-gone", "w11", 0, map[string]any{"conversation_id": uuid.NewString()}))
	seed.job(a, "running", today.From, payload("f-theirs", "w12", 0, inB))

	reader := Reader{
		Scheduler: cron.New(pool), Approvals: seed.store, Jobs: documents.NewPostgresIngestionJobStore(pool),
		Zone: func(context.Context, string) *time.Location { return loc }, Now: func() time.Time { return now },
	}
	snap, err := reader.Snapshot(ctx, a)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	rows := snap.Days[0].Rows
	if len(rows) != 3 || rows[0].ID != "f-late" || rows[1].ID != "f-notitle" || rows[2].ID != "f-old" {
		t.Fatalf("today = %+v", rows)
	}
	if !rows[0].At.Equal(today.From.Add(2*time.Hour)) || rows[0].Status != "done" {
		t.Errorf("a job begun days ago that ended today = %+v", rows[0])
	}
	rows = rows[1:]
	if rows[0].Title != strings.Repeat("🧪", 60) || rows[0].Status != "failed" {
		t.Errorf("untitled row = %q %s, want 60 runes of the goal", rows[0].Title, rows[0].Status)
	}
	if rows[1].Title != title || rows[1].Status != "running" || rows[1].ConversationID != conv ||
		!slices.Equal(rows[1].Children, []string{"w1", "w2"}) {
		t.Errorf("old running row = %+v, want its two workers in goal order", rows[1])
	}
	if got := snap.Days[1].Rows; len(got) != 1 || got[0].ID != "f-done" || got[0].Title != "cerca w4" {
		t.Errorf("yesterday = %+v", got)
	}
}
