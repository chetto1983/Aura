package crm

// The rows of the CRM's files. A file is pending from the moment somebody says it is coming until a text
// links it, and nothing is ever in the bucket without its row, which is what the hourly cleaning goes by.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/crm/crmdb"
)

// The collections of media, by the names their rows have.
const (
	pending  = "pending-uploads"
	attached = "attachments"
	// ofWorkspace is whose a pending file is.
	ofWorkspace = "workspace"
	// releasedBy is the property of a pending file that a record had until its text stopped linking it: whoever
	// writes that text again may link it again, and not only who had uploaded it.
	releasedBy = "released_by"
	// nextOrder is the place of a file after the pending ones of the workspace in $1.
	nextOrder = `(SELECT coalesce(max(p.order_column), 0) + 1 FROM media p WHERE p.model_type = '` + ofWorkspace + `' AND p.model_id = $1::text)`
)

// uploadPath is where the bytes of an announced file are sent, before its upload id.
const uploadPath = "/mcp/uploads/"

// ErrFileGone means that there is no such file, or no upload is awaited.
var ErrFileGone = errors.New("the file is not there")

var errNoFiles = fileError("su questa installazione i file del CRM non sono configurati. Tutto il resto del CRM funziona.")

// CheckLink says whether a request on path, with this query, is on a link signed for the purpose and still
// good.
func (s *Store) CheckLink(purpose, path string, query url.Values) error {
	if s.options.Files == nil {
		return errNoFiles
	}
	return s.options.Files.signer.Check(purpose, path, query, s.options.Now())
}

// Announced is a file that is coming, and where its bytes are to be sent.
type Announced struct {
	UploadID  string            `json:"upload_id"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt string            `json:"expires_at"`
}

// StoredFile is a file that is in the CRM and that no text links yet.
type StoredFile struct {
	ID   string `json:"file_id"`
	Name string `json:"name"`
	// URL opens the file for half an hour. Markdown is the link to put in a text, which has no end.
	URL      string `json:"url"`
	Mime     string `json:"mime_type"`
	Size     int64  `json:"size"`
	Markdown string `json:"suggested_markdown"`
}

// AnnounceFile keeps a place for a file of that name and answers the link its bytes are sent to, once. It
// asks the bucket first: a person learns here, in words, that it does not answer.
func (s *Store) AnnounceFile(ctx context.Context, c Caller, name string) (Announced, error) {
	name, err := storedFileName(name)
	if err != nil {
		return Announced{}, err
	}
	files := s.options.Files
	if files == nil {
		return Announced{}, errNoFiles
	}
	if err := files.Answers(ctx); err != nil {
		return Announced{}, err
	}
	id, now := uuid.NewString(), s.options.Now()
	if err := s.addFile(ctx, c, "signed_put", id, name, "", "", 0); err != nil {
		return Announced{}, err
	}
	uploadID, until := id+strings.ToLower(name[strings.LastIndex(name, "."):]), now.Add(uploadLife)
	return Announced{
		UploadID: uploadID, URL: files.signer.Sign(PurposeUpload, s.base(c), uploadPath+uploadID, until),
		Headers:   map[string]string{"Content-Type": "application/octet-stream"},
		ExpiresAt: until.UTC().Truncate(time.Second).Format("2006-01-02T15:04:05-07:00"),
	}, nil
}

// addFile writes the row of a pending file, without a type while its bytes are to come.
func (s *Store) addFile(ctx context.Context, c Caller, source, id, name, object, mime string, size int64) error {
	properties, err := json.Marshal(map[string]string{"uploaded_by": c.UserID, "source": source})
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO media (model_type, model_id, uuid, collection_name, name, file_name, mime_type, disk, conversions_disk, size,
		   manipulations, custom_properties, generated_conversions, responsive_images, order_column, created_at, updated_at, workspace_id)
		 VALUES ('`+ofWorkspace+`', $1::text, $2, '`+pending+`', $3, $4, nullif($5, ''), 's3', 's3', $6, '[]', $7, '[]', '[]', `+nextOrder+`, $8, $8, $1::text)`,
		c.WorkspaceID, id, name, object, mime, size, string(properties), s.now()); err != nil {
		return fmt.Errorf("write the row of a file: %w", err)
	}
	return nil
}

