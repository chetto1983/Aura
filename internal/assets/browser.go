package assets

import (
	"context"
	"errors"
	"path"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/objectstore"
)

// Browser lists one identity's objects as folders and files.
//
// Adapted from garage-webui's backend/router/browse.go (MIT, (c) 2024 Khairul Hidayat),
// which is the shape a Garage object browser actually needs: one delimiter-grouped page,
// prefixes separated from objects, keys returned relative to the prefix being viewed.
//
// The one deliberate departure is where it matters most. garage-webui builds an S3 client
// per bucket from admin credentials, because it IS the admin tool. Aura resolves the store
// and bucket through ObjectResolverBundle instead, so a listing is scoped by the owner's
// own credential rather than by a prefix this code remembered to apply -- an identity that
// resolves to its own bucket cannot read another's even if the prefix were wrong.
type Browser struct {
	Objects objectstore.Store
	// PerIdentity resolves the OWNER's store and bucket. Nil means the shared store, which
	// is the pre-provisioning deployment shape (see resolveObjects).
	PerIdentity  *ObjectResolverBundle
	SharedBucket string
	// Rows keeps the asset rows in step with the keys: Delete retires the row of a key it
	// removes, and a move or rename takes the rows of the keys it relocates. Nil leaves rows
	// alone, which is right only where no asset store exists.
	Rows BrowserRows
	// Fields carries a document's fields to the key a move, rename or copy gives it, and drops
	// them with a deleted file: they are keyed by the object key. Nil where no ArcadeDB is
	// configured, so no document has any.
	Fields BrowserFields
	// Trash makes Delete move a document to the trash rather than remove it (spec A4). Nil, where
	// no ArcadeDB keeps the trash marks, deletes at once as before.
	Trash BrowserTrash
	// TrashRetention is how long a trashed document waits for its purge; zero keeps 30 days.
	TrashRetention time.Duration
	// Now is the clock the trash stamps with; nil is time.Now.
	Now func() time.Time
}

// BrowserFields is what the file manager does to the document fields behind the keys it writes.
type BrowserFields interface {
	// Move wraps docfields.ErrNotMoved when it failed and nothing moved. Any other error leaves it open.
	Move(ctx context.Context, identityID, fromKey, toKey string) error
	CopyRecord(ctx context.Context, identityID, fromKey, toKey string) error
	Remove(ctx context.Context, identityID, key string) error
}

// BrowserRows is what the file manager does to the asset rows behind the keys it writes.
type BrowserRows interface {
	ByObjectKey(ctx context.Context, identityID, objectKey string) (Asset, error)
	Delete(ctx context.Context, id, identityID string) (Asset, error)
	Finalize(ctx context.Context, id, identityID string) error
	KeysHeld(ctx context.Context, identityID string, keys []string) ([]string, error)
	Relocate(ctx context.Context, identityID, bucket string, moves []KeyMove) error
}

// BrowseEntry is one row in a listing: a folder or an object.
type BrowseEntry struct {
	// Key is relative to the prefix being viewed, so a client renders it directly. Folders
	// keep their trailing "/" -- that is what distinguishes them, and what the caller
	// appends to the prefix to descend.
	Key        string    `json:"key"`
	Folder     bool      `json:"folder"`
	SizeBytes  int64     `json:"size_bytes"`
	ModifiedAt time.Time `json:"modified_at,omitzero"`
}

// BrowseResult is one page of a folder.
type BrowseResult struct {
	Bucket  string        `json:"bucket"`
	Prefix  string        `json:"prefix"`
	Entries []BrowseEntry `json:"entries"`
}

// ErrBrowserUnconfigured means no object store was wired, which is a deployment fault
// rather than a caller error and must not read as "this identity has no files".
var ErrBrowserUnconfigured = errors.New("assets: file browser is not configured")

// ErrReservedPrefix means an operation addressed Aura's own storage rather than the user's.
var ErrReservedPrefix = errors.New("assets: that path belongs to Aura's internal storage")

// reservedPrefixes are the parts of the bucket that belong to Aura, not to the person
// browsing it: the asset service's per-identity object layout and the share snapshots.
//
// They are hidden from listings AND refused for writes, and the second half is the one that
// matters. The bucket is the identity's own, so the file manager was happily offering to
// rename or delete "identity/" — the tree every chat attachment and every share artifact
// lives under. A listing that shows plumbing is untidy; a delete that reaches it is data
// loss.
// ".aura-trash/" holds the documents waiting for their purge: Trash, Restore and Purge write
// there, the person never does. The dot keeps it off any name the person could have used:
// safeSegment refuses a segment that starts with one, so no folder of theirs disappears into it.
// ".aura-reports/" holds the helpers' reports of before the answers of background jobs (0208);
// nothing writes there any more.
// ".aura-previews/" holds the pictures of the documents (objectstore.PreviewsPrefix).
// MIRRORED by services/ingest/source.py RESERVED_PATTERNS (TestReservedPrefixesMatchTheIngest),
// which keeps all three out of every search.
var reservedPrefixes = []string{"identity/", "share/", ".aura-trash/", ".aura-reports/", objectstore.PreviewsPrefix}

