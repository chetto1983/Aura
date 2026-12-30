package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/objectstore"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

// bucketPerIdentity resolves each identity to a bucket named after it.
type bucketPerIdentity struct{}

func (bucketPerIdentity) Resolve(ctx context.Context) (objectstore.Credentials, error) {
	return objectstore.Credentials{Bucket: "of-" + identityctx.IdentityID(ctx)}, nil
}

type countedChanges struct{ keys []string }

func (c *countedChanges) Record(_ context.Context, _ string, ref objectstore.ObjectRef, _ string) error {
	c.keys = append(c.keys, ref.Key)
	return nil
}

// readingDrawer draws one picture of any source, and counts.
type readingDrawer struct {
	png   []byte
	drawn int
}

func (d *readingDrawer) Preview(ctx context.Context, _, _ string, open documents.PreviewSource) ([]byte, error) {
	d.drawn++
	body, _, err := open(ctx)
	if err != nil {
		return nil, err
	}
	_, err = io.Copy(io.Discard, body)
	return d.png, errors.Join(err, body.Close())
}

// The accessor of the person's files keeps the picture in their own bucket, where a restarted Aura
// finds it, and the ingest is told nothing.
func TestAPictureIsKeptInThePersonsBucketAndWakesNoIngest(t *testing.T) {
	const one, two = "5b1c1f9e-2d43-4b8a-9a43-6f1d2c3b4a5e", "6b1c1f9e-2d43-4b8a-9a43-6f1d2c3b4a5e"
	store, changes := objectstore.NewFake(), &countedChanges{}
	opener := identityObjectOpener{objects: objectstore.NewFake(), bucket: "shared", resolver: &assets.ObjectResolverBundle{
		Resolver: bucketPerIdentity{}, SharedBucket: "shared", Changes: changes,
		PerIdentityStore: func(objectstore.Credentials) (objectstore.Store, error) { return store, nil },
	}}
	var drawn bytes.Buffer
	if err := png.Encode(&drawn, image.NewGray(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("pdf"))
	hash, drawer := hex.EncodeToString(sum[:]), &readingDrawer{png: drawn.Bytes()}
	open := func(context.Context) (io.ReadCloser, int64, error) {
		return io.NopCloser(strings.NewReader("pdf")), 3, nil
	}
	for _, step := range []struct {
		identity string
		drawn    int
	}{{one, 1}, {one, 1}, {two, 2}} {
		picture, err := documents.NewKeptPreviews(drawer, opener).Preview(t.Context(), step.identity, "a.pdf", hash, open)
		if err != nil || !picture.Exact || !bytes.Equal(picture.PNG, drawn.Bytes()) || drawer.drawn != step.drawn {
			t.Fatalf("%s: drawn %d times, want %d; %v", step.identity, drawer.drawn, step.drawn, err)
		}
		if _, err := store.Head(t.Context(), objectstore.ObjectRef{Bucket: "of-" + step.identity, Key: objectstore.DocumentPreviewKey(hash)}); err != nil {
			t.Fatal(err)
		}
	}
	if len(changes.keys) != 0 {
		t.Fatalf("the ingest was told of %v", changes.keys)
	}
}

func TestCraftPreviewCancelledBeforeCommandStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := (craftPreviewSandbox{}).RunPreview(ctx, usersandbox.BoxHandle{}, usersandbox.ExecRequest{Command: "sleep 30"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled start must preserve cancellation: %v", err)
	}
}

func TestCraftPreviewUnconfirmedExitOverridesCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := previewExitError(ctx, usersandbox.ErrExecUnconfirmed)
	if !errors.Is(err, usersandbox.ErrExecUnconfirmed) || !errors.Is(err, documents.ErrPreviewUnavailable) {
		t.Fatalf("unconfirmed exit was masked by cancellation: %v", err)
	}
}
