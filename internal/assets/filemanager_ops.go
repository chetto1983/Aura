package assets

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strings"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/objectstore"
	"github.com/jackc/pgx/v5"
)

// The file manager's write half. Every operation here is expressed in the vocabulary the
// UI uses -- create, rename, move, copy, delete -- over a store that has none of them.
//
// S3 has objects and prefixes, so:
//   - a FOLDER is a prefix, materialised by a zero-byte object whose key ends in "/" so an
//     empty one is still visible in a listing;
//   - rename and move are copy-then-delete, there being no primitive for either;
//   - anything done to a folder is done to every key beneath it.
//
// The recursion is why these live here rather than in the HTTP handler: getting it wrong
// means moving a folder and silently leaving its contents behind.

// folderMarkerSuffix makes an empty folder exist. Without it a folder with nothing in it has
// no keys, so no prefix, so the listing cannot show it and the user's new folder vanishes.
const folderMarkerSuffix = "/"

// maxFolderFanout bounds one recursive operation. A folder move walks every key underneath
// it, and an unbounded walk over somebody's whole corpus is a request that never returns.
const maxFolderFanout = 10000

// ErrTooManyObjects means a folder operation covers more keys than one request may touch.
var ErrTooManyObjects = errors.New("assets: folder contains too many objects for one operation")

// ErrDestinationHeld means a move, rename or copy would write over the object an asset row
// holds: its bytes would be replaced under the row, or removed with a row being deleted.
var ErrDestinationHeld = errors.New("assets: an asset already holds that name here")

// ErrUnsettled means a move that failed after it may have been done, or that could not be taken back:
// the document is under its old name or under its new one, and its bytes are under both.
var ErrUnsettled = errors.New("assets: the file may be under its old name or its new one")

// errNothingMoved means a move failed with the fields and the rows where they were: what it copied is
// spare.
var errNothingMoved = errors.New("assets: nothing moved")

// errSourceLeft means a move reached its destination, the bytes, the fields and the rows, and
// only removing the source's bytes failed: undoing it would be wrong, a copy is left behind.
var errSourceLeft = errors.New("assets: the move left a copy of the source")

// Create makes an empty file or folder under parent and returns its new id.
func (b *Browser) Create(ctx context.Context, identityID, parent, name, kind string) (string, error) {
	store, bucket, err := b.resolveStore(ctx, identityID)
	if err != nil {
		return "", err
	}
	safe := safeSegment(name)
	if safe == "" {
		return "", fmt.Errorf("assets: %q is not a usable name", name)
	}
	key := normalizeBrowsePrefix(parent) + safe
	if reserved(key) {
		return "", ErrReservedPrefix
	}
	if kind == "folder" {
		key += folderMarkerSuffix
	}
	if _, err := store.Put(ctx, objectstore.ObjectRef{Bucket: bucket, Key: key},
		strings.NewReader(""), objectstore.PutOptions{Size: 0}); err != nil {
		return "", err
	}
	return "/" + strings.TrimSuffix(key, folderMarkerSuffix), nil
}

// Rename gives one file or folder a new name in place, returning its new id. It refuses a name that
// another file or folder has, whether or not an asset row holds it: the copy would write over its
// bytes. The store cannot check and copy in one step, so the identity's renames take turns in this
// process. One that fails with nothing moved leaves no copy under the new name. When that is not known,
// the copy stays (ErrUnsettled): the document may be on it.
func (b *Browser) Rename(ctx context.Context, identityID, id, name string) (string, error) {
	safe := safeSegment(name)
	if safe == "" {
		return "", fmt.Errorf("assets: %q is not a usable name", name)
	}
	source := cleanKey(id)
	if source == "" {
		return "", errors.New("assets: rename needs a file")
	}
	if reserved(source) {
		return "", ErrReservedPrefix
	}
	target := path.Dir(source)
	if target == "." || target == "/" {
		target = ""
	} else {
		target += "/"
	}
	target += safe
	if reserved(target) {
		return "", ErrReservedPrefix
	}
	if source == target {
		return "/" + source, nil
	}
	defer relocations.Lock(identityID)()
	store, bucket, err := b.resolveStore(ctx, identityID)
	if err != nil {
		return "", err
	}
	held, err := objectsAt(ctx, store, bucket, target)
	if err != nil {
		return "", err
	}
	if len(held) > 0 {
		return "", fmt.Errorf("%w: %s", ErrDestinationHeld, target)
	}
	// A page closed half way would leave the paper under both names.
	ctx = context.WithoutCancel(ctx)
	_, err = b.transfer(ctx, identityID, source, target, true, safe)
	switch {
	case errors.Is(err, errSourceLeft):
		slog.Warn("aura assets: a rename left the old bytes behind", "key", source, "err", err)
	case errors.Is(err, ErrUnsettled):
		slog.Warn("aura assets: a rename kept the file under both names", "key", source, "to", target, "err", err)
		return "", err
	case errors.Is(err, errNothingMoved):
		dropCopies(ctx, store, bucket, target)
		return "", err
	case err != nil:
		return "", err
	}
	return "/" + target, nil
}