// IsReservedPath reports whether a caller-supplied path addresses Aura's own storage. It is
// exported because the upload and download handlers reach the bucket through a different
// seam than the browser and must apply the same rule -- otherwise the tree is merely hidden,
// which is not the same as protected.
func IsReservedPath(key string) bool { return reserved(key) }

// reserved reports whether key is inside storage the user does not own the layout of.
func reserved(key string) bool {
	key = strings.TrimPrefix(key, "/")
	for _, prefix := range reservedPrefixes {
		if key == strings.TrimSuffix(prefix, "/") || strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

// resolveStore returns the store and bucket that BELONG to identityID.
//
// Every read and every write goes through here, which is the point: the resolver is the
// ownership gate, so no operation can reach another identity's bucket even if a caller
// hands it a key from one. A nil resolver is the pre-provisioning deployment, where the
// shared bucket is the only bucket.
func (b *Browser) resolveStore(
	ctx context.Context, identityID string,
) (objectstore.Store, string, error) {
	if b == nil || b.Objects == nil {
		return nil, "", ErrBrowserUnconfigured
	}
	if strings.TrimSpace(identityID) == "" {
		return nil, "", errors.New("assets: identity is required to reach a bucket")
	}
	if b.PerIdentity == nil {
		return b.Objects, b.SharedBucket, nil
	}
	store, bucket, err := b.PerIdentity.ResolveForIdentity(ctx, b.Objects, identityID)
	if err != nil {
		return nil, "", err
	}
	return store, bucket, nil
}

// List returns one folder's contents for identityID, all of them or an error.
//
// The delimiter is always "/": a listing without one returns every key in the bucket, which
// for a browser is both the wrong shape and an unbounded read of somebody's whole corpus.
//
// The file manager has no "more" control, so a short listing reads as the whole folder: a
// fixed page of 200 once let a select-all-and-delete leave 463 of 736 files behind a folder
// that looked empty (2026-10-18). Past maxFolderFanout, the cap every folder operation keeps,
// the listing refuses instead.
func (b *Browser) List(ctx context.Context, identityID, prefix string) (BrowseResult, error) {
	if b == nil || b.Objects == nil {
		return BrowseResult{}, ErrBrowserUnconfigured
	}
	if strings.TrimSpace(identityID) == "" {
		return BrowseResult{}, errors.New("assets: identity is required to browse files")
	}
	prefix = normalizeBrowsePrefix(prefix)

	store, bucket, err := b.resolveStore(ctx, identityID)
	if err != nil {
		return BrowseResult{}, err
	}

	objects, err := store.List(ctx, objectstore.ListRequest{
		Bucket: bucket, Prefix: prefix, Delimiter: "/", Limit: maxFolderFanout + 1,
	})
	if err != nil {
		return BrowseResult{}, err
	}
	if len(objects) > maxFolderFanout {
		return BrowseResult{}, ErrTooManyObjects
	}

	entries := make([]BrowseEntry, 0, len(objects))
	for _, object := range objects {
		relative := strings.TrimPrefix(object.Ref.Key, prefix)
		// The prefix itself comes back as a zero-length key when a folder marker object
		// exists. It is the folder being viewed, not an entry inside it.
		if relative == "" {
			continue
		}
		// Aura's own storage is not the user's to browse; see reservedPrefixes.
		if reserved(object.Ref.Key) {
			continue
		}
		entries = append(entries, BrowseEntry{
			Key:        relative,
			Folder:     strings.HasSuffix(relative, "/"),
			SizeBytes:  object.Attrs.SizeBytes,
			ModifiedAt: object.Attrs.ModifiedAt,
		})
	}
	return BrowseResult{Bucket: bucket, Prefix: prefix, Entries: entries}, nil
}

// normalizeBrowsePrefix makes a caller-supplied path safe to concatenate.
//
// path.Clean collapses "..", so "a/../../etc" cannot climb out of the bucket, and a leading
// slash is dropped because an S3 key never starts with one -- a prefix of "/x/" silently
// matches nothing, which reads as an empty folder rather than as the mistake it is.
func normalizeBrowsePrefix(prefix string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || prefix == "/" {
		return ""
	}
	prefix = path.Clean("/" + prefix)
	prefix = strings.TrimPrefix(prefix, "/")
	if prefix == "" || prefix == "." {
		return ""
	}
	// A prefix always addresses a FOLDER here, so it always ends in "/". Guessing from the
	// name instead -- "it has a dot, so it is a file" -- got a folder called "v1.2" wrong:
	// the listing would have matched every sibling starting with those characters and every
	// key would have come back relative to the wrong parent.
	return prefix + "/"
}
