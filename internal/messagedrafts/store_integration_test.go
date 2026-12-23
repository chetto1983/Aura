//go:build db_integration

package messagedrafts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/dbtest"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/testenv"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func draftTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	password := testenv.Require(t, "POSTGRES_PASSWORD")
	migrateURL := dbtest.MigrateURL(t, testenv.Require(t, "AURA_DB_MIGRATE_URL"))
	appURL := testenv.Require(t, "AURA_DB_URL")
	host, port := os.Getenv("PGHOST"), os.Getenv("PGPORT")
	if host == "" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = "5432"
	}
	bootstrap := fmt.Sprintf("postgres://aura:%s@%s:%s/aura?sslmode=disable", password, host, port)
	if err := db.EnsureRoles(ctx, bootstrap, password); err != nil {
		t.Fatal("ensure database roles failed")
	}
	if _, err := db.Migrate(ctx, migrateURL); err != nil {
		t.Fatalf("apply migrations failed: %v", err)
	}
	pool, err := pgxpool.New(ctx, appURL)
	if err != nil {
		t.Fatal("open app pool failed")
	}
	t.Cleanup(pool.Close)
	return pool
}

func draftTestIdentity(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := pool.Exec(context.Background(), `INSERT INTO aura.identities(id,name,kind) VALUES($1,$2,'user')`, id, "draft-test-"+id[:8]); err != nil {
		t.Fatal("seed identity failed")
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM aura.identities WHERE id=$1`, id); err != nil {
			t.Error("clean up identity failed")
		}
	})
	return id
}

func TestMessageDraftStoreOwnerAndOneClaim(t *testing.T) {
	pool := draftTestPool(t)
	owner, foreign := draftTestIdentity(t, pool), draftTestIdentity(t, pool)
	store := NewStore(pool)
	ctx := context.Background()
	input := scheduledInput(owner, "call-one", scheduledTask(t, pool, owner), time.Now().Add(time.Hour).Truncate(time.Second))
	draft, err := store.Create(ctx, input)
	if err != nil || draft.ID == "" || draft.Status != StatusPending {
		t.Fatal("create pending draft failed")
	}
	if active, err := store.Reconcile(ctx, owner, draft.ID); err != nil || active.Status != StatusPending {
		t.Fatal("active review was changed during recovery")
	}
	duplicate, err := store.Create(ctx, input)
	if err != nil || duplicate.ID != draft.ID {
		t.Fatal("same call did not resolve to one draft")
	}
	changed := input
	changed.OriginalArgs = json.RawMessage(`{"recipient":"10000000000","message":"Different"}`)
	if _, err := store.Create(ctx, changed); !errors.Is(err, ErrDuplicate) {
		t.Fatal("conflicting duplicate call accepted")
	}
	changed = input
	changed.RegisteredToolName = "other__send_message"
	if _, err := store.Create(ctx, changed); !errors.Is(err, ErrDuplicate) {
		t.Fatal("a duplicate call changed its registered server")
	}
	hashed := input
	hashed.ConversationID = "draft-hashed-conversation"
	hashed.ToolCallID = "call-hashed"
	hashed.ScheduledTaskID = scheduledTask(t, pool, owner)
	hashed.RegisteredToolName = "namespace_that_is_very_long_and_needs_truncate__c_0123456789ab"
	if _, err := store.Create(ctx, hashed); err != nil {
		t.Fatal("hash-suffixed bridge name was rejected by the migration")
	}
	if _, err := store.Get(ctx, foreign, draft.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatal("foreign owner read a draft")
	}
	foreignRows, err := store.ListPending(ctx, foreign, input.ConversationID)
	if err != nil || len(foreignRows) != 0 {
		t.Fatal("foreign owner listed pending drafts")
	}
	err = db.WithIdentityTxRaw(ctx, pool, foreign, func(tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM aura.message_drafts WHERE id=$1`, draft.ID).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return errors.New("foreign row visible under RLS")
		}
		return nil
	})
	if err != nil {
		t.Fatal("RLS owner isolation failed")
	}

	if _, err := store.Approve(ctx, owner, draft.ID, json.RawMessage(`{"recipient":"67890","message":"Edited"}`)); err != nil {
		t.Fatalf("approve: %v", err)
	}
	dueDraft(t, pool, owner, draft.ID)
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			<-start
			claimed, claimErr := store.ClaimScheduled(ctx, owner, draft.ID)
			if claimErr == nil && (claimed.Status != StatusDispatching || claimed.EffectiveFingerprint == "") {
				claimErr = errors.New("claim lacks effective arguments")
			}
			results <- claimErr
		})
	}
	close(start)
	wg.Wait()
	close(results)
	winners, denied := 0, 0
	for result := range results {
		switch {
		case result == nil:
			winners++
		case errors.Is(result, ErrUnavailable):
			denied++
		default:
			t.Fatal("claim failed unexpectedly")
		}
	}
	if winners != 1 || denied != 1 {
		t.Fatal("claim was not one-shot")
	}
	claimed, err := store.Get(ctx, owner, draft.ID)
	if err != nil {
		t.Fatal("claimed draft missing")
	}
	var effective map[string]any
	if json.Unmarshal(claimed.EffectiveArgs, &effective) != nil || effective["message"] != "Edited" {
		t.Fatal("saved effective arguments differ from approved edit")
	}
	if _, err := store.MarkOutcome(ctx, owner, draft.ID, StatusSent, "sent"); err != nil {
		t.Fatal("sent outcome was not recorded")
	}
	if sent, err := store.Reconcile(ctx, owner, draft.ID); err != nil || sent.Status != StatusSent {
		t.Fatal("terminal send was changed during recovery")
	}
	if _, err := store.ClaimScheduled(ctx, owner, draft.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatal("resolved draft was claimed again")
	}
	if _, err := store.MarkOutcome(ctx, owner, draft.ID, StatusSent, "sent"); !errors.Is(err, ErrUnavailable) {
		t.Fatal("outcome was recorded twice")
	}
	if pending, err := store.ListPending(ctx, owner, input.ConversationID); err != nil || len(pending) != 0 {
		t.Fatal("sent draft remained pending")
	}
}

