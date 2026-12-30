package assets

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/objectstore"
)

func contentOf(t *testing.T, browser *Browser, key string) string {
	t.Helper()
	body, _, err := browser.Objects.Get(context.Background(), objectstore.ObjectRef{Bucket: "aura-assets", Key: key})
	if err != nil {
		t.Fatalf("Get %s: %v", key, err)
	}
	defer func() { _ = body.Close() }()
	content, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func putObject(t *testing.T, browser *Browser, key, content string) {
	t.Helper()
	if _, err := browser.Objects.Put(context.Background(), objectstore.ObjectRef{Bucket: "aura-assets", Key: key},
		strings.NewReader(content), objectstore.PutOptions{Size: int64(len(content))}); err != nil {
		t.Fatalf("Put %s: %v", key, err)
	}
}

// A file with no asset row, one dropped in the bucket or already renamed, used to be written over.
func TestRenameRefusesANameAnotherFileHas(t *testing.T) {
	for name, held := range map[string]string{
		"a file":                "chat/Fattura marzo.pdf",
		"a folder of that name": "chat/Fattura marzo.pdf/dentro.txt",
	} {
		t.Run(name, func(t *testing.T) {
			browser := opsFixture(t)
			putObject(t, browser, "chat/a.pdf", "mine")
			putObject(t, browser, held, "theirs")
			fields := withFields(browser)
			_, err := browser.Rename(t.Context(), "owner-1", "/chat/a.pdf", "Fattura marzo.pdf")
			if !errors.Is(err, ErrDestinationHeld) {
				t.Fatalf("err = %v, want ErrDestinationHeld", err)
			}
			if contentOf(t, browser, held) != "theirs" || contentOf(t, browser, "chat/a.pdf") != "mine" || len(fields.calls) != 0 {
				t.Fatalf("a refused rename wrote: keys %v, fields %v", allKeys(t, browser), fields.calls)
			}
		})
	}
}

func TestRenameOfAFolderRefusesTheNameOfAnother(t *testing.T) {
	browser := opsFixture(t, "clienti/rossi/a.pdf", "clienti/bianchi/b.pdf")
	if _, err := browser.Rename(t.Context(), "owner-1", "/clienti/rossi", "bianchi"); !errors.Is(err, ErrDestinationHeld) {
		t.Fatalf("err = %v, want ErrDestinationHeld", err)
	}
	if keys := allKeys(t, browser); !slices.Contains(keys, "clienti/rossi/a.pdf") || len(keys) != 2 {
		t.Fatalf("keys = %v", keys)
	}
}

func TestRenameToItsOwnNameOrOnlyItsCaseIsNoClash(t *testing.T) {
	browser := opsFixture(t, "chat/fattura.pdf")
	if id, err := browser.Rename(t.Context(), "owner-1", "/chat/fattura.pdf", "fattura.pdf"); err != nil || id != "/chat/fattura.pdf" {
		t.Fatalf("its own name: %q, %v", id, err)
	}
	if id, err := browser.Rename(t.Context(), "owner-1", "/chat/fattura.pdf", "Fattura.pdf"); err != nil || id != "/chat/Fattura.pdf" {
		t.Fatalf("another case: %q, %v", id, err)
	}
	if keys := allKeys(t, browser); !slices.Equal(keys, []string{"chat/Fattura.pdf"}) {
		t.Fatalf("keys = %v", keys)
	}
}

// headFailingStore cannot say whether an object is there.
type headFailingStore struct {
	objectstore.Store
	key string
}

func (s headFailingStore) Head(ctx context.Context, ref objectstore.ObjectRef) (objectstore.Attrs, error) {
	if ref.Key == s.key {
		return objectstore.Attrs{}, errors.New("garage unreachable")
	}
	return s.Store.Head(ctx, ref)
}

func TestRenameWritesNothingWhenTheNameCannotBeLookedUp(t *testing.T) {
	browser := opsFixture(t, "chat/a.pdf")
	browser.Objects = headFailingStore{Store: browser.Objects, key: "chat/b.pdf"}
	if _, err := browser.Rename(t.Context(), "owner-1", "/chat/a.pdf", "b.pdf"); err == nil {
		t.Fatal("renamed onto a name nobody could look up")
	}
	if keys := allKeys(t, browser); !slices.Equal(keys, []string{"chat/a.pdf"}) {
		t.Fatalf("keys = %v", keys)
	}
}

func TestRenameOfAFileThatIsGoneSaysSo(t *testing.T) {
	browser := opsFixture(t, "chat/other.pdf")
	if _, err := browser.Rename(t.Context(), "owner-1", "/chat/a.pdf", "b.pdf"); !errors.Is(err, docfields.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

// renamedAtOnce runs two renames together, each an id and its new name, and returns the refusals.
func renamedAtOnce(browser *Browser, renames ...[2]string) []error {
	errs, start := make(chan error, len(renames)), make(chan struct{})
	for _, r := range renames {
		go func() {
			<-start
			_, err := browser.Rename(context.Background(), "owner-1", r[0], r[1])
			errs <- err
		}()
	}
	close(start)
	var refused []error
	for range renames {
		if err := <-errs; err != nil {
			refused = append(refused, err)
		}
	}
	return refused
}

// Check and copy are two steps for the store: without a lock both renames see the name free, and the
// second writes over the first.
func TestTwoFilesRenamedToOneNameAtOnceAreBothKept(t *testing.T) {
	for range 200 {
		browser := opsFixture(t, "chat/a.pdf", "chat/b.pdf")
		refused := renamedAtOnce(browser, [2]string{"/chat/a.pdf", "c.pdf"}, [2]string{"/chat/b.pdf", "c.pdf"})
		if len(refused) != 1 || !errors.Is(refused[0], ErrDestinationHeld) {
			t.Fatalf("refused = %v, want one name held", refused)
		}
		if keys := allKeys(t, browser); len(keys) != 2 || !slices.Contains(keys, "chat/c.pdf") {
			t.Fatalf("keys = %v, want both files", keys)
		}
	}
}

func TestOneFileRenamedTwiceAtOnceIsOnePaper(t *testing.T) {
	for range 200 {
		browser := opsFixture(t, "chat/a.pdf")
		refused := renamedAtOnce(browser, [2]string{"/chat/a.pdf", "b.pdf"}, [2]string{"/chat/a.pdf", "c.pdf"})
		if len(refused) != 1 || !errors.Is(refused[0], docfields.ErrNotFound) {
			t.Fatalf("refused = %v, want one source gone", refused)
		}
		if keys := allKeys(t, browser); len(keys) != 1 {
			t.Fatalf("keys = %v, want one paper", keys)
		}
	}
}

// The copy a failed rename leaves would be a second paper, and would hold the name against a retry.
func TestAFailedRenameLeavesNoCopyAndCanBeTriedAgain(t *testing.T) {
	for name, breakIt := range map[string]func(*Browser, *fakeFields, *fakeAssetStore) (mend func()){
		"the fields cannot follow": func(_ *Browser, fields *fakeFields, _ *fakeAssetStore) func() {
			fields.err = errors.New("arcadedb down")
			return func() { fields.err = nil }
		},
		"the row cannot follow": func(browser *Browser, _ *fakeFields, rows *fakeAssetStore) func() {
			browser.Rows = rowsUnreachable{fakeAssetStore: rows, relocate: errors.New("database unreachable")}
			return func() { browser.Rows = rows }
		},
	} {
		t.Run(name, func(t *testing.T) {
			browser := opsFixture(t, "chat/a.pdf")
			rows := withAssetRow(browser, keyedRow("asset-row", "owner-1", "aura-assets", "chat/a.pdf", "a.pdf"))
			mend := breakIt(browser, withFields(browser), rows)
			if _, err := browser.Rename(t.Context(), "owner-1", "/chat/a.pdf", "b.pdf"); err == nil {
				t.Fatal("the rename reported success")
			}
			if keys := allKeys(t, browser); !slices.Equal(keys, []string{"chat/a.pdf"}) {
				t.Fatalf("keys = %v, want the paper where it was", keys)
			}
			mend()
			if _, err := browser.Rename(t.Context(), "owner-1", "/chat/a.pdf", "b.pdf"); err != nil {
				t.Fatalf("the retry: %v", err)
			}
			requireRowAt(t, rows, "asset-row", "chat/b.pdf", "b.pdf")
		})
	}
}

// Its fields and its row are on the new name by then: calling it a failure would send the person to
// rename a paper that is not there any more.
func TestARenameThatLeavesTheOldBytesIsDone(t *testing.T) {
	browser := opsFixture(t, "chat/a.pdf")
	rows := withAssetRow(browser, keyedRow("asset-row", "owner-1", "aura-assets", "chat/a.pdf", "a.pdf"))
	browser.Objects = &deleteFailingStore{Store: browser.Objects, fail: map[string]error{"chat/a.pdf": errors.New("garage unreachable")}}
	logs := captureWarnings(t)
	id, err := browser.Rename(t.Context(), "owner-1", "/chat/a.pdf", "b.pdf")
	if err != nil || id != "/chat/b.pdf" {
		t.Fatalf("Rename = %q, %v", id, err)
	}
	requireRowAt(t, rows, "asset-row", "chat/b.pdf", "b.pdf")
	if !strings.Contains(logs.String(), "chat/a.pdf") {
		t.Fatalf("warning = %q, want the key left behind", logs.String())
	}
}

// leavingStore is a page that is closed as soon as the copy is made.
type leavingStore struct {
	objectstore.Store
	leave context.CancelFunc
}

func (s leavingStore) Copy(ctx context.Context, src, dst objectstore.ObjectRef, opts objectstore.CopyOptions) error {
	defer s.leave()
	return s.Store.Copy(ctx, src, dst, opts)
}

func (s leavingStore) Delete(ctx context.Context, ref objectstore.ObjectRef) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.Store.Delete(ctx, ref)
}

func TestARenameIsFinishedWhenThePageIsClosed(t *testing.T) {
	browser := opsFixture(t, "chat/a.pdf")
	ctx, leave := context.WithCancel(t.Context())
	browser.Objects = leavingStore{Store: browser.Objects, leave: leave}
	if _, err := browser.Rename(ctx, "owner-1", "/chat/a.pdf", "b.pdf"); err != nil {
		t.Fatal(err)
	}
	if keys := allKeys(t, browser); !slices.Equal(keys, []string{"chat/b.pdf"}) {
		t.Fatalf("keys = %v, want the paper under its new name alone", keys)
	}
}
