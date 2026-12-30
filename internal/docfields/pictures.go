package docfields

import (
	"context"
	"fmt"
	"strings"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// A document's picture is drawn when the document arrives. df_drawn_sha on the indexed row is the
// hash of the bytes a drawing was last tried from, whether it came out or not: a failure is not
// tried at every pass, a restart forgets no document, and the same bytes indexed again are not due.
// What was in the library before is marked as tried (markBefore), and drawn when somebody looks.

const stampPictures = "pictures"

// picturedKinds are the file types with a page to show, as the cockpit asks for them
// (web/src/documents/DocumentCard.tsx).
var picturedKinds = append([]string{"image", "video"}, paperKinds...)

// Undrawn is a document whose picture nobody has tried to draw.
type Undrawn struct {
	SourceKey, FileName, ContentHash string
}

// PictureDue is the newest document the rules pass has read whose picture was not tried from the
// bytes it has now.
func (s *Store) PictureDue(ctx context.Context, identityID string) (doc Undrawn, due bool, err error) {
	defer func() { err = withoutDetail(err) }()
	c, err := s.tenants.For(ctx, identityID)
	if err != nil {
		return Undrawn{}, false, fmt.Errorf("pictures to draw for %s: %w", identityID, err)
	}
	indexed, err := hasIndexedDocuments(ctx, c)
	if err != nil || !indexed {
		return Undrawn{}, false, err
	}
	if err := s.markBefore(ctx, identityID); err != nil {
		return Undrawn{}, false, err
	}
	var extensions []string
	for _, kind := range picturedKinds {
		extensions = append(extensions, fileTypeExtensions(kind)...)
	}
	rows, err := c.Query(ctx, "SELECT source_key, file_name, raw_sha256 FROM "+admittedBy("source_key, file_name, raw_sha256, indexed_at",
		"df_passed_at = indexed_at AND raw_sha256 <> '' AND (df_drawn_sha IS NULL OR df_drawn_sha <> raw_sha256) AND "+readable+" AND "+openable+
			" AND file_name.toLowerCase() MATCHES :names", "")+" ORDER BY indexed_at DESC, source_key LIMIT 1",
		map[string]any{"names": `.*\.(` + strings.Join(extensions, "|") + ")"})
	if err != nil {
		return Undrawn{}, false, fmt.Errorf("read the pictures to draw: %w", err)
	}
	if len(rows) == 0 {
		return Undrawn{}, false, nil
	}
	return Undrawn{SourceKey: str(rows[0]["source_key"]), FileName: str(rows[0]["file_name"]), ContentHash: str(rows[0]["raw_sha256"])}, true, nil
}

// PictureTried says that doc's picture was drawn, or cannot be. A file replaced meanwhile stays due.
func (s *Store) PictureTried(ctx context.Context, identityID string, doc Undrawn) (err error) {
	defer func() { err = withoutDetail(err) }()
	c, err := s.client(ctx, identityID)
	if err != nil {
		return err
	}
	defer lockIdentity(identityID)()
	if _, err := c.Command(ctx, "UPDATE "+arcadedb.IndexedDocumentType+" SET df_drawn_sha = :hash WHERE source_key = :key AND raw_sha256 = :hash",
		map[string]any{"key": doc.SourceKey, "hash": doc.ContentHash}); err != nil {
		return fmt.Errorf("mark a picture as tried: %w", err)
	}
	return nil
}
