package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/identity"
)

// pictureTurnWait is how long the pass waits for the slot it shares with the page. Somebody who opens
// an old library holds it for a minute, and a paper that arrives must not wait for all of that.
const pictureTurnWait = time.Second

// documentPictures is the store a documentPicturePass reads: *docfields.Store in production.
type documentPictures interface {
	PictureDue(ctx context.Context, identityID string) (doc docfields.Undrawn, due bool, err error)
	PictureTried(ctx context.Context, identityID string, doc docfields.Undrawn) error
}

// pictureKeeper draws a picture and keeps it: the daemon's one *documents.KeptPreviews, so that what
// arrives and what people open share its slot.
type pictureKeeper interface {
	Preview(ctx context.Context, identityID, fileName, contentHash string, open documents.PreviewSource) (documents.Picture, error)
}

// documentPicturePass draws the pictures of what one identity took in, one at a time, so that the
// library opens with them, as Paperless-ngx draws a thumbnail when it consumes a document.
type documentPicturePass struct {
	identityID string
	library    documentPictures
	keeper     pictureKeeper
	files      agui.FileObjectOpener
	// papers fills one paper of everybody who has one due.
	papers runtimeIngestionProcessor
	now    func() time.Time
	// rest holds back an identity whose box cannot be reached, or whose store refuses the mark: the
	// document stays due.
	rest pause
	// again is the document the box was last lost with. Lost with it twice, it is the document's fault.
	again docfields.Undrawn
}

// ProcessOnce tries one picture once, when nobody's paper waits for its fields: a paper that arrives
// waits at most for the one drawing under way. A picture that fails is logged and marked as tried: it
// is drawn when somebody looks at the document. One cut by the daemon's stop stays due.
func (p *documentPicturePass) ProcessOnce(ctx context.Context) (int, error) {
	if p.now().Before(p.rest.until) {
		return 0, nil
	}
	doc, due, err := p.library.PictureDue(ctx, p.identityID)
	if err != nil || !due {
		return 0, err
	}
	filled, fillErr := p.papers.ProcessOnce(ctx)
	if filled > 0 {
		return 1, fillErr
	}
	started := p.now()
	drawErr, busy := p.draw(ctx, doc)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if busy {
		return 1, fillErr
	}
	if drawErr != nil {
		slog.Warn("a document's picture was not drawn", "identity", p.identityID, "content", doc.ContentHash, "err", drawErr)
	}
	boxLost := errors.Is(drawErr, documents.ErrPreviewUnavailable)
	if boxLost && doc != p.again {
		p.again = doc
		p.rest.failed(p.now())
		return 0, fillErr
	}
	if err := p.library.PictureTried(ctx, p.identityID, doc); err != nil {
		p.rest.failed(p.now())
		return 0, errors.Join(fillErr, err)
	}
	if !boxLost {
		p.rest = pause{}
	}
	if drawErr == nil {
		slog.Info("document picture drawn", "identity", p.identityID, "ms", p.now().Sub(started).Milliseconds())
	}
	return 1, fillErr
}

// draw gives up a picture whose turn does not come soon. The document is opened when it does.
func (p *documentPicturePass) draw(ctx context.Context, doc docfields.Undrawn) (err error, busy bool) {
	turn, giveUp := context.WithCancel(ctx)
	defer giveUp()
	waiting := time.AfterFunc(pictureTurnWait, giveUp)
	defer waiting.Stop()
	open := agui.DocumentPreviewSource(p.files, p.identityID, doc.SourceKey)
	_, err = p.keeper.Preview(turn, p.identityID, doc.FileName, doc.ContentHash, func(ctx context.Context) (io.ReadCloser, int64, error) {
		waiting.Stop()
		return open(ctx)
	})
	return err, turn.Err() != nil
}

// fieldsThenPictures is the fill worker's turn: the papers of everybody first, and the pictures when
// no paper was read.
type fieldsThenPictures struct{ fields, pictures runtimeIngestionProcessor }

func (p fieldsThenPictures) ProcessOnce(ctx context.Context) (int, error) {
	filled, err := p.fields.ProcessOnce(ctx)
	if filled > 0 || ctx.Err() != nil {
		return filled, err
	}
	drawn, drawErr := p.pictures.ProcessOnce(ctx)
	return drawn, errors.Join(err, drawErr)
}

// newDocumentPictures runs the picture pass over the identities heat holds.
func newDocumentPictures(pool *pgxpool.Pool, library documentPictures, keeper pictureKeeper, files agui.FileObjectOpener, papers runtimeIngestionProcessor, heat *identityHeat) *runtimeTenantIngestionProcessor {
	return &runtimeTenantIngestionProcessor{
		identities:     identity.New(pool),
		width:          1,
		workerIDPrefix: "aura-document-pictures",
		heat:           heat,
		retainWorkers:  true,
		worker: func(identityID, _ string) runtimeIngestionProcessor {
			return &documentPicturePass{identityID: identityID, library: library, keeper: keeper, files: files, papers: papers, now: time.Now}
		},
	}
}
