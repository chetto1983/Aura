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
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chetto1983/aura/internal/objectstore"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

func hashOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// previewBuckets gives each identity a bucket of its own over one store, as the per-identity
// resolver does, and fails the reads or the writes a test asks it to.
type previewBuckets struct {
	*objectstore.FakeStore
	openErr, putErr error
}

func newPreviewBuckets() *previewBuckets {
	return &previewBuckets{FakeStore: objectstore.NewFake()}
}

func (b *previewBuckets) OpenObject(ctx context.Context, identityID, key string) (io.ReadCloser, string, error) {
	if b.openErr != nil {
		return nil, "", b.openErr
	}
	body, attrs, err := b.Get(ctx, objectstore.ObjectRef{Bucket: identityID, Key: key})
	return body, attrs.MIMEType, err
}

func (b *previewBuckets) PutObject(ctx context.Context, identityID, key, mimeType string, size int64, body io.Reader) error {
	if b.putErr != nil {
		return b.putErr
	}
	_, err := b.Put(ctx, objectstore.ObjectRef{Bucket: identityID, Key: key}, body, objectstore.PutOptions{MIMEType: mimeType, Size: size})
	return err
}

func (b *previewBuckets) hold(t *testing.T, identityID, hash string, png []byte) {
	t.Helper()
	if err := b.PutObject(t.Context(), identityID, objectstore.DocumentPreviewKey(hash), "image/png", int64(len(png)), bytes.NewReader(png)); err != nil {
		t.Fatal(err)
	}
}

func (b *previewBuckets) keys(t *testing.T, identityID string) []string {
	t.Helper()
	objects, err := b.List(context.Background(), objectstore.ListRequest{Bucket: identityID})
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	for _, object := range objects {
		keys = append(keys, object.Ref.Key)
	}
	return keys
}

func (b *previewBuckets) held(t *testing.T, identityID, hash string) []byte {
	t.Helper()
	body, mime, err := b.OpenObject(context.Background(), identityID, objectstore.DocumentPreviewKey(hash))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(body)
	if err != nil || mime != "image/png" {
		t.Fatalf("kept as %q, %v", mime, err)
	}
	return data
}

// noDrawing is a restarted Aura whose box must not be asked for the picture.
type noDrawing struct{ t *testing.T }

func (n noDrawing) Preview(context.Context, string, string, PreviewSource) ([]byte, error) {
	n.t.Error("a kept picture was drawn again")
	return nil, ErrPreviewUnavailable
}

// drawer reads its source, waits for gate when there is one, and answers png.
type drawer struct {
	drawn atomic.Int32
	gate  chan struct{}
	done  func()
	png   []byte
}

