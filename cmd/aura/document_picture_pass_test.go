package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/objectstore"
)

// undrawnShelf holds the documents whose picture was not tried, the next one first.
type undrawnShelf struct {
	waiting  []docfields.Undrawn
	tried    []string
	writeErr error
}

func (s *undrawnShelf) PictureDue(ctx context.Context, _ string) (docfields.Undrawn, bool, error) {
	if ctx.Err() != nil || len(s.waiting) == 0 {
		return docfields.Undrawn{}, false, ctx.Err()
	}
	return s.waiting[0], true, nil
}

func (s *undrawnShelf) PictureTried(_ context.Context, _ string, doc docfields.Undrawn) error {
	if s.writeErr != nil {
		return s.writeErr
	}
	s.tried = append(s.tried, doc.SourceKey)
	s.waiting = slices.DeleteFunc(s.waiting, func(d docfields.Undrawn) bool { return d == doc })
	return nil
}

func shelf(names ...string) *undrawnShelf {
	s := &undrawnShelf{}
	for i, name := range names {
		s.waiting = append(s.waiting, docfields.Undrawn{SourceKey: "chat/" + name, FileName: name, ContentHash: fmt.Sprintf("hash-%d", i)})
	}
	return s
}

// scriptedKeeper reads the document and answers with the error its name has, if any. drawing, when
// set, is what happens while it draws.
type scriptedKeeper struct {
	errs    map[string]error
	drawing func(fileName string)
	drawn   []string
}

func (k *scriptedKeeper) Preview(ctx context.Context, identityID, fileName, contentHash string, open documents.PreviewSource) (documents.Picture, error) {
	k.drawn = append(k.drawn, identityID+" "+fileName+" "+contentHash)
	if err := k.errs[fileName]; err != nil {
		return documents.Picture{}, err
	}
	body, size, err := open(ctx)
	if err != nil {
		return documents.Picture{}, err
	}
	defer func() { _ = body.Close() }()
	if data, err := io.ReadAll(body); err != nil || int64(len(data)) != size {
		return documents.Picture{}, fmt.Errorf("read %d of %d bytes: %w", len(data), size, err)
	}
	if k.drawing != nil {
		k.drawing(fileName)
	}
	if ctx.Err() != nil {
		return documents.Picture{}, ctx.Err()
	}
	return documents.Picture{PNG: []byte("png"), Exact: true}, nil
}

// shelfFiles opens every document but the ones that are gone.
type shelfFiles struct{ gone string }

func (f shelfFiles) OpenSeekable(ctx context.Context, identityID, key string) (*objectstore.SeekableObject, agui.FileAttrs, error) {
	store, ref := objectstore.NewFake(), objectstore.ObjectRef{Bucket: identityID, Key: key}
	if key != f.gone {
		if _, err := store.Put(ctx, ref, strings.NewReader("%PDF"), objectstore.PutOptions{}); err != nil {
			return nil, agui.FileAttrs{}, err
		}
	}
	object, err := objectstore.OpenSeekableObject(ctx, store, ref)
	return object, agui.FileAttrs{SizeBytes: 4}, err
}

func picturePass(s *undrawnShelf, k *scriptedKeeper) *documentPicturePass {
	return &documentPicturePass{identityID: "a", library: s, keeper: k, files: shelfFiles{}, papers: workFunc(func() int { return 0 }), now: time.Now}
}

func TestAnArrivedDocumentIsDrawnOnce(t *testing.T) {
	s, k := shelf("nuovo.pdf", "foto.jpg"), &scriptedKeeper{}
	p := picturePass(s, k)
	for pass, want := range []int{1, 1, 0, 0} {
		if n, err := p.ProcessOnce(t.Context()); n != want || err != nil {
			t.Fatalf("pass %d = %d, %v; want %d", pass, n, err, want)
		}
	}
	if want := []string{"a nuovo.pdf hash-0", "a foto.jpg hash-1"}; !slices.Equal(k.drawn, want) {
		t.Fatalf("drawn %v, want %v", k.drawn, want)
	}
}

// A document that cannot be drawn is logged and left: it holds back none behind it, and is not tried
// again.
func TestAPictureThatFailsHoldsNothingBehindIt(t *testing.T) {
	logged := captureLog(t)
	s := shelf("rotto.pdf", "lento.pdf", "sparito.pdf", "vecchio.ppt", "buono.pdf")
	k := &scriptedKeeper{errs: map[string]error{"rotto.pdf": documents.ErrPreviewInvalid, "lento.pdf": context.DeadlineExceeded, "vecchio.ppt": documents.ErrPreviewUnsupported}}
	p := picturePass(s, k)
	p.files = shelfFiles{gone: "chat/sparito.pdf"}
	for range 7 {
		if _, err := p.ProcessOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"chat/rotto.pdf", "chat/lento.pdf", "chat/sparito.pdf", "chat/vecchio.ppt", "chat/buono.pdf"}; !slices.Equal(s.tried, want) || len(k.drawn) != 5 {
		t.Fatalf("tried %v, drawn %v", s.tried, k.drawn)
	}
	if !strings.Contains(logged.String(), documents.ErrPreviewInvalid.Error()) || strings.Contains(logged.String(), "rotto") {
		t.Fatalf("log = %s; want the reason, and no document's name", logged)
	}
}