// ReceiveFile takes the bytes of an announced file, whose link the caller has checked. The first to come are
// the file: a second upload finds no place, whatever became of the first. What is not of an accepted type is
// not stored, and is refused when the upload is finished, where a person reads it.
func (s *Store) ReceiveFile(ctx context.Context, uploadID string, body io.Reader) error {
	files, id := s.options.Files, awaited(uploadID)
	if files == nil {
		return errNoFiles
	}
	if id == "" {
		return ErrFileGone
	}
	// Before a byte is read. The UPDATE below is what guards the place.
	if isAwaited, err := s.isAwaited(ctx, id); err != nil {
		return err
	} else if !isAwaited {
		return ErrFileGone
	}
	received, err := receive(body)
	if err != nil {
		return err
	}
	defer received.drop()
	// Before the link is used up.
	if err := files.Answers(ctx); err != nil {
		return err
	}
	object := newObjectName(received.kind)
	taken, err := s.db.Exec(ctx, `UPDATE media SET mime_type = $2, file_name = $3, size = $4, updated_at = $5
		WHERE uuid = $1 AND collection_name = '`+pending+`' AND mime_type IS NULL`, id, received.mime(), object, received.size, s.now())
	if err != nil {
		return fmt.Errorf("write the row of a file: %w", err)
	}
	if taken.RowsAffected() == 0 {
		return ErrFileGone
	}
	if !received.isGood {
		return nil
	}
	return files.Put(ctx, objectKey(id, object), received.content, received.size, received.kind.mime)
}

// isAwaited says whether the file's bytes are still to come.
func (s *Store) isAwaited(ctx context.Context, id string) (bool, error) {
	read, err := s.query(ctx, `SELECT 1 FROM media WHERE uuid = $1 AND collection_name = '`+pending+`' AND mime_type IS NULL`, []any{id})
	if err != nil {
		return false, fmt.Errorf("read the row of a file: %w", err)
	}
	return len(read) > 0, nil
}

// awaited is the uuid of the file an upload id is about, empty when it is no upload id.
func awaited(uploadID string) string {
	id, _, _ := strings.Cut(uploadID, ".")
	if !isUUID.MatchString(id) {
		return ""
	}
	return id
}

// FinishFile answers the file whose bytes were sent for that upload id, to the person who announced it. A
// name takes the place of the one announced. Asked again it answers the same, until a text links the file.
func (s *Store) FinishFile(ctx context.Context, c Caller, uploadID, name string) (StoredFile, error) {
	if name != "" {
		var err error
		if name, err = storedFileName(name); err != nil {
			return StoredFile{}, err
		}
	}
	files := s.options.Files
	if files == nil {
		return StoredFile{}, errNoFiles
	}
	missing := fileError("il caricamento non c'è o è scaduto: caricalo di nuovo.")
	id := awaited(uploadID)
	if id == "" {
		return StoredFile{}, missing
	}
	read, err := s.query(ctx, `SELECT name, file_name AS object, mime_type AS mime, size FROM media
		WHERE uuid = $1 AND workspace_id = $2 AND collection_name = '`+pending+`' AND custom_properties ->> 'uploaded_by' = $3 AND mime_type IS NOT NULL`,
		[]any{id, c.WorkspaceID, c.UserID})
	if err != nil {
		return StoredFile{}, fmt.Errorf("read the row of a file: %w", err)
	}
	if len(read) == 0 {
		return StoredFile{}, missing
	}
	row := read[0]
	kind, isGood := fileTypeOf(row["mime"].(string))
	if !isGood {
		return StoredFile{}, errContent
	}
	// The row says that the bytes came, and only the bucket that they are kept.
	if isThere, err := files.Has(ctx, objectKey(id, row["object"].(string))); err != nil {
		return StoredFile{}, err
	} else if !isThere {
		return StoredFile{}, missing
	}
	if name == "" {
		name = row["name"].(string)
	} else if name != row["name"] {
		if _, err := s.db.Exec(ctx, `UPDATE media SET name = $2, updated_at = $3 WHERE uuid = $1`, id, name, s.now()); err != nil {
			return StoredFile{}, fmt.Errorf("rename a file: %w", err)
		}
	}
	return s.stored(c, id, name, kind, row["size"].(int64)), nil
}

