package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/gofermail"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

const taskOwner = "33333333-3333-3333-3333-333333333333"

// fakeLiveTasks keeps one person's live tasks of every kind, as the scheduler's store would.
type fakeLiveTasks struct {
	tasks   []cron.Task
	created []cron.CreateTaskParams
	moved   int
	moveErr error
	// lost is the task another click created between this one's read and its insert.
	lost *cron.Task
}

func (f *fakeLiveTasks) ListLiveTasksOfKind(_ context.Context, identityID string, kind cron.TaskKind) ([]cron.Task, error) {
	if identityID != taskOwner {
		return nil, fmt.Errorf("asked for the tasks of %s", identityID)
	}
	var out []cron.Task
	for _, task := range f.tasks {
		if task.Kind == kind && (task.Status == "active" || task.Status == "paused") {
			out = append(out, task)
		}
	}
	return out, nil
}

func (f *fakeLiveTasks) CreateTask(_ context.Context, p cron.CreateTaskParams) (cron.Task, error) {
	if f.lost != nil {
		f.tasks = append(f.tasks, *f.lost)
		return cron.Task{}, fmt.Errorf("create: %w", &pgconn.PgError{Code: "23505"})
	}
	f.created = append(f.created, p)
	task := cron.Task{
		ID: "sweep", Kind: p.Kind, Status: "active", TZ: p.Spec.TZ, NotifyRoute: p.NotifyRoute,
		OriginConversationID: p.OriginConversationID, TelegramRecipients: p.TelegramRecipients,
	}
	f.tasks = append(f.tasks, task)
	return task, nil
}

func (f *fakeLiveTasks) setStatus(id, from, to string) error {
	for i := range f.tasks {
		if f.tasks[i].ID == id && f.tasks[i].Status == from {
			f.tasks[i].Status = to
			return nil
		}
	}
	return fmt.Errorf("%s: %w", id, cron.ErrTaskNotFound)
}

func (f *fakeLiveTasks) ResumeTask(_ context.Context, id string, now time.Time) (time.Time, error) {
	return now, f.setStatus(id, "paused", "active")
}

func (f *fakeLiveTasks) SetTaskDelivery(_ context.Context, id, route, origin string, recipients []int64) error {
	if f.moveErr != nil {
		return f.moveErr
	}
	for i := range f.tasks {
		if f.tasks[i].ID == id && (f.tasks[i].Status == "active" || f.tasks[i].Status == "paused") {
			f.moved++
			f.tasks[i].NotifyRoute, f.tasks[i].OriginConversationID, f.tasks[i].TelegramRecipients = route, origin, recipients
			return nil
		}
	}
	return fmt.Errorf("%s: %w", id, cron.ErrTaskNotFound)
}

func TestAKindTheAgentMayNotStopIsNamed(t *testing.T) {
	if got := unstoppable("t2", cron.KindBackupPostgres, "cancelled").Error(); got != "task t2 is a backup_postgres task, which cannot be cancelled" {
		t.Fatalf("err = %q", got)
	}
}

func TestAMountCallNeedsAnIdentityAndAMount(t *testing.T) {
	caller := mountCaller{host: (&chatEnv{}).mountHost("mail")}
	if _, err := caller.Call(context.Background(), "list_accounts", nil); !errors.Is(err, errMountNoIdentity) {
		t.Fatalf("no identity: %v", err)
	}
	ctx := identityctx.WithIdentityID(context.Background(), taskOwner)
	if _, err := caller.Call(ctx, "list_accounts", nil); !errors.Is(err, gofermail.ErrNotConfigured) {
		t.Fatalf("no mount: %v", err)
	}
}

type stubAccounts struct {
	account telegram.Account
	err     error
}

func (s stubAccounts) GetAccountByIdentity(context.Context, string) (telegram.Account, error) {
	return s.account, s.err
}

type stubThreads struct {
	ensured  string
	identity string
	err      error
}

func (s *stubThreads) EnsureThread(ctx context.Context, conversationID string) error {
	s.ensured, s.identity = conversationID, identityctx.IdentityID(ctx)
	return s.err
}

func TestAnIdentityWithNoTelegramReportsInTheCockpit(t *testing.T) {
	routes := mailRoute{profiles: stubProfile{}, accounts: stubAccounts{err: fmt.Errorf("none: %w", pgx.ErrNoRows)}, threads: &stubThreads{}}
	got, err := routes.DeliveryFor(context.Background(), "id-1")
	if err != nil || got.Route != "stdout" || got.OriginConversationID != "" {
		t.Fatalf("delivery = %+v, %v", got, err)
	}
}

// The thread's row must exist before the first run, or homeTask reads it as deleted.
func TestALinkedTelegramReportsInItsThreadAndTheThreadExists(t *testing.T) {
	threads := &stubThreads{}
	routes := mailRoute{profiles: stubProfile{}, accounts: stubAccounts{account: telegram.Account{TelegramUserID: 42}}, threads: threads}
	got, err := routes.DeliveryFor(context.Background(), "id-1")
	if err != nil {
		t.Fatalf("delivery: %v", err)
	}
	want := telegram.ThreadConversationID(42)
	if got.Route != "telegram" || got.OriginConversationID != want || got.TelegramRecipients[0] != 42 {
		t.Fatalf("delivery = %+v", got)
	}
	if threads.ensured != want || threads.identity != "id-1" {
		t.Fatalf("ensured %q as %q", threads.ensured, threads.identity)
	}
}

func TestADeliveryThatCannotBeFoundSaysSo(t *testing.T) {
	broken := errors.New("broken")
	routes := mailRoute{profiles: stubProfile{}, accounts: stubAccounts{err: broken}, threads: &stubThreads{}}
	if _, err := routes.DeliveryFor(context.Background(), "id-1"); !errors.Is(err, broken) {
		t.Fatalf("err = %v", err)
	}
	routes = mailRoute{profiles: stubProfile{}, accounts: stubAccounts{account: telegram.Account{TelegramUserID: 42}}, threads: &stubThreads{err: broken}}
	if _, err := routes.DeliveryFor(context.Background(), "id-1"); !errors.Is(err, broken) {
		t.Fatalf("err = %v", err)
	}
}

func TestJSONAnswerFallsBackToStructuredContent(t *testing.T) {
	structured := json.RawMessage(`{"results":[1]}`)
	for name, c := range map[string]struct {
		in   mcp.ToolPayload
		want string
	}{
		"text is the object": {mcp.ToolPayload{Text: `{"a":1}`, Structured: structured}, `{"a":1}`},
		"text is prose":      {mcp.ToolPayload{Text: "Found 1 result", Structured: structured}, string(structured)},
		"no structured":      {mcp.ToolPayload{Text: "plain"}, "plain"},
	} {
		if got := jsonAnswer(c.in); got != c.want {
			t.Fatalf("%s: got %q, want %q", name, got, c.want)
		}
	}
}