func TestMessageDraftStoreDeclineAndExpiry(t *testing.T) {
	pool := draftTestPool(t)
	owner := draftTestIdentity(t, pool)
	store := NewStore(pool)
	ctx := context.Background()
	old := func(call string) string { return pgtest.OldImmediateDraft(t, pool, owner, "draft-conversation", call) }

	declined := old("call-decline")
	if got, err := store.Decline(ctx, owner, declined); err != nil || got.Status != StatusDeclined {
		t.Fatalf("decline = %s, %v", got.Status, err)
	}
	if _, err := store.Decline(ctx, owner, declined); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("a second decline = %v, want ErrUnavailable", err)
	}

	expiring := old("call-expire")
	age(t, pool, owner, expiring, shift{expires: "1 second"})
	if _, err := store.Decline(ctx, owner, expiring); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("decline past the expiry = %v, want ErrUnavailable", err)
	}
	if got, err := store.Reconcile(ctx, owner, expiring); err != nil || got.Status != StatusExpired {
		t.Fatalf("expired draft = %s, %v", got.Status, err)
	}

	interrupted := old("call-interrupted")
	pgtest.StartOldDispatch(t, pool, owner, interrupted)
	age(t, pool, owner, interrupted, shift{dispatched: "31 minutes"})
	if got, err := store.Reconcile(ctx, owner, interrupted); err != nil || got.Status != StatusUncertain || got.OutcomeCode != "interrupted" {
		t.Fatalf("interrupted dispatch = %s/%q, %v; want uncertain", got.Status, got.OutcomeCode, err)
	}
}