// dropCopies removes what a failed rename copied to target, which held nothing before it.
func dropCopies(ctx context.Context, store objectstore.Store, bucket, target string) {
	keys, err := objectsAt(ctx, store, bucket, target)
	for _, key := range keys {
		err = errors.Join(err, store.Delete(ctx, objectstore.ObjectRef{Bucket: bucket, Key: key}))
	}
	if err != nil {
		slog.Warn("aura assets: a failed rename left its copy", "key", target, "err", err)
	}
}

// Move relocates ids into target, returning their new ids in the same order.
func (b *Browser) Move(ctx context.Context, identityID string, ids []string, target string) ([]string, error) {
	return b.transferAll(ctx, identityID, ids, target, true)
}

// Copy duplicates ids into target, returning the new ids in the same order.
func (b *Browser) Copy(ctx context.Context, identityID string, ids []string, target string) ([]string, error) {
	return b.transferAll(ctx, identityID, ids, target, false)
}

func (b *Browser) transferAll(
	ctx context.Context, identityID string, ids []string, target string, removeSource bool,
) ([]string, error) {
	defer relocations.Lock(identityID)()
	folder := normalizeBrowsePrefix(target)
	moved := make([]string, 0, len(ids))
	for _, id := range ids {
		source := cleanKey(id)
		if source == "" {
			continue
		}
		// The destination keeps the source's own name; only its parent changes.
		id, err := b.transfer(ctx, identityID, source, folder+path.Base(source), removeSource, "")
		if err != nil {
			return nil, err
		}
		moved = append(moved, id)
	}
	return moved, nil
}

// transfer copies one file or one whole folder to destination, optionally removing the
// source afterwards. Copy-then-delete, in that order: a failed copy leaves the original
// where it was, which is the only recoverable way round. A move takes the asset rows of the
// keys it relocates between the two, so no row ever names a key without bytes; a failure
// there leaves the sources and their rows as they were, and the copies without a row. name,
// when not empty, is the renamed file's new name, which its row and its object's metadata
// take too. A copy gets no row: it is a new file, not a new upload, and is listed by its key
// like any other. The document fields follow before the rows, and rows that cannot follow take
// them back, so a retry finds both where it left them.
func (b *Browser) transfer(
	ctx context.Context, identityID, source, destination string, removeSource bool, name string,
) (string, error) {
	if reserved(source) || reserved(destination) {
		return "", ErrReservedPrefix
	}
	if source == destination {
		return "/" + source, nil
	}
	// A folder cannot be moved into itself: the walk below would follow the copies it is
	// making and never terminate.
	if strings.HasPrefix(destination+"/", source+"/") {
		return "", fmt.Errorf("assets: cannot move %q into itself", source)
	}
	return b.relocate(ctx, identityID, source, destination, removeSource, name)
}

// relocate is transfer without the person's limits: the trash writes under its reserved prefix.
func (b *Browser) relocate(
	ctx context.Context, identityID, source, destination string, removeSource bool, name string,
) (string, error) {
	store, bucket, err := b.resolveStore(ctx, identityID)
	if err != nil {
		return "", err
	}
	keys, err := b.descendants(ctx, store, bucket, source)
	if err != nil {
		return "", err
	}
	moves := make([]KeyMove, 0, len(keys))
	for _, key := range keys {
		move := KeyMove{From: key, To: destination + strings.TrimPrefix(key, source)}
		if key == source {
			move.Name = name
		}
		moves = append(moves, move)
	}
	if err := b.refuseHeldDestinations(ctx, identityID, moves); err != nil {
		return "", err
	}
	for _, move := range moves {
		if err := store.Copy(ctx,
			objectstore.ObjectRef{Bucket: bucket, Key: move.From},
			objectstore.ObjectRef{Bucket: bucket, Key: move.To},
			objectstore.CopyOptions{FileName: move.Name}); err != nil {
			return "", fmt.Errorf("%w: copy %s: %w", errNothingMoved, move.From, err)
		}
	}
	if err := b.carryFields(ctx, identityID, moves, removeSource); err != nil {
		return "", err
	}
	if !removeSource {
		return "/" + destination, nil
	}
	if err := b.relocateRows(ctx, identityID, bucket, moves); err != nil {
		return "", err
	}
	for _, move := range moves {
		if err := store.Delete(ctx, objectstore.ObjectRef{Bucket: bucket, Key: move.From}); err != nil {
			return "", fmt.Errorf("%w: remove %s: %w", errSourceLeft, move.From, err)
		}
	}
	return "/" + destination, nil
}