func (d *drawer) Preview(ctx context.Context, _, _ string, open PreviewSource) ([]byte, error) {
	d.drawn.Add(1)
	body, _, err := open(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(io.Discard, body); err != nil {
		return nil, err
	}
	if err := body.Close(); err != nil {
		return nil, err
	}
	if d.gate != nil {
		select {
		case <-d.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if d.done != nil {
		d.done()
	}
	return d.png, nil
}

func captureDocumentWarnings(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

func TestAPictureIsDrawnOnceAndServedWithoutTheBoxAfterARestart(t *testing.T) {
	box, buckets := newPreviewBox(t), newPreviewBuckets()
	logs := captureDocumentWarnings(t)
	drawn, err := NewKeptPreviews(NewCraftPreviews(box), buckets).
		Preview(t.Context(), "owner", "contract.pdf", hashOf("pdf"), previewSource("pdf"))
	if err != nil || !drawn.Exact || !bytes.Equal(drawn.PNG, box.output) {
		t.Fatalf("drawn = %d bytes, exact %v, %v", len(drawn.PNG), drawn.Exact, err)
	}
	if logs.Len() != 0 {
		t.Fatalf("a first drawing is no fault, logged %s", logs)
	}
	if got, want := buckets.keys(t, "owner"), []string{".aura-previews/v1/" + hashOf("pdf") + ".png"}; !slices.Equal(got, want) {
		t.Fatalf("kept %v, want %v", got, want)
	}
	if !bytes.Equal(buckets.held(t, "owner", hashOf("pdf")), box.output) {
		t.Fatal("what was kept is not what was drawn")
	}
	restarted := NewKeptPreviews(noDrawing{t}, buckets)
	// A rename keeps the content, so it keeps the picture.
	for _, name := range []string{"contract.pdf", "Contratto ACME.pdf"} {
		again, err := restarted.Preview(t.Context(), "owner", name, hashOf("pdf"), nil)
		if err != nil || !again.Exact || !bytes.Equal(again.PNG, box.output) {
			t.Fatalf("%s = %d bytes, exact %v, %v", name, len(again.PNG), again.Exact, err)
		}
	}
}

func TestAChangedFileGetsAPictureOfItsOwn(t *testing.T) {
	buckets := newPreviewBuckets()
	first, second := previewPixels(t, 480, 240), previewPixels(t, 240, 480)
	for _, version := range []struct {
		body string
		png  []byte
	}{{"one", first}, {"two", second}} {
		draw := &drawer{png: version.png}
		if _, err := NewKeptPreviews(draw, buckets).Preview(t.Context(), "owner", "a.pdf", hashOf(version.body), previewSource(version.body)); err != nil || draw.drawn.Load() != 1 {
			t.Fatalf("%s: drawn %d times, %v", version.body, draw.drawn.Load(), err)
		}
	}
	if !bytes.Equal(buckets.held(t, "owner", hashOf("one")), first) || !bytes.Equal(buckets.held(t, "owner", hashOf("two")), second) {
		t.Fatal("the two contents share a picture")
	}
}

func TestAnotherIdentityNeverGetsAKeptPicture(t *testing.T) {
	buckets := newPreviewBuckets()
	buckets.hold(t, "one", hashOf("same"), previewPixels(t, 10, 10))
	mine := &drawer{png: previewPixels(t, 20, 20)}
	got, err := NewKeptPreviews(mine, buckets).Preview(t.Context(), "two", "a.pdf", hashOf("same"), previewSource("same"))
	if err != nil || !bytes.Equal(got.PNG, mine.png) || mine.drawn.Load() != 1 {
		t.Fatalf("the second identity drew %d times, %v", mine.drawn.Load(), err)
	}
}

// A document with no hash, and one replaced since the index read it, are drawn as before: a
// picture kept under a hash that is not its content's would be shown for that content for good.
func TestAPictureThatNoHashNamesIsDrawnAndNotKept(t *testing.T) {
	for name, hash := range map[string]string{"no hash": "", "replaced since": hashOf("the old bytes")} {
		buckets, draw := newPreviewBuckets(), &drawer{png: previewPixels(t, 10, 10)}
		k := NewKeptPreviews(draw, buckets)
		for range 2 {
			got, err := k.Preview(t.Context(), "owner", "a.pdf", hash, previewSource("the new bytes"))
			if err != nil || got.Exact || !bytes.Equal(got.PNG, draw.png) {
				t.Fatalf("%s: exact %v, %v", name, got.Exact, err)
			}
		}
		if keys := buckets.keys(t, "owner"); draw.drawn.Load() != 2 || len(keys) != 0 {
			t.Fatalf("%s: drawn %d times, kept %v", name, draw.drawn.Load(), keys)
		}
	}
}

func TestOnlyAGoodPictureIsKept(t *testing.T) {
	for _, failure := range []string{"route", "source", "script", "run", "output", "cleanup", "corrupt", "empty", "cancelled", "timeout"} {
		t.Run(failure, func(t *testing.T) {
			box, buckets := newPreviewBox(t), newPreviewBuckets()
			box.fail = failure
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch failure {
			case "corrupt":
				box.output = []byte("<svg>active</svg>")
			case "empty":
				box.output = nil
			case "cancelled":
				cancel()
			case "timeout":
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, -time.Second)
				defer stop()
			}
			got, err := NewKeptPreviews(NewCraftPreviews(box), buckets).
				Preview(ctx, "owner", "a.pdf", hashOf("pdf"), previewSource("pdf"))
			if err == nil || got.PNG != nil {
				t.Fatalf("picture = %d bytes, %v", len(got.PNG), err)
			}
			if keys := buckets.keys(t, "owner"); len(keys) != 0 {
				t.Fatalf("kept %v", keys)
			}
		})
	}
	t.Run("unsupported", func(t *testing.T) {
		buckets := newPreviewBuckets()
		buckets.openErr = errors.New("must not be read")
		logs := captureDocumentWarnings(t)
		_, err := NewKeptPreviews(NewCraftPreviews(newPreviewBox(t)), buckets).
			Preview(t.Context(), "owner", "a.exe", hashOf("pdf"), previewSource("pdf"))
		if !errors.Is(err, ErrPreviewUnsupported) || len(buckets.keys(t, "owner")) != 0 || logs.Len() != 0 {
			t.Fatalf("unsupported = %v, kept %v, logged %s", err, buckets.keys(t, "owner"), logs)
		}
	})
}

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

func TestABrokenKeptPictureIsDrawnAgainAndReplaced(t *testing.T) {
	good := previewPixels(t, 480, 240)
	for name, stored := range map[string][]byte{
		"empty":           {},
		"not a picture":   []byte("<html>"),
		"cut short":       good[:len(good)-20],
		"too many pixels": previewPixels(t, 481, 1),
		"too many bytes":  append(slices.Clone(good), make([]byte, previewOutputLimit+1-len(good))...),
	} {
		t.Run(name, func(t *testing.T) {
			buckets, draw := newPreviewBuckets(), &drawer{png: good}
			buckets.hold(t, "owner", hashOf("pdf"), stored)
			got, err := NewKeptPreviews(draw, buckets).Preview(t.Context(), "owner", "a.pdf", hashOf("pdf"), previewSource("pdf"))
			if err != nil || draw.drawn.Load() != 1 || !bytes.Equal(got.PNG, good) {
				t.Fatalf("drawn %d times, %v", draw.drawn.Load(), err)
			}
			if !bytes.Equal(buckets.held(t, "owner", hashOf("pdf")), good) {
				t.Fatal("the broken picture stayed")
			}
		})
	}
}

func TestAKeptPictureOfExactlyTheLimitIsServed(t *testing.T) {
	stored := previewPixels(t, 10, 10)
	stored = append(stored, make([]byte, previewOutputLimit-len(stored))...)
	buckets := newPreviewBuckets()
	buckets.hold(t, "owner", hashOf("pdf"), stored)
	if got, err := NewKeptPreviews(noDrawing{t}, buckets).Preview(t.Context(), "owner", "a.pdf", hashOf("pdf"), nil); err != nil || !bytes.Equal(got.PNG, stored) {
		t.Fatalf("picture = %d bytes, %v", len(got.PNG), err)
	}
}

func TestAStoreThatFailsStillGivesThePictureAndIsLogged(t *testing.T) {
	for name, c := range map[string]struct {
		openErr, putErr error
		logged          string
	}{
		"the write fails": {putErr: errors.New("garage is full"), logged: "garage is full"},
		"the read fails":  {openErr: errors.New("garage is down"), logged: "garage is down"},
	} {
		t.Run(name, func(t *testing.T) {
			buckets, draw := newPreviewBuckets(), &drawer{png: previewPixels(t, 10, 10)}
			buckets.openErr, buckets.putErr = c.openErr, c.putErr
			logs := captureDocumentWarnings(t)
			got, err := NewKeptPreviews(draw, buckets).Preview(t.Context(), "owner", "a.pdf", hashOf("pdf"), previewSource("pdf"))
			if err != nil || !got.Exact || !bytes.Equal(got.PNG, draw.png) {
				t.Fatalf("picture = %d bytes, exact %v, %v", len(got.PNG), got.Exact, err)
			}
			if !strings.Contains(logs.String(), c.logged) {
				t.Fatalf("log = %q, want %q", logs, c.logged)
			}
		})
	}
}

// hangingBuckets answers no read and no write until its caller gives up.
type hangingBuckets struct{}

func (hangingBuckets) OpenObject(ctx context.Context, _, _ string) (io.ReadCloser, string, error) {
	<-ctx.Done()
	return nil, "", ctx.Err()
}

func (hangingBuckets) PutObject(ctx context.Context, _, _, _ string, _ int64, _ io.Reader) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestAStoreThatHangsHoldsThePictureOnlyForItsTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		draw, start := &drawer{png: previewPixels(t, 10, 10)}, time.Now()
		got, err := NewKeptPreviews(draw, hangingBuckets{}).Preview(t.Context(), "owner", "a.pdf", hashOf("pdf"), previewSource("pdf"))
		if waited := time.Since(start); err != nil || !bytes.Equal(got.PNG, draw.png) || waited != 2*previewStoreTimeout {
			t.Fatalf("picture = %d bytes after %s, %v", len(got.PNG), waited, err)
		}
	})
}

