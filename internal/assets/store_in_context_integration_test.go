//go:build db_integration

package assets

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/google/uuid"
)

// After /clear the documents of before are not put before the model; the chat's own list, which the page
// and the export read, keeps them.
func TestAClearedChatDoesNotAdvertiseTheDocumentsOfBefore(t *testing.T) {
	pool := migratedAssetPool(t)
	ctx, cancel := context.WithTimeout(identityctx.WithIdentityID(context.Background(), localIdentityID), 30*time.Second)
	defer cancel()
	chats := conversations.New(pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
	chat := func() string {
		t.Helper()
		c, err := chats.Create(ctx, conversations.CreateParams{
			ID: uuid.NewString(), IdentityID: localIdentityID, Model: "test-model",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := chats.AppendTurn(ctx, conversations.AppendTurnParams{ConversationID: c.ID, Role: "user", Content: "hello"}); err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	cleared, other := chat(), chat()
	store := NewStore(pool)
	service := &Service{Store: store, DocumentScope: everythingIndexed{}}
	upload := func(thread, name string) string {
		t.Helper()
		asset, err := store.Create(ctx, CreateRequest{
			IdentityID: localIdentityID, SourceKind: SourceWeb, ThreadID: thread, Scope: ScopeThread,
			Modality: ModalityDocument, FileName: name, MIMEType: "application/pdf",
			ObjectBucket: "asset-test", ObjectKey: "assets/" + thread + "/" + name,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.SetResult(ctx, asset.ID, localIdentityID, Result{Status: StatusComplete, DocumentID: "doc-" + name}); err != nil {
			t.Fatal(err)
		}
		return asset.ID
	}
	advertises := func(thread, name string, want bool) {
		t.Helper()
		prompt := service.BuildTurnContext(ctx, localIdentityID, thread, nil, nil, "and now?")
		if strings.Contains(prompt, name) != want {
			t.Errorf("%s advertised = %t, want %t: %q", name, !want, want, prompt)
		}
	}
	upload(cleared, "before.pdf")
	chosen := upload(cleared, "chosen-before-sent-after.pdf")
	upload(other, "elsewhere.pdf")
	advertises(cleared, "before.pdf", true)

	if _, err := chats.Clear(ctx, cleared); err != nil {
		t.Fatal(err)
	}
	upload(cleared, "after.pdf")
	advertises(cleared, "before.pdf", false)
	advertises(cleared, "after.pdf", true)
	advertises(cleared, "chosen-before-sent-after.pdf", false)
	if err := chats.AppendTurn(ctx, conversations.AppendTurnParams{
		ConversationID: cleared, Role: "user", Content: "read this", AttachmentIDs: []string{chosen},
	}); err != nil {
		t.Fatal(err)
	}
	advertises(cleared, "chosen-before-sent-after.pdf", true)
	advertises(cleared, "before.pdf", false)
	advertises(other, "elsewhere.pdf", true)
	if kept, err := store.ListForThread(ctx, localIdentityID, cleared); err != nil || len(kept) != 3 {
		t.Errorf("the chat's own documents = %d, %v; want all three", len(kept), err)
	}
}
