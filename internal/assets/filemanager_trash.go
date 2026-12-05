package assets

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/objectstore"
)

// The trash (spec A4, plan 2026-12-04 Task 5). A deleted document moves under trash/ with its
// record, which keeps its values, notes and history and is marked with the key it came from and
// the time it is purged. The ingest excludes trash/, so it leaves every search within one scan,
// and a restore moves it back, where the next scan indexes it again (measured 2026-12-05).

// defaultTrashRetention is AURA_DOCUMENTS_TRASH_RETENTION_DAYS's default.
const defaultTrashRetention = 30 * 24 * time.Hour

// ErrRestoreTaken means a restore would write over a file now holding the document's old name.
var ErrRestoreTaken = errors.New("assets: another file now holds that name")

// BrowserTrash keeps the trash marks on the document records.
type BrowserTrash interface {
	MarkTrashed(ctx context.Context, identityID, key string, now, purgeAfter time.Time) (docfields.TrashedDocument, error)
	ClearTrashed(ctx context.Context, identityID, recordID string) error
	Trashed(ctx context.Context, identityID, recordID string) (docfields.TrashedDocument, error)
	ExpiredTrash(ctx context.Context, identityID string, now time.Time) ([]docfields.TrashedDocument, error)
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
// first, so the move carries it; a move that fails takes the mark back.
func (b *Browser) TrashKey(ctx context.Context, identityID, key string) (docfields.TrashedDocument, error) {
	if b.Trash == nil {
		return docfields.TrashedDocument{}, errors.New("assets: no trash is configured")
	}
	retention := b.TrashRetention
	if retention <= 0 {
		retention = defaultTrashRetention
	}
	now := b.now()
	t, err := b.Trash.MarkTrashed(ctx, identityID, key, now, now.Add(retention))
	if err != nil {
		return docfields.TrashedDocument{}, err
	}
	if _, err := b.relocate(ctx, identityID, key, t.TrashKey, true, ""); err != nil {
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
	t, err := b.trashEntry(ctx, identityID, recordID)
	if err != nil {
		return "", err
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
	if _, err := b.relocate(ctx, identityID, t.TrashKey, t.OriginalKey, true, ""); err != nil {
		return "", err
	}
	return t.OriginalKey, b.Trash.ClearTrashed(ctx, identityID, recordID)
}

// Purge removes a trashed document for good. The bytes go before the record, so a purge that
// fails half way leaves the record, and the next sweep finds it and tries again; deleting a key
// already gone succeeds.
func (b *Browser) Purge(ctx context.Context, identityID, recordID string) error {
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
// come. What it cannot purge is named in the joined error and tried again on the next run.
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
			if err := t.Browser.Purge(ctx, identityID, doc.RecordID); err != nil {
				errs = append(errs, fmt.Errorf("trash sweep: %s: %s: %w", identityID, doc.RecordID, err))
				continue
			}
			purged++
		}
	}
	return purged, errors.Join(errs...)
}
