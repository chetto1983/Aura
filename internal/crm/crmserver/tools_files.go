package crmserver

// The two tools the cockpit attaches a file through, and an agent that has one.

import (
	"context"
	"encoding/base64"
	"io"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/crm"
)

const uploadFileTool = "upload-file"

const (
	// largestCall is that of upload-file with the largest file: three bytes of it are four letters of base64, and
	// a letter in 64 is a slash that PHP writes with another before it.
	largestCall = (10<<20)/3*4*65/64 + 64<<10
	// filesAtOnce is how many of those calls are read at one time.
	filesAtOnce = 2
)

const fileTypesText = "PDF, Word (doc, docx), Excel (xlsx), PowerPoint (pptx) and pictures (jpg, png, gif, webp), 10 MB at most"

func addFileTools(server *mcp.Server, store *crm.Store) {
	kept := false
	addWriteTool(server, &mcp.Tool{
		Name: "create-upload-url",
		Description: "Get a link to send a file to with an HTTP PUT, good for 5 minutes and for one file. Then call upload-file " +
			"with its upload_id. Accepted: " + fileTypesText + ".",
		InputSchema: object(map[string]*jsonschema.Schema{
			"filename": property("string", "The file's name with its extension, as offerta.pdf."),
		}, "filename"),
	}, mcp.ToolAnnotations{DestructiveHint: &kept}, func(ctx context.Context, caller crm.Caller, _ crm.Origin, args arguments) (any, error) {
		name, err := args.text("filename")
		if err != nil {
			return nil, err
		}
		return store.AnnounceFile(ctx, caller, name)
	})
	addWriteTool(server, &mcp.Tool{
		Name: uploadFileTool,
		Description: "Store a file in the team CRM. Then put the suggested_markdown it answers in the text of a note or of a task: " +
			"a file no text links is deleted after a day. Send base64 with filename, or the upload_id of create-upload-url. " +
			"Accepted: " + fileTypesText + ".",
		InputSchema: object(map[string]*jsonschema.Schema{
			"base64":    property("string", "The file's content in base64."),
			"filename":  property("string", "The file's name with its extension, as offerta.pdf. Needed with base64."),
			"upload_id": property("string", "The one create-upload-url answered, once the file has been sent to its link."),
		}),
	}, mcp.ToolAnnotations{DestructiveHint: &kept}, func(ctx context.Context, caller crm.Caller, _ crm.Origin, args arguments) (any, error) {
		content, err := args.optional("base64")
		if err != nil {
			return nil, err
		}
		uploadID, err := args.optional("upload_id")
		if err != nil {
			return nil, err
		}
		if (content == "") == (uploadID == "") {
			return nil, inputError("Serve il file in base64 con il suo filename, oppure l'upload_id di un caricamento già fatto: uno dei due.")
		}
		if uploadID != "" {
			name, err := args.optional("filename")
			if err != nil {
				return nil, err
			}
			return store.FinishFile(ctx, caller, uploadID, name)
		}
		name, err := args.text("filename")
		if err != nil {
			return nil, err
		}
		return addInBase64(ctx, store, caller, name, content)
	})
}

// addInBase64 reads the file as it is stored, so that it is in memory once, as it came.
func addInBase64(ctx context.Context, store *crm.Store, caller crm.Caller, name, content string) (any, error) {
	encoding := base64.StdEncoding
	if !strings.HasSuffix(strings.TrimRight(content, "\r\n"), "=") {
		encoding = base64.RawStdEncoding
	}
	read := &sentInBase64{decoder: base64.NewDecoder(encoding, strings.NewReader(content))}
	stored, err := store.AddFile(ctx, caller, name, read)
	if read.failed {
		return nil, inputError("Il campo base64 non è un contenuto in base64: serve solo quello, senza altro testo davanti.")
	}
	return stored, err
}

// sentInBase64 remembers that what was sent could not be read, which is for whoever sent it to correct.
type sentInBase64 struct {
	decoder io.Reader
	failed  bool
}

func (s *sentInBase64) Read(into []byte) (int, error) {
	n, err := s.decoder.Read(into)
	if err != nil && err != io.EOF {
		s.failed = true
	}
	return n, err
}
