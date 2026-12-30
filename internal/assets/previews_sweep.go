package assets

import (
	"context"
	"errors"
	"fmt"

	"github.com/chetto1983/aura/internal/objectstore"
)

// sweepPreviews removes every kept picture that is not the present recipe's picture of a document
// in the library: a purged or replaced file's, and an older recipe's. A picture that goes too early
// costs a drawing, never a document.
//
// The library is read before the bucket because resolving a bucket makes one where there is none:
// an identity never indexed has no picture, and is left alone.
func (b *Browser) sweepPreviews(ctx context.Context, identityID string) error {
	hashes, indexed, err := b.Trash.LibraryHashes(ctx, identityID)
	if err != nil || !indexed {
		return err
	}
	store, bucket, err := b.resolveStore(ctx, identityID)
	if err != nil {
		return err
	}
	kept, err := store.List(ctx, objectstore.ListRequest{Bucket: bucket, Prefix: objectstore.PreviewsPrefix})
	if err != nil {
		return fmt.Errorf("list the kept pictures: %w", err)
	}
	wanted := make(map[string]struct{}, len(hashes))
	for _, hash := range hashes {
		wanted[objectstore.DocumentPreviewKey(hash)] = struct{}{}
	}
	var errs []error
	for _, picture := range kept {
		if _, ok := wanted[picture.Ref.Key]; ok {
			continue
		}
		if err := store.Delete(ctx, picture.Ref); err != nil {
			errs = append(errs, fmt.Errorf("remove %s: %w", picture.Ref.Key, err))
		}
	}
	return errors.Join(errs...)
}