// A box that cannot be reached is no fault of the documents: they stay due, and are not asked for at
// every pass.
func TestABoxThatIsDownLeavesTheDocumentsDue(t *testing.T) {
	captureLog(t)
	clock := &heatClock{at: time.Unix(1000, 0)}
	s := shelf("nuovo.pdf")
	k := &scriptedKeeper{errs: map[string]error{"nuovo.pdf": fmt.Errorf("%w: no docker", documents.ErrPreviewUnavailable)}}
	p := picturePass(s, k)
	p.now = clock.Now
	for range 3 {
		if n, err := p.ProcessOnce(t.Context()); n != 0 || err != nil {
			t.Fatalf("pass = %d, %v", n, err)
		}
	}
	if len(k.drawn) != 1 || len(s.tried) != 0 {
		t.Fatalf("drawn %v, tried %v", k.drawn, s.tried)
	}
	k.errs = nil
	clock.advance(time.Minute)
	if n, err := p.ProcessOnce(t.Context()); n != 1 || err != nil || len(s.tried) != 1 {
		t.Fatalf("once it is back = %d, %v, tried %v", n, err, s.tried)
	}
}

// One that takes its box down with it every time looks like a box that is down: after its second try
// it is left, and the next one has its turn.
func TestADocumentThatBreaksItsBoxHoldsNothingBehindIt(t *testing.T) {
	captureLog(t)
	clock := &heatClock{at: time.Unix(1000, 0)}
	s := shelf("bomba.pdf", "buono.pdf")
	p := picturePass(s, &scriptedKeeper{errs: map[string]error{"bomba.pdf": documents.ErrPreviewUnavailable}})
	p.now = clock.Now
	for range 4 {
		if _, err := p.ProcessOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		clock.advance(time.Hour)
	}
	if want := []string{"chat/bomba.pdf", "chat/buono.pdf"}; !slices.Equal(s.tried, want) {
		t.Fatalf("tried %v, want %v", s.tried, want)
	}
}

func TestAMarkThatCannotBeWrittenIsNotTriedEverySecond(t *testing.T) {
	down := errors.New("arcadedb is down")
	s, k := shelf("nuovo.pdf"), &scriptedKeeper{}
	s.writeErr = down
	p := picturePass(s, k)
	if _, err := p.ProcessOnce(t.Context()); !errors.Is(err, down) {
		t.Fatalf("pass = %v", err)
	}
	if n, err := p.ProcessOnce(t.Context()); n != 0 || err != nil || len(k.drawn) != 1 {
		t.Fatalf("next pass = %d, %v, drawn %v", n, err, k.drawn)
	}
}

// inTurn wires the two passes over identities as the fill worker does. fields is what the fill pass
// answers for an identity.
func inTurn(papers *identityHeat, fields func(identityID string) int, passes map[string]*documentPicturePass, ids ...string) fieldsThenPictures {
	lister := &countingLister{}
	for _, id := range ids {
		lister.identities = append(lister.identities, identity.Identity{ID: id})
	}
	fill := &runtimeTenantIngestionProcessor{identities: lister, width: 1, heat: papers, worker: func(id, _ string) runtimeIngestionProcessor {
		return workFunc(func() int { return fields(id) })
	}}
	for _, pass := range passes {
		pass.papers = fill
	}
	return fieldsThenPictures{
		fields: fill,
		pictures: &runtimeTenantIngestionProcessor{identities: lister, width: 1, heat: newIdentityHeat(0), worker: func(id, _ string) runtimeIngestionProcessor {
			return passes[id]
		}},
	}
}

// While anybody has a paper to fill, nobody's picture is drawn.
func TestNoPictureIsDrawnWhileAPaperWaitsForItsFields(t *testing.T) {
	papersLeft, k := 2, &scriptedKeeper{}
	worker := inTurn(newIdentityHeat(0), func(id string) int {
		if id != "b" || papersLeft == 0 {
			return 0
		}
		papersLeft--
		return 1
	}, map[string]*documentPicturePass{"a": picturePass(shelf("nuovo.pdf"), k), "b": picturePass(shelf(), k)}, "a", "b")
	for pass, want := range []int{0, 0, 1} {
		if _, err := worker.ProcessOnce(t.Context()); err != nil || len(k.drawn) != want {
			t.Fatalf("pass %d: %d drawn, %v; want %d", pass, len(k.drawn), err, want)
		}
	}
}

