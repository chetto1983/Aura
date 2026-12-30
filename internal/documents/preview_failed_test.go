package documents

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// failingDrawer reads the document and fails with err.
type failingDrawer struct {
	drawer
	err error
}

func (d *failingDrawer) Preview(ctx context.Context, identityID, name string, open PreviewSource) ([]byte, error) {
	if _, err := d.drawer.Preview(ctx, identityID, name, open); err != nil {
		return nil, err
	}
	return nil, d.err
}

func TestADocumentThatCannotBeDrawnIsNotTriedAtEveryLook(t *testing.T) {
	for name, c := range map[string]struct {
		err   error
		rests bool
	}{
		"no app draws it":   {fmt.Errorf("%w: archive", ErrPreviewInvalid), true},
		"too large":         {ErrPreviewTooLarge, true},
		"it takes too long": {context.DeadlineExceeded, true},
		"no box":            {ErrPreviewUnavailable, false},
		"a kill not known":  {errors.Join(ErrPreviewUnavailable, context.DeadlineExceeded), false},
		"the store":         {errors.New("garage is down"), false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				draw := &failingDrawer{err: c.err}
				k := NewKeptPreviews(draw, newPreviewBuckets())
				look := func(owner, body string, want int32) {
					t.Helper()
					if _, err := k.Preview(t.Context(), owner, "a.pdf", hashOf(body), previewSource(body)); !errors.Is(err, c.err) {
						t.Fatalf("a look answers %v, want %v", err, c.err)
					}
					if got := draw.drawn.Load(); got != want {
						t.Fatalf("drawn %d times, want %d", got, want)
					}
				}
				look("owner", "pdf", 1)
				if !c.rests {
					look("owner", "pdf", 2)
					return
				}
				look("owner", "pdf", 1)
				// Another content, and another person's, are other drawings.
				look("owner", "new bytes", 2)
				look("other", "pdf", 3)
				time.Sleep(failedDrawingRest)
				look("owner", "pdf", 4)
				if len(k.failed) != 1 {
					t.Fatalf("%d failures remembered, want the last alone", len(k.failed))
				}
			})
		})
	}
}

// Whoever leaves in the middle says nothing of the document.
func TestALookGivenUpIsNoFailureOfTheDocument(t *testing.T) {
	k := NewKeptPreviews(&failingDrawer{err: context.DeadlineExceeded}, newPreviewBuckets())
	ctx, leave := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer leave()
	k.remember(ctx, "owner/x/pdf", context.DeadlineExceeded)
	k.remember(ctx, "owner/x/pdf", context.Canceled)
	if err := k.failure("owner/x/pdf"); err != nil {
		t.Fatalf("remembered %v", err)
	}
}

// A document that breaks a decoder fails alone: nothing above a drawing recovers, and the daemon
// would start again onto the same document. It rests like any other that cannot be drawn.
func TestADocumentThatPanicsTheDrawingIsAnInvalidOne(t *testing.T) {
	buckets, draw := newPreviewBuckets(), &drawer{done: func() { panic("index out of range") }}
	k := NewKeptPreviews(draw, buckets)
	for range 2 {
		_, err := k.Preview(t.Context(), "owner", "a.tiff", hashOf("tiff"), previewSource("tiff"))
		if !errors.Is(err, ErrPreviewInvalid) || !strings.Contains(err.Error(), "index out of range") || len(buckets.keys(t, "owner")) != 0 {
			t.Fatalf("err = %v, kept %v", err, buckets.keys(t, "owner"))
		}
	}
	if got := draw.drawn.Load(); got != 1 {
		t.Fatalf("drawn %d times, want once", got)
	}
}
