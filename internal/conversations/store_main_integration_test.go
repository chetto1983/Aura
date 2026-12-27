//go:build db_integration

package conversations

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// newPerson seeds an identity of its own, so a main chat left by another test is not found.
func newPerson(t *testing.T, pool *pgxpool.Pool) (string, context.Context) {
	t.Helper()
	id := uuid.NewString()
	seedIdentity(t, pool, id, "main-"+id)
	return id, identityctx.WithIdentityID(context.Background(), id)
}

func TestEnsureMainGivesOnePersonOneChat(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	owner, ctx := newPerson(t, pool)

	const callers = 8
	got := make([]Conversation, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range callers {
		wg.Go(func() {
			<-start
			got[i], errs[i] = s.EnsureMain(ctx, owner)
		})
	}
	close(start)
	wg.Wait()
	for i := range callers {
		if errs[i] != nil {
			t.Fatalf("EnsureMain %d: %v", i, errs[i])
		}
		if got[i].ID != got[0].ID {
			t.Fatalf("EnsureMain %d = %s, caller 0 got %s", i, got[i].ID, got[0].ID)
		}
	}
	again, err := s.EnsureMain(ctx, owner)
	if err != nil {
		t.Fatalf("EnsureMain again: %v", err)
	}
	if again.ID != got[0].ID || again.Kind != KindMain || again.Title != "Aura" || !again.TitleSet ||
		again.IdentityID != owner || again.Status != StatusActive {
		t.Fatalf("main chat = %+v, want the same active one, titled Aura", again)
	}
	all, err := s.ListForIdentity(ctx, owner, true)
	if err != nil || len(all) != 1 {
		t.Fatalf("list = %d rows, %v; want the one main chat", len(all), err)
	}
	if _, err := time.Parse(time.RFC3339, all[0].LastActiveAt); err != nil {
		t.Errorf("LastActiveAt = %q, want the time of its last use", all[0].LastActiveAt)
	}

	other, otherCtx := newPerson(t, pool)
	theirs, err := s.EnsureMain(otherCtx, other)
	if err != nil {
		t.Fatalf("EnsureMain for another: %v", err)
	}
	if theirs.ID == again.ID {
		t.Fatal("two people share one main chat")
	}
	if _, err := s.GetForIdentity(otherCtx, again.ID, other); !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("another identity read the main chat: %v", err)
	}
}

// A person who is gone gets no chat: the error reaches the caller.
func TestEnsureMainForNoPersonFails(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	gone := uuid.NewString()
	if _, err := s.EnsureMain(identityctx.WithIdentityID(context.Background(), gone), gone); err == nil {
		t.Fatal("EnsureMain made a chat for an identity that does not exist")
	}
}