// AddFile stores a file sent whole in one call.
func (s *Store) AddFile(ctx context.Context, c Caller, name string, body io.Reader) (StoredFile, error) {
	name, err := storedFileName(name)
	if err != nil {
		return StoredFile{}, err
	}
	files := s.options.Files
	if files == nil {
		return StoredFile{}, errNoFiles
	}
	received, err := receive(body)
	if err != nil {
		return StoredFile{}, err
	}
	defer received.drop()
	if !received.isGood {
		return StoredFile{}, errContent
	}
	if err := files.Answers(ctx); err != nil {
		return StoredFile{}, err
	}
	id, object := uuid.NewString(), newObjectName(received.kind)
	if err := s.addFile(ctx, c, "base64", id, name, object, received.kind.mime, received.size); err != nil {
		return StoredFile{}, err
	}
	if err := files.Put(ctx, objectKey(id, object), received.content, received.size, received.kind.mime); err != nil {
		return StoredFile{}, err
	}
	return s.stored(c, id, name, received.kind, received.size), nil
}

func (s *Store) stored(c Caller, id, name string, kind fileType, size int64) StoredFile {
	link := "[" + inMarkdown.Replace(name) + "](" + s.base(c) + mediaPath + id + ")"
	if kind.shown {
		link = "!" + link
	}
	return StoredFile{
		ID: id, Name: name, Mime: kind.mime, Size: size, Markdown: link,
		URL: s.options.Files.signer.Sign(PurposeRead, s.base(c), mediaPath+id, s.options.Now().Add(readLife)),
	}
}

// inMarkdown writes a name so that the text of a link shows it as it is.
var inMarkdown = strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`, "(", `\(`, ")", `\)`, "*", `\*`, "_", `\_`, "`", "\\`", "<", `\<`, "&", `\&`)

// newObjectName names a file in the bucket, by its content and never by the name it was sent with.
func newObjectName(kind fileType) string {
	if kind.extension == "" {
		return ""
	}
	return strings.ToUpper(crmdb.NewID()) + "." + kind.extension
}

// objectKey is where a file is kept in the bucket.
func objectKey(id, object string) string { return "uploads/" + id + "/" + object }

// OpenedFile is a file being read. Its Body is to be closed.
type OpenedFile struct {
	Body io.ReadCloser
	Name string
	Mime string
	Size int64
	// Shown is whether a browser shows it in the page, rather than saving it.
	Shown bool
}

// OpenFile opens a file for whoever has a link to it, which the caller has checked: attached to a record, one
// deleted included, or pending.
func (s *Store) OpenFile(ctx context.Context, id string) (OpenedFile, error) {
	files := s.options.Files
	if files == nil {
		return OpenedFile{}, errNoFiles
	}
	if !isUUID.MatchString(id) {
		return OpenedFile{}, ErrFileGone
	}
	read, err := s.query(ctx, `SELECT name, file_name AS object, mime_type AS mime FROM media
		WHERE uuid = $1 AND mime_type = ANY ($2) AND disk = 's3' AND collection_name IN ('`+attached+`', '`+pending+`')`, []any{id, fileMimes})
	if err != nil {
		return OpenedFile{}, fmt.Errorf("read the row of a file: %w", err)
	}
	if len(read) == 0 {
		return OpenedFile{}, ErrFileGone
	}
	kind, _ := fileTypeOf(read[0]["mime"].(string))
	body, size, err := files.Open(ctx, objectKey(id, read[0]["object"].(string)))
	if errors.Is(err, ErrFileGone) {
		slog.Warn("crm: a file has its row and is not in the bucket", "file", id)
	}
	if err != nil {
		return OpenedFile{}, err
	}
	return OpenedFile{Body: body, Name: read[0]["name"].(string), Mime: kind.mime, Size: size, Shown: kind.shown}, nil
}