// A person who leaves once the page is drawn does not lose it: it is there at the next visit.
func TestAPictureFinishedForSomeoneWhoLeftIsKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		buckets, draw := newPreviewBuckets(), &drawer{png: previewPixels(t, 10, 10), done: cancel}
		if _, err := NewKeptPreviews(draw, buckets).Preview(ctx, "owner", "a.pdf", hashOf("pdf"), previewSource("pdf")); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		synctest.Wait()
		if !bytes.Equal(buckets.held(t, "owner", hashOf("pdf")), draw.png) {
			t.Fatal("the finished picture was lost")
		}
	})
}

// Whoever leaves goes at once, the one who asked second too.
func TestARequestThatLeavesDoesNotWaitForTheDrawing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		buckets, draw := newPreviewBuckets(), &drawer{png: previewPixels(t, 10, 10), gate: make(chan struct{})}
		k := NewKeptPreviews(draw, buckets)
		first := make(chan error, 1)
		go func() {
			_, err := k.Preview(t.Context(), "owner", "a.pdf", hashOf("pdf"), previewSource("pdf"))
			first <- err
		}()
		synctest.Wait()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		start := time.Now()
		go func() {
			time.Sleep(10 * time.Second)
			close(draw.gate)
		}()
		if _, err := k.Preview(ctx, "owner", "a.pdf", hashOf("pdf"), previewSource("pdf")); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Second {
			t.Fatalf("second = %v after %s", err, time.Since(start))
		}
		if err := <-first; err != nil || draw.drawn.Load() != 1 {
			t.Fatalf("first = %v after %d drawings", err, draw.drawn.Load())
		}
	})
}

