package documents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/objectstore"
	"golang.org/x/sync/singleflight"
)

// previewStoreTimeout bounds one read or write of a kept picture: a store that hangs must not
// hold a picture that can be drawn, or one that already is.
const previewStoreTimeout = 5 * time.Second

// failedDrawingRest is how long a document whose drawing failed is not drawn again. A paper that breaks
// its converter holds the one drawing slot of the installation for up to previewTimeout, and its card
// asks at every look. It is short because a box that starts slowly fails in the same way.
const failedDrawingRest = 15 * time.Minute

// PreviewObjects reads and writes one object in an identity's own bucket.
type PreviewObjects interface {
	OpenObject(ctx context.Context, identityID, key string) (io.ReadCloser, string, error)
	PutObject(ctx context.Context, identityID, key, mimeType string, size int64, body io.Reader) error
}

// PreviewDrawer draws a document's picture from its bytes, as CraftPreviews does.
type PreviewDrawer interface {
	Preview(ctx context.Context, identityID, fileName string, open PreviewSource) ([]byte, error)
}

// Picture is a document's drawn page. Exact says it shows the content whose hash it was asked by,
// so that hash names it.
type Picture struct {
	PNG   []byte
	Exact bool
}

// KeptPreviews draws a picture once and keeps it in the identity's own bucket, under the hash of
// the content it shows.
type KeptPreviews struct {
	draw    PreviewDrawer
	objects PreviewObjects
	flights singleflight.Group
	mu      sync.Mutex
	failed  map[string]failedDrawing
}

type failedDrawing struct {
	err   error
	until time.Time
}

// NewKeptPreviews keeps what draw draws in objects.
func NewKeptPreviews(draw PreviewDrawer, objects PreviewObjects) *KeptPreviews {
	return &KeptPreviews{draw: draw, objects: objects, failed: map[string]failedDrawing{}}
}

// Preview returns the picture of the document whose indexed bytes have contentHash, kept or drawn
// now. The caller has already found the document in identityID's library.
func (k *KeptPreviews) Preview(ctx context.Context, identityID, fileName, contentHash string, open PreviewSource) (Picture, error) {
	kind, _ := previewKind(fileName)
	if kind == "" {
		return Picture{}, ErrPreviewUnsupported
	}
	if contentHash == "" {
		body, err := k.draw.Preview(ctx, identityID, fileName, open)
		return Picture{PNG: body}, err
	}
	drawing := identityID + "/" + contentHash + "/" + kind
	for {
		leading := false
		flight := k.flights.DoChan(identityID+"/"+contentHash, func() (picture any, err error) {
			leading = true
			// A document can break a decoder, and nothing above this goroutine recovers.
			defer func() {
				if broken := recover(); broken != nil {
					picture, err = Picture{}, fmt.Errorf("%w: the drawing panicked: %v", ErrPreviewInvalid, broken)
					k.remember(ctx, drawing, err)
				}
			}()
			return k.keptOrDrawn(ctx, identityID, fileName, contentHash, drawing, open)
		})
		select {
		case <-ctx.Done():
			return Picture{}, ctx.Err()
		case drawn := <-flight:
			// Whoever was drawing it has left, and this request is still waiting for it.
			if !leading && errors.Is(drawn.Err, context.Canceled) && ctx.Err() == nil {
				continue
			}
			return drawn.Val.(Picture), drawn.Err
		}
	}
}

func (k *KeptPreviews) keptOrDrawn(ctx context.Context, identityID, fileName, contentHash, drawing string, open PreviewSource) (Picture, error) {
	key := objectstore.DocumentPreviewKey(contentHash)
	body, err := k.kept(ctx, identityID, key)
	if err == nil {
		return Picture{PNG: body, Exact: true}, nil
	}
	if ctx.Err() != nil {
		return Picture{}, ctx.Err()
	}
	if !objectstore.IsNotFound(err) {
		slog.Warn("documents: a kept picture cannot be used and is drawn again", "identity_id", identityID, "key", key, "err", err)
	}
	if err := k.failure(drawing); err != nil {
		return Picture{}, err
	}
	drawnFrom := sha256.New()
	body, err = k.draw.Preview(ctx, identityID, fileName, func(ctx context.Context) (io.ReadCloser, int64, error) {
		source, size, err := open(ctx)
		if err != nil {
			return nil, 0, err
		}
		return struct {
			io.Reader
			io.Closer
		}{io.TeeReader(source, drawnFrom), source}, size, nil
	})
	if err != nil {
		k.remember(ctx, drawing, err)
		return Picture{}, err
	}
	// The index names the bytes it last read. A file replaced since is shown as it is now, and its
	// picture is kept once the index has caught up.
	if hex.EncodeToString(drawnFrom.Sum(nil)) != contentHash {
		return Picture{PNG: body}, nil
	}
	if err := k.keep(ctx, identityID, key, body); err != nil {
		slog.Warn("documents: a drawn picture was not kept", "identity_id", identityID, "key", key, "err", err)
	}
	return Picture{PNG: body, Exact: true}, nil
}

// failure is why the drawing failed the last time, while it rests.
func (k *KeptPreviews) failure(drawing string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if last := k.failed[drawing]; time.Now().Before(last.until) {
		return last.err
	}
	return nil
}

// remember lets a drawing rest when the document is what failed it: bytes no app draws, too large a
// picture, or the whole of previewTimeout. A person who left, a store or a box that is not there say
// nothing of the document.
func (k *KeptPreviews) remember(ctx context.Context, drawing string, err error) {
	tooSlow := errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil
	ofTheDocument := errors.Is(err, ErrPreviewInvalid) || errors.Is(err, ErrPreviewTooLarge) || tooSlow
	if !ofTheDocument || errors.Is(err, ErrPreviewUnavailable) {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	now := time.Now()
	maps.DeleteFunc(k.failed, func(_ string, last failedDrawing) bool { return !now.Before(last.until) })
	k.failed[drawing] = failedDrawing{err: err, until: now.Add(failedDrawingRest)}
}

func (k *KeptPreviews) kept(ctx context.Context, identityID, key string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, previewStoreTimeout)
	defer cancel()
	object, _, err := k.objects.OpenObject(ctx, identityID, key)
	if err != nil {
		return nil, err
	}
	defer func() { _ = object.Close() }()
	body, err := io.ReadAll(io.LimitReader(object, previewOutputLimit+1))
	if err != nil {
		return nil, err
	}
	return body, checkPreviewPNG(body)
}

// keep stores a finished picture even when the person who asked has just left: it is whole, and
// the next visit finds it.
func (k *KeptPreviews) keep(ctx context.Context, identityID, key string, body []byte) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), previewStoreTimeout)
	defer cancel()
	return k.objects.PutObject(ctx, identityID, key, "image/png", int64(len(body)), bytes.NewReader(body))
}
