//go:build db_integration

package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/board"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/mailfollow"
	"github.com/chetto1983/aura/internal/proposals"
)

// Two first openings at once, on the real tables: both are answered, one task is left, and it is due.
func TestTwoFirstOpeningsScheduleOneTask(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := t.Context()
	owner := pgtest.SeedIdentity(t, pool, "proposals-opening")
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM aura.scheduler_tasks WHERE identity_id = $1`, owner)
	})
	page := newProposalsPage(&chatEnv{pool: pool, cfg: &config.Config{Timezone: "Europe/Rome"}})
	if _, err := page.Read(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if tasks, err := cron.New(pool).ListLiveTasksOfKind(ctx, owner, cron.KindProposals); err != nil || len(tasks) != 0 {
		t.Fatalf("without agent.run: tasks = %+v, %v", tasks, err)
	}
	if err := identity.New(pool).GrantCapability(ctx, owner, identity.CapAgentRun); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if items, err := page.Read(ctx, owner); err != nil || len(items) != 0 {
				t.Errorf("items = %+v, %v", items, err)
			}
		})
	}
	wg.Wait()
	tasks, err := cron.New(pool).ListLiveTasksOfKind(ctx, owner, cron.KindProposals)
	// The person has no profile, so the hours are the deployment's.
	if err != nil || len(tasks) != 1 || tasks[0].NextRunAt.After(time.Now()) || tasks[0].TZ != "Europe/Rome" {
		t.Fatalf("tasks = %+v, %v", tasks, err)
	}
}

func TestTheLooksFactsAreThePersonsOwn(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := t.Context()
	owner, other := pgtest.SeedIdentity(t, pool, "proposals-facts"), pgtest.SeedIdentity(t, pool, "proposals-facts-other")
	due := time.Now().Add(time.Hour)
	if _, err := board.New(pool).AddCard(ctx, owner, board.NewCard{Label: "Chiamare", DueAt: &due}, board.SourceCockpit, board.ActorOperator); err != nil {
		t.Fatal(err)
	}
	follows := mailfollow.NewStore(pool)
	follow, err := follows.Upsert(ctx, owner, mailfollow.Follow{
		Account: "a", ThreadID: "t", AnchorID: "m", Counterpart: "Ada", Subject: "Ricambi",
		AnchorAt: due, LineAt: due, Deadline: due, Origin: uuid.NewString(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := follows.Transition(ctx, owner, follow.ID, mailfollow.StateOpen, mailfollow.StateExpired, time.Time{}, time.Time{}); err != nil || !ok {
		t.Fatalf("expire: %v, %v", ok, err)
	}
	look := proposalsHandler(&chatEnv{pool: pool, cfg: &config.Config{}}, handlers.AgentDeps{})
	facts, err := look.Facts(ctx, owner, proposals.Page{Gone: []string{"Posso chiudere"}})
	if err != nil || !strings.Contains(facts, "Chiamare") || !strings.Contains(facts, "- Ada: Ricambi") || !strings.Contains(facts, "- Posso chiudere") {
		t.Fatalf("facts = %q, %v", facts, err)
	}
	if facts, err := look.Facts(ctx, other, proposals.Page{}); err != nil || facts != "Nothing." {
		t.Fatalf("the other's facts = %q, %v", facts, err)
	}
}
