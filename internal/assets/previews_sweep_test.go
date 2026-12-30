package assets

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/objectstore"
)

func pictureOf(hash string) string { return objectstore.DocumentPreviewKey(hash) }

// ownerSweep runs the nightly pass for owner-1 on a night no document is due.
func ownerSweep(t *testing.T, browser *Browser) error {
	t.Helper()
	purged, err := TrashSweep{Browser: browser, Identities: identityList{"owner-1"}}.SweepExpired(t.Context(), trashNow)
	if purged != 0 {
		t.Fatalf("the sweep counts %d documents purged, want none: a picture is no document", purged)
	}
	return err
}

func TestAPurgeTakesThePictureOfThePaper(t *testing.T) {
	browser, store := trashFixture(t, "chat/a.pdf", pictureOf("purged"), pictureOf("live"))
	store.library = []string{"live"}
	trashed := trashOf(t, browser, "chat/a.pdf")
	if got, want := allKeys(t, browser), []string{pictureOf("live"), pictureOf("purged"), trashed.TrashKey}; !slices.Equal(got, want) {
		t.Fatalf("keys in the trash = %v, want %v", got, want)
	}
	if err := browser.Purge(t.Context(), "owner-1", trashed.RecordID); err != nil {
		t.Fatal(err)
	}
	if got, want := allKeys(t, browser), []string{pictureOf("live")}; !slices.Equal(got, want) {
		t.Fatalf("keys after the purge = %v, want %v", got, want)
	}
}

// The bytes and the record are gone, so the purge is done: the nightly sweep takes the picture.
func TestAPurgeIsDoneEvenWhenThePictureCannotGo(t *testing.T) {
	browser, store := trashFixture(t, "chat/a.pdf", pictureOf("purged"))
	store.library, store.libraryErr = []string{}, errStoreDown
	logs := captureWarnings(t)
	if err := browser.Purge(t.Context(), "owner-1", trashOf(t, browser, "chat/a.pdf").RecordID); err != nil {
		t.Fatal(err)
	}
	if got := allKeys(t, browser); !slices.Equal(got, []string{pictureOf("purged")}) || !strings.Contains(logs.String(), errStoreDown.Error()) {
		t.Fatalf("keys = %v, log = %q", got, logs)
	}
	store.libraryErr = nil
	if err := ownerSweep(t, browser); err != nil {
		t.Fatal(err)
	}
	if got := allKeys(t, browser); len(got) != 0 {
		t.Fatalf("keys after the sweep = %v, want none", got)
	}
}

func TestTheSweepRemovesThePicturesNoPaperHas(t *testing.T) {
	browser, store := trashFixture(t, "chat/a.pdf", pictureOf("live"), pictureOf("replaced"), ".aura-previews/v0/live.png")
	store.library = []string{"live", "never drawn"}
	if err := ownerSweep(t, browser); err != nil {
		t.Fatal(err)
	}
	if got, want := allKeys(t, browser), []string{pictureOf("live"), "chat/a.pdf"}; !slices.Equal(got, want) {
		t.Fatalf("keys = %v, want %v: the old recipe's picture and the replaced file's go", got, want)
	}
	store.library = []string{}
	if err := ownerSweep(t, browser); err != nil {
		t.Fatal(err)
	}
	if got := allKeys(t, browser); !slices.Equal(got, []string{"chat/a.pdf"}) {
		t.Fatalf("keys with an empty library = %v", got)
	}
}

// A library that cannot be read says nothing about its pictures, so none goes.
func TestTheSweepKeepsEveryPictureWhenTheLibraryCannotBeRead(t *testing.T) {
	browser, store := trashFixture(t, pictureOf("live"))
	store.library, store.libraryErr = []string{}, errStoreDown
	if err := ownerSweep(t, browser); !errors.Is(err, errStoreDown) || !strings.Contains(err.Error(), "owner-1") {
		t.Fatalf("sweep = %v, want the unread library named", err)
	}
	if got := allKeys(t, browser); !slices.Equal(got, []string{pictureOf("live")}) {
		t.Fatalf("keys = %v, want the picture kept", got)
	}
}

// Resolving a bucket makes one where there is none, so an identity that never had a document
// indexed is not asked for its own.
func TestTheSweepLeavesAnIdentityNeverIndexedAlone(t *testing.T) {
	browser, store := trashFixture(t)
	browser.PerIdentity = unresolvable()
	if err := ownerSweep(t, browser); err != nil {
		t.Fatalf("sweep = %v, want the bucket never asked for", err)
	}
	store.library = []string{}
	if err := ownerSweep(t, browser); !errors.Is(err, errStoreDown) {
		t.Fatalf("sweep of an indexed identity = %v, want the bucket's failure", err)
	}
}

// stubbornKey refuses to delete one key, and to list anything once listErr is set.
type stubbornKey struct {
	*objectstore.FakeStore
	key     string
	listErr error
}

func (s *stubbornKey) Delete(ctx context.Context, ref objectstore.ObjectRef) error {
	if ref.Key == s.key {
		return errStoreDown
	}
	return s.FakeStore.Delete(ctx, ref)
}

func (s *stubbornKey) List(ctx context.Context, req objectstore.ListRequest) ([]objectstore.ObjectInfo, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.FakeStore.List(ctx, req)
}

func TestAPictureThatCannotGoIsNamedAndTriedAgain(t *testing.T) {
	browser, store := trashFixture(t, pictureOf("a"), pictureOf("b"))
	store.library = []string{}
	bucket := &stubbornKey{FakeStore: browser.Objects.(*objectstore.FakeStore), key: pictureOf("a")}
	browser.Objects = bucket
	if err := ownerSweep(t, browser); !errors.Is(err, errStoreDown) || !strings.Contains(err.Error(), pictureOf("a")) {
		t.Fatalf("sweep = %v, want the picture named", err)
	}
	if got := allKeys(t, browser); !slices.Equal(got, []string{pictureOf("a")}) {
		t.Fatalf("keys = %v, want the other picture gone", got)
	}
	bucket.key, bucket.listErr = "", errStoreDown
	if err := ownerSweep(t, browser); !errors.Is(err, errStoreDown) {
		t.Fatalf("sweep of an unlisted bucket = %v", err)
	}
	bucket.listErr = nil
	if err := ownerSweep(t, browser); err != nil {
		t.Fatal(err)
	}
	if got := allKeys(t, browser); len(got) != 0 {
		t.Fatalf("keys after the retry = %v", got)
	}
}