// A document that breaks a decoder fails alone: nothing above a drawing recovers, and the daemon
// would start again onto the same document.
func TestADocumentThatPanicsTheDrawingIsAnInvalidOne(t *testing.T) {
	buckets, draw := newPreviewBuckets(), &drawer{done: func() { panic("index out of range") }}
	_, err := NewKeptPreviews(draw, buckets).Preview(t.Context(), "owner", "a.tiff", hashOf("tiff"), previewSource("tiff"))
	if !errors.Is(err, ErrPreviewInvalid) || !strings.Contains(err.Error(), "index out of range") || len(buckets.keys(t, "owner")) != 0 {
		t.Fatalf("err = %v, kept %v", err, buckets.keys(t, "owner"))
	}
}

func TestTwoRequestsForOnePictureDrawItOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		buckets, draw := newPreviewBuckets(), &drawer{png: previewPixels(t, 10, 10), gate: make(chan struct{})}
		k := NewKeptPreviews(draw, buckets)
		answers := make(chan error, 2)
		for range 2 {
			go func() {
				got, err := k.Preview(t.Context(), "owner", "a.pdf", hashOf("pdf"), previewSource("pdf"))
				if err == nil && (!got.Exact || !bytes.Equal(got.PNG, draw.png)) {
					err = errors.New("not the picture")
				}
				answers <- err
			}()
		}
		synctest.Wait()
		close(draw.gate)
		if err := errors.Join(<-answers, <-answers); err != nil || draw.drawn.Load() != 1 {
			t.Fatalf("drawn %d times, %v", draw.drawn.Load(), err)
		}
	})
}