// aura.message_drafts keeps the retired PIM's email drafts as history. Such a row still reads and
// lists, and no review approves it.
func TestARetiredEmailDraftReadsButIsNeverApproved(t *testing.T) {
	pool := draftTestPool(t)
	owner := draftTestIdentity(t, pool)
	store := NewStore(pool)
	ctx := context.Background()
	id := pgtest.OldImmediateDraft(t, pool, owner, "draft-history", "call-history")
	err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE aura.message_drafts SET recipe='recipe:calendar', tool_name='send_email',
registered_tool_name='calendar__send_email', original_args='{"to":["a@example.test"],"subject":"Hi","body":"Text"}'
WHERE id=$1`, id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	history, err := store.Get(ctx, owner, id)
	if err != nil || history.Target != (Target{Recipe: "recipe:calendar", Tool: "send_email"}) || history.InlineReview().Complete {
		t.Fatalf("history row = %+v, %v", history, err)
	}
	if pending, err := store.ListPending(ctx, owner, "draft-history"); err != nil || len(pending) != 1 {
		t.Fatalf("history row listed as %d rows, %v", len(pending), err)
	}
	if _, err := store.Approve(ctx, owner, id, nil); !errors.Is(err, ErrInvalidArgs) {
		t.Fatalf("approval of a retired email draft = %v, want ErrInvalidArgs", err)
	}
}

func TestListPendingForIdentity_OwnDraftsAcrossConversations(t *testing.T) {
	pool := draftTestPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	create := func(owner, conversation, call string) Draft {
		t.Helper()
		input := scheduledInput(owner, call, scheduledTask(t, pool, owner), time.Now().Add(time.Hour))
		input.ConversationID = conversation
		input.OriginalArgs = json.RawMessage(`{"recipient":"12345","message":"Ciao è ` + call + `"}`)
		draft, err := store.Create(ctx, input)
		if err != nil {
			t.Fatalf("create %s: %v", call, err)
		}
		return draft
	}
	owners := []string{draftTestIdentity(t, pool), draftTestIdentity(t, pool)}
	want := map[string][]string{}
	for _, owner := range owners {
		first := create(owner, "conversation-a-"+owner, "call-a")
		second := create(owner, "conversation-b-"+owner, "call-b")
		want[owner] = []string{first.ID, second.ID}
		expired := create(owner, "conversation-a-"+owner, "call-expired")
		err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE aura.message_drafts SET send_at=now()-interval '2 seconds', expires_at=now()-interval '1 second' WHERE id=$1`, expired.ID)
			return err
		})
		if err != nil {
			t.Fatalf("expire draft fixture: %v", err)
		}
		declined := create(owner, "conversation-b-"+owner, "call-declined")
		if _, err := store.Decline(ctx, owner, declined.ID); err != nil {
			t.Fatalf("decline: %v", err)
		}
	}
	for _, owner := range owners {
		drafts, err := store.ListPendingForIdentity(ctx, owner)
		if err != nil {
			t.Fatalf("list pending for identity: %v", err)
		}
		got := make([]string, 0, len(drafts))
		for _, draft := range drafts {
			got = append(got, draft.ID)
			if draft.IdentityID != owner || draft.Status != StatusPending {
				t.Fatalf("listed draft %+v for owner %s", draft, owner)
			}
			var args map[string]string
			if err := json.Unmarshal(draft.OriginalArgs, &args); err != nil || args["message"] != "Ciao è "+draft.ToolCallID {
				t.Fatalf("arguments did not survive the round trip: %s, %v", draft.OriginalArgs, err)
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(want[owner]) {
			t.Fatalf("owner %s listed %v, want %v", owner, got, want[owner])
		}
	}
	if _, err := store.ListPendingForIdentity(ctx, "not-a-uuid"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unparseable owner = %v, want ErrUnavailable", err)
	}
}
