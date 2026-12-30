//go:build db_integration

package assets

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A conversation takes over the files of its own workers, and its own, on the call that hands them to
// the person: the row moves, no other is made. It takes no upload, no file of another chat or of another
// person, and none that is gone.
func TestAConversationTakesOverItsWorkersFilesOnly(t *testing.T) {
	pool := migratedAssetPool(t)
	ctx, store := context.Background(), NewStore(pool)
	owner, other := uuid.NewString(), uuid.NewString()
	seedAssetRLSIdentity(t, pool, owner, "takes-"+owner)
	seedAssetRLSIdentity(t, pool, other, "takes-"+other)
	conv := uuid.NewString()
	stored := func(person, thread string, source SourceKind) string {
		t.Helper()
		asset, err := store.Create(ctx, CreateRequest{
			IdentityID: person, SourceKind: source, ThreadID: thread, Scope: ScopeThread, Modality: ModalityDocument,
			FileName: "a.pdf", MIMEType: "application/pdf", ObjectBucket: "takes", ObjectKey: uuid.NewString(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return asset.ID
	}
	workers := conv + "-swarm-w1"
	gone := stored(owner, workers, SourceAgent)
	if _, err := store.Delete(ctx, gone, owner); err != nil {
		t.Fatal(err)
	}
	for name, asset := range map[string]string{
		"an upload":                         stored(owner, workers, SourceWeb),
		"a file of another chat's worker":   stored(owner, uuid.NewString()+"-swarm-w1", SourceAgent),
		"a file of another chat":            stored(owner, uuid.NewString(), SourceAgent),
		"a file of a chat with a like name": stored(owner, conv+"-other", SourceAgent),
		"another person's":                  stored(other, workers, SourceAgent),
		"one that is gone":                  gone,
		"one that never was":                uuid.NewString(),
	} {
		if _, err := store.BringIntoThread(ctx, asset, owner, conv, "call"); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("%s was taken over: %v", name, err)
		}
	}

	file := stored(owner, workers, SourceAgent)
	for _, call := range []string{"first", "again"} {
		if taken, err := store.BringIntoThread(ctx, file, owner, conv, call); err != nil || taken.ID != file || taken.ThreadID != conv || taken.ToolCallID != call {
			t.Fatalf("%s: %+v, %v", call, taken, err)
		}
	}
	listed, err := store.ListForThread(ctx, owner, conv)
	if err != nil || len(listed) != 1 || listed[0].ToolCallID != "again" {
		t.Fatalf("the chat lists %+v, %v; want the one file, on the last call", listed, err)
	}
	if left, err := store.ListForThread(ctx, owner, workers); err != nil || len(left) != 1 {
		t.Fatalf("the worker's session keeps %d files, %v; want its upload", len(left), err)
	}
}