func TestMainChatRefusesEveryChange(t *testing.T) {
	pool := migratedPool(t)
	runDir := t.TempDir()
	s := New(pool, Config{RunDir: runDir, TurnCapBytes: 65536})
	owner, ctx := newPerson(t, pool)
	mainChat, err := s.EnsureMain(ctx, owner)
	if err != nil {
		t.Fatalf("EnsureMain: %v", err)
	}
	id := mainChat.ID
	if err := s.AppendTurn(ctx, AppendTurnParams{ConversationID: id, Seq: 1, Role: llm.RoleUser, Content: "hi"}); err != nil {
		t.Fatalf("append: %v", err)
	}
	sidecar := filepath.Join(runDir, "conversations", id)
	if err := os.MkdirAll(sidecar, 0o750); err != nil {
		t.Fatal(err)
	}

	rows := func(n int64, err error) error {
		if n != 0 {
			t.Errorf("a refused change touched %d rows", n)
		}
		return err
	}
	for name, change := range map[string]func() error{
		"Rename":            func() error { return s.Rename(ctx, id, "x") },
		"RenameForIdentity": func() error { return rows(s.RenameForIdentity(ctx, id, owner, "x")) },
		"archive":           func() error { return s.UpdateStatus(ctx, id, StatusArchived) },
		"soft delete":       func() error { return rows(s.UpdateStatusForIdentity(ctx, id, owner, StatusDeleted)) },
		"Delete":            func() error { return s.Delete(ctx, id) },
		"DeleteForIdentity": func() error { return rows(s.DeleteForIdentity(ctx, id, owner)) },
		"reserve delete": func() error {
			version, vErr := s.VersionForIdentity(ctx, id, owner)
			if vErr != nil {
				t.Fatalf("version: %v", vErr)
			}
			return rows(s.ReserveDeleteForIdentityIfVersion(ctx, id, owner, version, "r-1"))
		},
		"edit": func() error {
			_, fErr := s.ForkBranch(ctx, id, 1, llm.RoleUser, "edited")
			return fErr
		},
	} {
		if err := change(); !errors.Is(err, ErrMainConversation) {
			t.Errorf("%s: err = %v, want ErrMainConversation", name, err)
		}
	}
	if err := s.SetTitleIfNull(ctx, id, "generated"); err != nil {
		t.Fatalf("SetTitleIfNull: %v", err)
	}
	after, err := s.GetForIdentity(ctx, id, owner)
	if err != nil || after.Title != "Aura" || after.Status != StatusActive {
		t.Fatalf("main chat after the refusals = %+v, %v", after, err)
	}
	if n, err := s.CountTurns(ctx, id); err != nil || n != 1 {
		t.Fatalf("turns = %d, %v; want 1", n, err)
	}
	if _, err := os.Stat(sidecar); err != nil {
		t.Fatalf("a refused delete removed the chat's files: %v", err)
	}

	// Someone else's main chat is not found, as any other chat of theirs.
	stranger, strangerCtx := newPerson(t, pool)
	if n, err := s.RenameForIdentity(strangerCtx, id, stranger, "x"); n != 0 || err != nil {
		t.Fatalf("a stranger's rename = %d, %v; want 0 and no error", n, err)
	}

	if err := s.PurgeConversations(ctx, owner); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if _, err := s.GetForIdentity(ctx, id, owner); !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("purge left the main chat: %v", err)
	}
}

func TestListForIdentityPutsMainFirstAndLeavesOutEmptyChats(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	owner, ctx := newPerson(t, pool)
	mainChat, err := s.EnsureMain(ctx, owner)
	if err != nil {
		t.Fatalf("EnsureMain: %v", err)
	}
	chat := func(turns int) string {
		id := uuid.Must(uuid.NewV7()).String()
		if _, err := s.Create(ctx, CreateParams{ID: id, IdentityID: owner}); err != nil {
			t.Fatalf("create: %v", err)
		}
		for seq := 1; seq <= turns; seq++ {
			if err := s.AppendTurn(ctx, AppendTurnParams{ConversationID: id, Seq: seq, Role: llm.RoleUser, Content: "x"}); err != nil {
				t.Fatalf("append: %v", err)
			}
		}
		return id
	}
	used, archived := chat(1), chat(1)
	chat(0)
	if err := s.UpdateStatus(ctx, archived, StatusArchived); err != nil {
		t.Fatalf("archive: %v", err)
	}
	ids := func(includeArchived bool) []string {
		list, err := s.ListForIdentity(ctx, owner, includeArchived)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		out := make([]string, len(list))
		for i, c := range list {
			out[i] = c.ID
			want := KindChat
			if c.ID == mainChat.ID {
				want = KindMain
			}
			if c.Kind != want {
				t.Errorf("kind of %s = %q, want %q", c.ID, c.Kind, want)
			}
		}
		return out
	}
	// The main chat is the oldest and has no turn at all.
	if got := ids(false); !slices.Equal(got, []string{mainChat.ID, used}) {
		t.Fatalf("list = %v, want main then the used chat", got)
	}
	// Archiving moved the archived chat's last activity past the used one's.
	if got := ids(true); !slices.Equal(got, []string{mainChat.ID, archived, used}) {
		t.Fatalf("list with archived = %v, want main, archived, used", got)
	}
}