// A paper that arrives during a drawing waits for that one alone: the drawing is finished and kept,
// and the paper is filled before the next picture, whoever that is of.
func TestAPaperThatArrivesDuringADrawingIsFilledBeforeTheNextPicture(t *testing.T) {
	papers, papersLeft := newIdentityHeat(0), 0
	var order []string
	mine, theirs := shelf("lungo.pdf"), shelf("altro.pdf")
	k := &scriptedKeeper{}
	k.drawing = func(fileName string) {
		order = append(order, "drawn "+fileName)
		if fileName == "lungo.pdf" {
			papersLeft = 1
			papers.Wake("b")
		}
	}
	worker := inTurn(papers, func(id string) int {
		if id != "b" || papersLeft == 0 {
			return 0
		}
		papersLeft--
		order = append(order, "filled")
		return 1
	}, map[string]*documentPicturePass{"a": picturePass(mine, k), "b": picturePass(theirs, k)}, "a", "b")
	for range 3 {
		if _, err := worker.ProcessOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"drawn lungo.pdf", "filled", "drawn altro.pdf"}; !slices.Equal(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	if !slices.Equal(mine.tried, []string{"chat/lungo.pdf"}) || !slices.Equal(theirs.tried, []string{"chat/altro.pdf"}) {
		t.Fatalf("tried %v and %v, want each once", mine.tried, theirs.tried)
	}
}

// A fill that fails does not hold the pictures back.
func TestPicturesAreDrawnWhileTheFillFails(t *testing.T) {
	down := errors.New("the route cannot be read")
	s, k := shelf("nuovo.pdf"), &scriptedKeeper{}
	p := picturePass(s, k)
	p.papers = failingProcessor{down}
	if n, err := p.ProcessOnce(t.Context()); n != 1 || !errors.Is(err, down) || len(s.tried) != 1 {
		t.Fatalf("pass = %d, %v, tried %v", n, err, s.tried)
	}
}

type failingProcessor struct{ err error }

func (f failingProcessor) ProcessOnce(context.Context) (int, error) { return 0, f.err }

// busyKeeper is a keeper whose slot the page holds for wait, and which then draws for takes.
type busyKeeper struct{ wait, takes time.Duration }

func (k busyKeeper) Preview(ctx context.Context, _, _, _ string, open documents.PreviewSource) (documents.Picture, error) {
	select {
	case <-time.After(k.wait):
	case <-ctx.Done():
		return documents.Picture{}, ctx.Err()
	}
	body, _, err := open(ctx)
	if err != nil {
		return documents.Picture{}, err
	}
	defer func() { _ = body.Close() }()
	select {
	case <-time.After(k.takes):
		return documents.Picture{Exact: true}, nil
	case <-ctx.Done():
		return documents.Picture{}, ctx.Err()
	}
}

// Whoever opens an old library fills the slot for a minute: the pass does not queue behind them, or a
// paper that arrives would wait for all of it.
func TestAnArrivalDoesNotQueueBehindThePage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logged := captureLog(t)
		s := shelf("nuovo.pdf")
		p := picturePass(s, nil)
		p.keeper = busyKeeper{wait: time.Minute}
		start := time.Now()
		if n, err := p.ProcessOnce(t.Context()); n != 1 || err != nil || time.Since(start) != pictureTurnWait {
			t.Fatalf("pass = %d, %v after %s; want it warm after %s", n, err, time.Since(start), pictureTurnWait)
		}
		if len(s.tried) != 0 || logged.Len() != 0 {
			t.Fatalf("tried %v, logged %s", s.tried, logged)
		}
		// Once it has the slot it draws for as long as a drawing may take.
		p.keeper = busyKeeper{wait: pictureTurnWait / 2, takes: 20 * time.Second}
		if n, err := p.ProcessOnce(t.Context()); n != 1 || err != nil || len(s.tried) != 1 {
			t.Fatalf("with the slot = %d, %v, tried %v, logged %s", n, err, s.tried, logged)
		}
	})
}

// A daemon that stops during a drawing leaves the document due for the next start.
func TestADrawingCutByTheShutdownStaysDue(t *testing.T) {
	logged := captureLog(t)
	ctx, stop := context.WithCancel(t.Context())
	s, k := shelf("lungo.pdf"), &scriptedKeeper{}
	k.drawing = func(string) { stop() }
	if n, err := picturePass(s, k).ProcessOnce(ctx); n != 0 || !errors.Is(err, context.Canceled) || len(s.tried) != 0 || logged.Len() != 0 {
		t.Fatalf("pass = %d, %v, tried %v, logged %s", n, err, s.tried, logged)
	}
}

// The rules pass has read a photo too: it is no paper to fill, and has a picture to draw.
func TestTheRulesPassWakesThePictures(t *testing.T) {
	papers, pictures := newIdentityHeat(0), newIdentityHeat(0)
	for _, heat := range []*identityHeat{papers, pictures} {
		heat.swept([]identity.Identity{{ID: "a"}, {ID: "b"}})
	}
	pass := documentFieldsPass{identityID: "b", fields: &fixedPass{result: docfields.PassResult{Documents: 1}}, wakes: []*identityHeat{papers, pictures}}
	if _, err := pass.ProcessOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	for name, heat := range map[string]*identityHeat{"papers": papers, "pictures": pictures} {
		if warm, sweep := heat.due(); sweep || !slices.Equal(warm, []string{"b"}) {
			t.Fatalf("%s: warm %v, sweep %v", name, warm, sweep)
		}
	}
}