func TestACancelledFirstRequestDoesNotFailTheSecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		buckets, draw := newPreviewBuckets(), &drawer{png: previewPixels(t, 10, 10), gate: make(chan struct{})}
		k := NewKeptPreviews(draw, buckets)
		ask := func(ctx context.Context) chan error {
			answer := make(chan error, 1)
			go func() {
				_, err := k.Preview(ctx, "owner", "a.pdf", hashOf("pdf"), previewSource("pdf"))
				answer <- err
			}()
			synctest.Wait()
			return answer
		}
		leaving, leave := context.WithCancel(t.Context())
		first, second := ask(leaving), ask(t.Context())
		if draw.drawn.Load() != 1 {
			t.Fatalf("two requests drew %d times", draw.drawn.Load())
		}
		leave()
		if err := <-first; !errors.Is(err, context.Canceled) {
			t.Fatalf("first = %v", err)
		}
		synctest.Wait()
		if keys := buckets.keys(t, "owner"); len(keys) != 0 {
			t.Fatalf("a cancelled drawing kept %v", keys)
		}
		close(draw.gate)
		if err := <-second; err != nil || draw.drawn.Load() != 2 {
			t.Fatalf("second = %v after %d drawings", err, draw.drawn.Load())
		}
		if !bytes.Equal(buckets.held(t, "owner", hashOf("pdf")), draw.png) {
			t.Fatal("the second request's picture was not kept")
		}
	})
}

// slowBox takes its time over each native command, and is cut when its context ends.
type slowBox struct {
	*previewBox
	takes time.Duration
	runs  int
}

func (b *slowBox) RunPreview(ctx context.Context, h usersandbox.BoxHandle, req usersandbox.ExecRequest) ([]byte, error) {
	if strings.Contains(req.Command, "-cli") {
		b.runs++
		select {
		case <-time.After(b.takes):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return b.previewBox.RunPreview(ctx, h, req)
}

// The first look at an old library asks for a page at once, 50 pictures of 1.2 s (measured
// 2026-12-30): each waits for its turn, and none is given up because of those before it. Every one is
// asked for twice, as two open pages do, and drawn once.
func TestAPageOfOldDocumentsIsDrawnWhole(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		box, buckets := &slowBox{previewBox: newPreviewBox(t), takes: 1200 * time.Millisecond}, newPreviewBuckets()
		k, answers, start := NewKeptPreviews(NewCraftPreviews(box), buckets), make(chan error, 100), time.Now()
		for i := range cap(answers) {
			body := "paper " + strconv.Itoa(i/2)
			go func() {
				got, err := k.Preview(t.Context(), "owner", "a.pdf", hashOf(body), previewSource(body))
				if err == nil && (!got.Exact || !bytes.Equal(got.PNG, box.output)) {
					err = errors.New("not the picture")
				}
				answers <- err
			}()
		}
		var failed []error
		for range cap(answers) {
			if err := <-answers; err != nil {
				failed = append(failed, err)
			}
		}
		if len(failed) != 0 || box.runs != 50 || time.Since(start) != time.Minute {
			t.Fatalf("%d of 100 failed (%v), %d drawings in %s", len(failed), errors.Join(failed...), box.runs, time.Since(start))
		}
	})
}

// The limit is the drawing's: one that never ends is cut at 30 s, and the next has its own 30.
func TestTheLimitStartsWithTheDrawing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		box := &slowBox{previewBox: newPreviewBox(t), takes: time.Hour}
		p, start := NewCraftPreviews(box), time.Now()
		answers := make(chan error, 2)
		ask := func() {
			_, err := p.Preview(t.Context(), "owner", "a.pdf", previewSource("pdf"))
			answers <- err
		}
		go ask()
		synctest.Wait()
		go ask()
		for turn := 1; turn <= 2; turn++ {
			if err := <-answers; !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Duration(turn)*previewTimeout {
				t.Fatalf("answer %d = %v after %s", turn, err, time.Since(start))
			}
		}
	})
}

func TestAKeptPictureDoesNotWaitForTheDrawingSlot(t *testing.T) {
	box, buckets := newPreviewBox(t), newPreviewBuckets()
	k := NewKeptPreviews(NewCraftPreviews(box), buckets)
	buckets.hold(t, "owner", hashOf("kept"), box.output)
	box.block, box.entered = make(chan struct{}), make(chan struct{})
	slow := make(chan error, 1)
	go func() {
		_, err := k.Preview(t.Context(), "owner", "slow.pdf", hashOf("slow"), previewSource("slow"))
		slow <- err
	}()
	<-box.entered
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	got, err := k.Preview(ctx, "owner", "kept.pdf", hashOf("kept"), previewSource("kept"))
	if err != nil || !bytes.Equal(got.PNG, box.output) {
		t.Errorf("kept picture = %d bytes, %v", len(got.PNG), err)
	}
	close(box.block)
	if err := <-slow; err != nil {
		t.Fatal(err)
	}
}
