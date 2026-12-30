package assets

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/keylock"
	"github.com/chetto1983/aura/internal/objectstore"
)

// relocations serializes one identity's renames, moves, copies, uploads by name, trash, restores and
// purges within this process. Each looks at a key or at the record's trash entry and then writes the
// file: two that interleave, two renames to one name, a move of a file being renamed, a toast's undo and
// the Trash view's restore, or a restore and the sweep, would carry a file or a record onto a key the
// other has just taken, and the carry drops what it lands on.
// Package level, as the sweep and the API each hold their own Browser.
var relocations keylock.Striped

// LockFiles makes an upload, which writes a file by its name without a Browser, take its turn with the
// identity's renames. It returns the unlock.
func LockFiles(identityID string) (unlock func()) { return relocations.Lock(identityID) }

// The trash (spec A4, plan 2026-12-04 Task 5). A deleted document moves under trash/ with its
// record, which keeps its values, notes and history and is marked with the key it came from and
// the time it is purged. The ingest excludes trash/, so it leaves every search within one scan,
// and a restore moves it back, where the next scan indexes it again (measured 2026-12-05).

// defaultTrashRetention is AURA_DOCUMENTS_TRASH_RETENTION_DAYS's default.
const defaultTrashRetention = 30 * 24 * time.Hour

// ErrRestoreTaken means a restore would write over a file now holding the document's old name.
var ErrRestoreTaken = errors.New("assets: another file now holds that name")

// BrowserTrash keeps the trash marks on the document records, and says whose content the library
// still holds.
type BrowserTrash interface {
	MarkTrashed(ctx context.Context, identityID, key, name string, now, purgeAfter time.Time) (docfields.TrashedDocument, error)
	ClearTrashed(ctx context.Context, identityID, recordID string) error
	Trashed(ctx context.Context, identityID, recordID string) (docfields.TrashedDocument, error)
	ExpiredTrash(ctx context.Context, identityID string, now time.Time) ([]docfields.TrashedDocument, error)
	LibraryHashes(ctx context.Context, identityID string) (hashes []string, indexed bool, err error)
}

// trashes reports whether Delete moves key to the trash.
func (b *Browser) trashes(key string) bool {
	return b.Trash != nil && !strings.HasSuffix(key, folderMarkerSuffix) &&
		!strings.HasSuffix(key, objectstore.StudioProjectSuffix)
}

func (b *Browser) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

// TrashKey moves the document under key to the trash and returns its entry. The mark is written
// first, so the move carries it. A move that fails takes the mark back, unless the record already
// reached the trash: then only the old bytes were left, and the entry stays for the sweep.
func (b *Browser) TrashKey(ctx context.Context, identityID, key string) (docfields.TrashedDocument, error) {
	defer relocations.Lock(identityID)()
	if b.Trash == nil {
		return docfields.TrashedDocument{}, errors.New("assets: no trash is configured")
	}
	retention := b.TrashRetention
	if retention <= 0 {
		retention = defaultTrashRetention
	}
	// A library row outlives its bytes until the next ingest scan: trashing it again must not
	// write a record for a key that holds nothing.
	store, bucket, err := b.resolveStore(ctx, identityID)
	if err != nil {
		return docfields.TrashedDocument{}, err
	}
	attrs, err := store.Head(ctx, objectstore.ObjectRef{Bucket: bucket, Key: key})
	if objectstore.IsNotFound(err) {
		return docfields.TrashedDocument{}, fmt.Errorf("%w: %s is gone", docfields.ErrNotFound, key)
	} else if err != nil {
		return docfields.TrashedDocument{}, err
	}
	now := b.now()
	name := objectstore.DecodeFileName(attrs.Metadata[objectstore.MetadataFileName])
	t, err := b.Trash.MarkTrashed(ctx, identityID, key, name, now, now.Add(retention))
	if err != nil {
		return docfields.TrashedDocument{}, err
	}
	if _, err := b.relocate(ctx, identityID, key, t.TrashKey, true, ""); err != nil {
		if errors.Is(err, errSourceLeft) {
			return docfields.TrashedDocument{}, err
		}
		if clearErr := b.Trash.ClearTrashed(ctx, identityID, t.RecordID); clearErr != nil {
			slog.Warn("aura assets: a failed trash move left its mark", "key", key, "err", clearErr)
		}
		return docfields.TrashedDocument{}, err
	}
	return t, nil
}