// relocateRows moves the asset rows. The destinations held none before, so rows found there after an
// error are the ones moved, and only the answer was lost. Otherwise the fields go back.
func (b *Browser) relocateRows(ctx context.Context, identityID, bucket string, moves []KeyMove) error {
	if b.Rows == nil {
		return nil
	}
	err := b.Rows.Relocate(ctx, identityID, bucket, moves)
	if err == nil {
		return nil
	}
	held, readErr := b.Rows.KeysHeld(ctx, identityID, destinations(moves))
	if len(held) > 0 {
		return nil
	}
	back := b.carryBack(ctx, identityID, documentMoves(moves))
	return fmt.Errorf("%w: move the asset rows: %w", failedMove(readErr == nil && back), err)
}

// failedMove is what a move that failed leaves, by whether it is known that nothing moved.
func failedMove(nothingMoved bool) error {
	if nothingMoved {
		return errNothingMoved
	}
	return ErrUnsettled
}

// carryFields moves, or for a copy copies, the document fields of every relocated file to its
// new key. A move that fails part way takes back what it carried, and never the one that failed: were
// that still on its source, the way back would drop it.
func (b *Browser) carryFields(ctx context.Context, identityID string, moves []KeyMove, removeSource bool) error {
	if b.Fields == nil {
		return nil
	}
	carry := b.Fields.CopyRecord
	if removeSource {
		carry = b.Fields.Move
	}
	documents := documentMoves(moves)
	for i, move := range documents {
		if err := carry(ctx, identityID, move.From, move.To); err != nil {
			err = fmt.Errorf("carry the document fields of %s: %w", move.From, err)
			if !removeSource {
				return err
			}
			back := b.carryBack(ctx, identityID, documents[:i])
			return fmt.Errorf("%w: %w", failedMove(back && errors.Is(err, docfields.ErrNotMoved)), err)
		}
	}
	return nil
}

// carryBack returns the fields of moves that will not happen to their sources, and says whether all
// went. What cannot go back stays on the destination, with the copy of its bytes.
func (b *Browser) carryBack(ctx context.Context, identityID string, moves []KeyMove) bool {
	if b.Fields == nil {
		return true
	}
	back := true
	for _, move := range moves {
		if err := b.Fields.Move(ctx, identityID, move.To, move.From); err != nil {
			slog.Warn("aura assets: document fields left at the destination of a failed move", "key", move.To, "err", err)
			back = false
		}
	}
	return back
}

func destinations(moves []KeyMove) []string {
	keys := make([]string, 0, len(moves))
	for _, move := range moves {
		keys = append(keys, move.To)
	}
	return keys
}

// documentMoves leaves out the folder markers: a marker is no document.
func documentMoves(moves []KeyMove) []KeyMove {
	out := make([]KeyMove, 0, len(moves))
	for _, move := range moves {
		if !strings.HasSuffix(move.From, folderMarkerSuffix) {
			out = append(out, move)
		}
	}
	return out
}

// refuseHeldDestinations fails before anything is copied when an asset row holds a key the
// write would land on: the copy would replace that asset's bytes under its row, or hand them
// to the sweep removing a deleting row's object.
func (b *Browser) refuseHeldDestinations(ctx context.Context, identityID string, moves []KeyMove) error {
	if b.Rows == nil {
		return nil
	}
	held, err := b.Rows.KeysHeld(ctx, identityID, destinations(moves))
	if err != nil {
		return err
	}
	if len(held) > 0 {
		return fmt.Errorf("%w: %s", ErrDestinationHeld, held[0])
	}
	return nil
}

// Delete removes files and folders, a folder taking everything under it. A document goes to the
// trash when there is one; a folder marker and a Studio project, which are no documents, go at once.
func (b *Browser) Delete(ctx context.Context, identityID string, ids []string) error {
	store, bucket, err := b.resolveStore(ctx, identityID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		source := cleanKey(id)
		if source == "" {
			continue
		}
		if reserved(source) {
			return ErrReservedPrefix
		}
		keys, err := b.descendants(ctx, store, bucket, source)
		if err != nil {
			return err
		}
		for _, key := range keys {
			if b.trashes(key) {
				if _, err := b.TrashKey(ctx, identityID, key); err != nil {
					return fmt.Errorf("trash %s: %w", key, err)
				}
				continue
			}
			if err := b.deleteKey(ctx, store, identityID, objectstore.ObjectRef{Bucket: bucket, Key: key}); err != nil {
				return fmt.Errorf("remove %s: %w", key, err)
			}
		}
	}
	return nil
}

