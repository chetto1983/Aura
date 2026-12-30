package crm

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/chetto1983/aura/internal/objectstore"
)

const (
	// mostFile is the largest file a note takes, 10 MiB.
	mostFile = 10 << 20
	// bucketPatience is how long the bucket has to begin its answer, and storePatience to take a whole file.
	bucketPatience = 5 * time.Second
	storePatience  = 30 * time.Second
)

var (
	errBucket   = fileError("il CRM non riesce a leggere né a salvare i file, riprova tra poco. I record si possono usare come sempre.")
	errTooHeavy = fileError("supera 10 MB, il massimo per un file.")
	errEmpty    = fileError("è vuoto.")
	errContent  = fileError("il contenuto non è di un tipo che si può allegare, anche se il nome lo sembra. " + acceptedText)
)

// IsTooHeavy tells whether a file was refused for its size.
func IsTooHeavy(err error) bool { return errors.Is(err, errTooHeavy) }

// IsUnavailable tells whether nothing is wrong with a file, and it is the CRM that keeps none now.
func IsUnavailable(err error) bool { return errors.Is(err, errBucket) || errors.Is(err, errNoFiles) }

// Files are the CRM's files: the bucket they are in, and who signs the links to them.
type Files struct {
	store  objectstore.Store
	bucket string
	signer *Signer
}

// NewFiles returns the files kept in a bucket of store.
func NewFiles(store objectstore.Store, bucket string, signer *Signer) *Files {
	return &Files{store: store, bucket: bucket, signer: signer}
}

func (f *Files) at(key string) objectstore.ObjectRef {
	return objectstore.ObjectRef{Bucket: f.bucket, Key: key}
}

// Put stores a file of that type under key.
func (f *Files) Put(ctx context.Context, key string, content io.ReadSeeker, size int64, mime string) error {
	ctx, cancel := context.WithTimeout(ctx, storePatience)
	defer cancel()
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return err
	}
	_, err := f.store.Put(ctx, f.at(key), content, objectstore.PutOptions{MIMEType: mime, Size: size})
	return f.failed("store a file", err)
}

// Open reads the file under key, as it arrives, and says how large it is.
func (f *Files) Open(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	// The patience is for the first bytes: whoever reads the rest may be slow.
	ctx, cancel := context.WithCancel(ctx)
	impatient := time.AfterFunc(bucketPatience, cancel)
	body, attributes, err := f.store.Get(ctx, f.at(key))
	if !impatient.Stop() && err == nil {
		_ = body.Close()
		err = context.DeadlineExceeded
	}
	if err != nil {
		cancel()
		if objectstore.IsNotFound(err) {
			return nil, 0, ErrFileGone
		}
		return nil, 0, f.failed("open a file", err)
	}
	return &bodyInBucket{body, cancel}, attributes.SizeBytes, nil
}

type bodyInBucket struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (o *bodyInBucket) Close() error {
	defer o.cancel()
	return o.ReadCloser.Close()
}

// Has tells whether there is a file under key.
func (f *Files) Has(ctx context.Context, key string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, bucketPatience)
	defer cancel()
	_, err := f.store.Head(ctx, f.at(key))
	if err != nil && objectstore.IsNotFound(err) {
		return false, nil
	}
	return err == nil, f.failed("look for a file", err)
}

// Answers returns an error when the bucket does not. Asked before a file is stored it says so in seconds, where
// the file itself would be waited for much longer, and before its row is written.
func (f *Files) Answers(ctx context.Context) error {
	_, err := f.Has(ctx, "uploads/none")
	return err
}

// Delete takes the file under key away. One that is not there is no error.
func (f *Files) Delete(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, bucketPatience)
	defer cancel()
	err := f.store.Delete(ctx, f.at(key))
	if err != nil && objectstore.IsNotFound(err) {
		return nil
	}
	return f.failed("delete a file", err)
}

// failed logs what the bucket answered and says to a person that it did not.
func (f *Files) failed(doing string, err error) error {
	if err == nil {
		return nil
	}
	slog.Error("crm: the bucket did not "+doing, "bucket", f.bucket, "error", err)
	return errBucket
}

// received is a file on its way to the bucket, in a temporary one: the client of the bucket reads it twice,
// once to sign it, and the memory never holds it whole.
type received struct {
	content *os.File
	size    int64
	kind    fileType
	isGood  bool
}

// unknownType is kept in the row of a file refused for its content.
const unknownType = "application/octet-stream"

func (r received) mime() string {
	if r.isGood {
		return r.kind.mime
	}
	return unknownType
}

// drop forgets the temporary file, which where files keep their names still has one.
func (r received) drop() {
	_ = r.content.Close()
	_ = os.Remove(r.content.Name())
}

// receive reads a file to its end, or to the first byte past the largest there can be: how long whoever sends
// it says it is counts for nothing.
func receive(body io.Reader) (received, error) {
	content, err := os.CreateTemp("", "aura-crm-file-*")
	if err != nil {
		return received{}, err
	}
	// Linux keeps a file without a name while it is open: a service that stops halfway leaves none behind.
	_ = os.Remove(content.Name())
	file := received{content: content}
	file.size, err = io.Copy(content, io.LimitReader(body, mostFile+1))
	switch {
	case err != nil:
	case file.size > mostFile:
		err = errTooHeavy
	case file.size == 0:
		err = errEmpty
	}
	if err != nil {
		file.drop()
		return received{}, err
	}
	if file.kind, file.isGood = typeOfContent(content, file.size); !file.isGood {
		file.kind = fileType{}
	}
	return file, nil
}