// Restore moves a trashed document back to the key it was deleted from and returns that key. It
// refuses when another file holds that key now: the person decides which one to keep.
func (b *Browser) Restore(ctx context.Context, identityID, recordID string) (string, error) {
	defer relocations.Lock(identityID)()
	t, err := b.trashEntry(ctx, identityID, recordID)
	if err != nil {
		return "", err
	}
	// The key comes from the record, not from the person: a record that names Aura's own storage
	// is refused, as the file manager refuses that key.
	if reserved(t.OriginalKey) {
		return "", ErrReservedPrefix
	}
	store, bucket, err := b.resolveStore(ctx, identityID)
	if err != nil {
		return "", err
	}
	if _, err := store.Head(ctx, objectstore.ObjectRef{Bucket: bucket, Key: t.OriginalKey}); err == nil {
		return "", fmt.Errorf("%w: %s", ErrRestoreTaken, t.OriginalKey)
	} else if !objectstore.IsNotFound(err) {
		return "", err
	}
	if _, err := store.Head(ctx, objectstore.ObjectRef{Bucket: bucket, Key: t.TrashKey}); objectstore.IsNotFound(err) {
		// A purge removed the bytes and failed before the record: there is nothing to restore,
		// and the purge is finished here rather than by the next sweep.
		if b.Fields != nil {
			if err := b.Fields.Remove(ctx, identityID, t.TrashKey); err != nil {
				return "", err
			}
		}
		return "", fmt.Errorf("%w: %s was purged", docfields.ErrNotFound, recordID)
	} else if err != nil {
		return "", err
	}
	if _, err := b.relocate(ctx, identityID, t.TrashKey, t.OriginalKey, true, ""); err != nil {
		if !errors.Is(err, errSourceLeft) {
			return "", err
		}
		// The document is back; its old copy under the trash has no record, so nothing lists it.
		slog.Warn("aura assets: a restore left the trashed bytes behind", "key", t.TrashKey, "err", err)
	}
	return t.OriginalKey, b.Trash.ClearTrashed(ctx, identityID, recordID)
}

// Purge removes a trashed document for good, and its picture with it. A picture that cannot go is
// left to the nightly sweep: the document is gone, so the purge is done.
func (b *Browser) Purge(ctx context.Context, identityID, recordID string) error {
	if err := b.purge(ctx, identityID, recordID); err != nil {
		return err
	}
	if err := b.sweepPreviews(ctx, identityID); err != nil {
		slog.Warn("aura assets: a purge left the picture for the nightly sweep", "identity_id", identityID, "err", err)
	}
	return nil
}

// purge removes the bytes before the record, so one that fails half way leaves the record, and the
// next sweep finds it and tries again; deleting a key already gone succeeds.
func (b *Browser) purge(ctx context.Context, identityID, recordID string) error {
	defer relocations.Lock(identityID)()
	t, err := b.trashEntry(ctx, identityID, recordID)
	if err != nil {
		return err
	}
	store, bucket, err := b.resolveStore(ctx, identityID)
	if err != nil {
		return err
	}
	ref := objectstore.ObjectRef{Bucket: bucket, Key: t.TrashKey}
	holder, err := b.claimRow(ctx, identityID, ref)
	if err != nil {
		return err
	}
	if err := store.Delete(ctx, ref); err != nil {
		return fmt.Errorf("purge %s: %w", t.TrashKey, err)
	}
	if holder.ID != "" {
		if err := b.Rows.Finalize(ctx, holder.ID, identityID); err != nil {
			slog.Warn("aura assets: a purge left the row for the retention sweep", "asset_id", holder.ID, "err", err)
		}
	}
	if b.Fields == nil {
		return nil
	}
	return b.Fields.Remove(ctx, identityID, t.TrashKey)
}

func (b *Browser) trashEntry(ctx context.Context, identityID, recordID string) (docfields.TrashedDocument, error) {
	if b.Trash == nil {
		return docfields.TrashedDocument{}, errors.New("assets: no trash is configured")
	}
	return b.Trash.Trashed(ctx, identityID, recordID)
}

// TrashSweep purges, on the retention schedule, every identity's documents whose purge time has
// come, and the pictures no document has any more. What it cannot remove is named in the joined
// error and tried again on the next run.
type TrashSweep struct {
	Browser    *Browser
	Identities IdentityLister
}

// SweepExpired purges what is due at now and returns how many documents it purged.
func (t TrashSweep) SweepExpired(ctx context.Context, now time.Time) (int, error) {
	identities, err := t.Identities.IdentityIDs(ctx)
	if err != nil {
		return 0, fmt.Errorf("trash sweep: list identities: %w", err)
	}
	purged := 0
	var errs []error
	for _, identityID := range identities {
		expired, err := t.Browser.Trash.ExpiredTrash(ctx, identityID, now)
		if err != nil {
			errs = append(errs, fmt.Errorf("trash sweep: %s: %w", identityID, err))
			continue
		}
		for _, doc := range expired {
			err := t.Browser.purge(ctx, identityID, doc.RecordID)
			if errors.Is(err, docfields.ErrNotFound) {
				continue // restored or purged since the list was read
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("trash sweep: %s: %s: %w", identityID, doc.RecordID, err))
				continue
			}
			purged++
		}
		if err := t.Browser.sweepPreviews(ctx, identityID); err != nil {
			errs = append(errs, fmt.Errorf("trash sweep: %s: %w", identityID, err))
		}
	}
	return purged, errors.Join(errs...)
}