// deleteKey removes one object and retires the asset row holding its key, in Service.Delete's
// order: the row is marked deleting before the bytes go, so a failure between the two leaves
// a row the retention sweep finishes, never a live row over a missing object. The document
// fields go first: a failure there leaves the file whole, while fields outliving it would hand
// a file uploaded later under the same name another document's values.
func (b *Browser) deleteKey(ctx context.Context, store objectstore.Store, identityID string, ref objectstore.ObjectRef) error {
	if b.Fields != nil && !strings.HasSuffix(ref.Key, folderMarkerSuffix) {
		if err := b.Fields.Remove(ctx, identityID, ref.Key); err != nil {
			return fmt.Errorf("drop the document fields: %w", err)
		}
	}
	holder, err := b.claimRow(ctx, identityID, ref)
	if err != nil {
		return err
	}
	if err := store.Delete(ctx, ref); err != nil {
		return err
	}
	if holder.ID == "" {
		return nil
	}
	if err := b.Rows.Finalize(ctx, holder.ID, identityID); err != nil {
		slog.Warn("aura assets: file manager delete left the row for the retention sweep", "asset_id", holder.ID, "err", err)
	}
	return nil
}

// claimRow marks deleting the identity's asset row that holds ref, if one does. A row on the
// same key in another bucket points at bytes this delete does not remove, so it stays.
func (b *Browser) claimRow(ctx context.Context, identityID string, ref objectstore.ObjectRef) (Asset, error) {
	if b.Rows == nil {
		return Asset{}, nil
	}
	holder, err := b.Rows.ByObjectKey(ctx, identityID, ref.Key)
	if errors.Is(err, pgx.ErrNoRows) {
		return Asset{}, nil
	}
	if err != nil {
		return Asset{}, err
	}
	if holder.ObjectBucket != ref.Bucket {
		return Asset{}, nil
	}
	return b.Rows.Delete(ctx, holder.ID, identityID)
}

// descendants is objectsAt for the file or folder an operation is on, which must be there.
func (b *Browser) descendants(
	ctx context.Context, store objectstore.Store, bucket, source string,
) ([]string, error) {
	found, err := objectsAt(ctx, store, bucket, source)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("%w: %s is gone", docfields.ErrNotFound, source)
	}
	return found, nil
}

// objectsAt returns every key a name stands for: the object itself if it is one, plus
// everything under it if it is a folder. Both are listed, because a key can be both -- a
// folder marker is an object whose key ends in "/".
func objectsAt(ctx context.Context, store objectstore.Store, bucket, source string) ([]string, error) {
	found := make([]string, 0, 1)
	seen := make(map[string]struct{}, 1)
	if _, err := store.Head(ctx, objectstore.ObjectRef{Bucket: bucket, Key: source}); err == nil {
		found, seen[source] = append(found, source), struct{}{}
	} else if !objectstore.IsNotFound(err) {
		return nil, err
	}
	// No delimiter: this is the one place a FLAT listing is wanted, because the whole subtree
	// has to move, not just its first level.
	nested, err := store.List(ctx, objectstore.ListRequest{
		Bucket: bucket, Prefix: source + "/", Limit: maxFolderFanout + 1,
	})
	if err != nil {
		return nil, err
	}
	if len(nested) > maxFolderFanout {
		return nil, ErrTooManyObjects
	}
	for _, object := range nested {
		if _, duplicate := seen[object.Ref.Key]; duplicate {
			continue
		}
		seen[object.Ref.Key] = struct{}{}
		found = append(found, object.Ref.Key)
	}
	return found, nil
}

// cleanKey turns a caller-supplied id into a bucket-relative key that cannot climb out.
func cleanKey(id string) string {
	cleaned := normalizeBrowsePrefix(id)
	return strings.TrimSuffix(cleaned, "/")
}

// safeSegment reduces a caller-supplied name to a single path component. A name carrying a
// directory would place the result somewhere other than the folder the user is looking at.
func safeSegment(name string) string {
	segment := path.Base(strings.ReplaceAll(strings.TrimSpace(name), `\`, "/"))
	if segment == "." || segment == ".." || segment == "/" || strings.HasPrefix(segment, ".") {
		return ""
	}
	return segment
}
