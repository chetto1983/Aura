package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/identity"
)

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
	now        func() time.Time
	// rest holds back an identity whose box cannot be reached, or whose store refuses the mark: the
	// document stays due.
	rest pause
	// again is the document the box was last lost with. Lost with it twice, it is the document's fault.
	again docfields.Undrawn
}

// ProcessOnce tries one picture once. One that fails is logged and marked as tried: it is drawn when
// somebody looks at the document. One that was interrupted stays due, and its identity warm.
func (p *documentPicturePass) ProcessOnce(ctx context.Context) (int, error) {
	if p.now().Before(p.rest.until) {
		return 0, nil
	}
	if ctx.Err() != nil {
		return 1, nil
	}
	doc, due, err := p.library.PictureDue(ctx, p.identityID)
	if ctx.Err() != nil {
		return 1, nil
	}
	if err != nil || !due {
		return 0, err
	}
	started := p.now()
	_, drawErr := p.keeper.Preview(ctx, p.identityID, doc.FileName, doc.ContentHash, agui.DocumentPreviewSource(p.files, p.identityID, doc.SourceKey))
	if ctx.Err() != nil {
		return 1, nil
	}
	if drawErr != nil {
		slog.Warn("a document's picture was not drawn", "identity", p.identityID, "content", doc.ContentHash, "err", drawErr)
	}
	boxLost := errors.Is(drawErr, documents.ErrPreviewUnavailable)
	if boxLost && doc != p.again {
		p.again = doc
		p.rest.failed(p.now())
		return 0, nil
	}
	if err := p.library.PictureTried(ctx, p.identityID, doc); err != nil {
		p.rest.failed(p.now())
		return 0, err
	}
	if !boxLost {
		p.rest = pause{}
	}
	if drawErr == nil {
		slog.Info("document picture drawn", "identity", p.identityID, "ms", p.now().Sub(started).Milliseconds())
	}
	return 1, nil
}

// fieldsThenPictures is the fill worker's turn: the papers of everybody first, and the pictures when
// no paper was read. A paper that becomes due meanwhile stops the drawing, which is done later.
type fieldsThenPictures struct {
	fields, pictures runtimeIngestionProcessor
	// papers is the heat of fields.
	papers *identityHeat
}

func (p fieldsThenPictures) ProcessOnce(ctx context.Context) (int, error) {
	drawing, stop := p.papers.untilWoken(ctx)
	defer stop()
	filled, err := p.fields.ProcessOnce(ctx)
	if filled > 0 || ctx.Err() != nil {
		return filled, err
	}
	drawn, drawErr := p.pictures.ProcessOnce(drawing)
	return drawn, errors.Join(err, drawErr)
}

// newDocumentPictures runs the picture pass over the identities heat holds.
func newDocumentPictures(pool *pgxpool.Pool, library documentPictures, keeper pictureKeeper, files agui.FileObjectOpener, heat *identityHeat) *runtimeTenantIngestionProcessor {
	return &runtimeTenantIngestionProcessor{
		identities:     identity.New(pool),
		width:          1,
		workerIDPrefix: "aura-document-pictures",
		heat:           heat,
		retainWorkers:  true,
		worker: func(identityID, _ string) runtimeIngestionProcessor {
			return &documentPicturePass{identityID: identityID, library: library, keeper: keeper, files: files, now: time.Now}
		},
	}
}
