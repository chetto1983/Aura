package agui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/objectstore"
)

// namedDocuments is a library whose documents are the object under key, with the name its metadata has.
type namedDocuments struct {
	*fakeDocumentsStore
	key, name string
}

func (n namedDocuments) Document(ctx context.Context, id, documentID string) (docfields.DocumentDetail, error) {
	doc, err := n.fakeDocumentsStore.Document(ctx, id, documentID)
	doc.SourceKey, doc.FileName, doc.FileType = n.key, n.name, "other"
	if strings.HasSuffix(n.name, ".markdown") {
		doc.FileType = "text"
	}
	return doc, err
}

const scanKey = "chat/019f.pdf"

// titleServer is the cockpit over a real file manager: a paper loaded in a chat, and what else is there.
func titleServer(t *testing.T, name string, others ...string) (*Server, *objectstore.FakeStore) {
	t.Helper()
	store := objectstore.NewFake()
	put := func(key string, metadata map[string]string) {
		if _, err := store.Put(t.Context(), objectstore.ObjectRef{Bucket: "aura-assets", Key: key}, strings.NewReader(key),
			objectstore.PutOptions{Size: int64(len(key)), Metadata: metadata}); err != nil {
			t.Fatal(err)
		}
	}
	put(scanKey, objectstore.PlaceAsset("019f", name, objectstore.FolderChat).Metadata)
	for _, other := range others {
		put(other, nil)
	}
	s := documentsServer(namedDocuments{&fakeDocumentsStore{missing: []string{"theirs"}}, scanKey, name})
	s.SetFileOperations(&assets.Browser{Objects: store, SharedBucket: "aura-assets"})
	return s, store
}

func objectKeys(t *testing.T, store *objectstore.FakeStore) []string {
	t.Helper()
	objects, err := store.List(t.Context(), objectstore.ListRequest{Bucket: "aura-assets"})
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(objects))
	for _, object := range objects {
		keys = append(keys, object.Ref.Key)
	}
	return keys
}

func putTitle(t *testing.T, s *Server, documentID, title string) (int, map[string]any) {
	t.Helper()
	body, err := json.Marshal(map[string]string{"title": title})
	if err != nil {
		t.Fatal(err)
	}
	return documentsRequest(t, s, http.MethodPut, "/api/documents/"+documentID+"/title", string(body))
}

func TestATitleIsTheFilesName(t *testing.T) {
	for name, tc := range map[string]struct{ file, title, want string }{
		"the ending stays":                {"scan0001.pdf", "Fattura marzo", "Fattura marzo.pdf"},
		"as the file had it":              {"SCAN0001.PDF", "Fattura marzo", "Fattura marzo.PDF"},
		"what looks like one is kept":     {"scan0001.pdf", "v1.2 finale", "v1.2 finale.pdf"},
		"a typed one is not doubled":      {"scan0001.pdf", "Fattura marzo.pdf", "Fattura marzo.pdf"},
		"nor in capitals":                 {"scan0001.pdf", "Fattura marzo.PDF", "Fattura marzo.pdf"},
		"another ending is in the title":  {"scan0001.pdf", "Fattura marzo.docx", "Fattura marzo.docx.pdf"},
		"a file without one gets none":    {"scansione", "Fattura marzo", "Fattura marzo"},
		"accents and emoji":               {"scan0001.pdf", "Perizia città è già 📄", "Perizia città è già 📄.pdf"},
		"a long ending Aura knows":        {"appunti.markdown", "Riunione", "Riunione.markdown"},
		"typed again":                     {"appunti.markdown", "Riunione.markdown", "Riunione.markdown"},
		"one it does not know":            {"budget.numbers", "Bilancio", "Bilancio"},
		"a sign that is also a letter":    {"scan0001.pdf", "Info \u2139\ufe0f", "Info \u2139\ufe0f.pdf"},
		"an emoji made of several":        {"scan0001.pdf", "Foto 👨\u200d👩\u200d👧 e ❤\ufe0f 1\ufe0f\u20e3", "Foto 👨\u200d👩\u200d👧 e ❤\ufe0f 1\ufe0f\u20e3.pdf"},
		"a flag and a colour":             {"scan0001.pdf", "🏳\ufe0f\u200d🌈 👩🏽\u200d⚕\ufe0f 🏴\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007f", "🏳\ufe0f\u200d🌈 👩🏽\u200d⚕\ufe0f 🏴\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007f.pdf"},
		"Persian":                         {"scan0001.pdf", "نامه\u200cها", "نامه\u200cها.pdf"},
		"Sinhala":                         {"scan0001.pdf", "ශ\u0dca\u200dරී", "ශ\u0dca\u200dරී.pdf"},
		"only the case":                   {"fattura.pdf", "Fattura", "Fattura.pdf"},
		"two hundred characters":          {"scan0001.pdf", strings.Repeat("a", 200), strings.Repeat("a", 200) + ".pdf"},
		"what a web address would escape": {"scan0001.pdf", "50% sconto #3 a+b?", "50% sconto #3 a+b?.pdf"},
	} {
		t.Run(name, func(t *testing.T) {
			s, store := titleServer(t, tc.file)
			code, body := putTitle(t, s, "d1", tc.title)
			key := "chat/" + tc.want
			id, err := documents.SearchDocumentID(documentsOwner, "s3", key)
			if err != nil {
				t.Fatal(err)
			}
			if code != http.StatusOK || body["id"] != id || body["file_name"] != tc.want {
				t.Fatalf("title = %d %v, want %s named %q", code, body, id, tc.want)
			}
			if keys := objectKeys(t, store); !slices.Equal(keys, []string{key}) {
				t.Fatalf("keys = %q, want %q", keys, key)
			}
			attrs, err := store.Head(t.Context(), objectstore.ObjectRef{Bucket: "aura-assets", Key: key})
			if err != nil {
				t.Fatal(err)
			}
			if got := objectstore.DecodeFileName(attrs.Metadata[objectstore.MetadataFileName]); got != tc.want {
				t.Fatalf("the ingest reads %q, want %q", got, tc.want)
			}
		})
	}
}

func TestATitleIsRefusedInACode(t *testing.T) {
	for name, tc := range map[string]struct{ title, code string }{
		"empty":                     {"", "title_empty"},
		"blank":                     {"  \u00a0 ", "title_empty"},
		"201 characters":            {strings.Repeat("a", 201), "title_too_long"},
		"more than a name can hold": {strings.Repeat("📄", 200), "title_too_long"},
		"a slash":                   {"marzo/aprile", "title_characters"},
		"a backslash":               {`marzo\aprile`, "title_characters"},
		"a line break":              {"marzo\naprile", "title_characters"},
		"a null":                    {"marzo\x00", "title_characters"},
		"blanks around it":          {" marzo ", "title_characters"},
		"a zero-width space":        {"mar\u200bzo", "title_characters"},
		"a joiner between letters":  {"mar\u200dzo", "title_characters"},
		"a joiner at the end":       {"marzo\u200c", "title_characters"},
		"a joiner after an emoji":   {"📄\u200d marzo", "title_characters"},
		"a byte order mark":         {"\ufeffmarzo", "title_characters"},
		"a soft hyphen":             {"mar\u00adzo", "title_characters"},
		"a mark that turns it over": {"marzo\u202e", "title_characters"},
		"a filler":                  {"marzo\u3164", "title_characters"},
		"a selector on a letter":    {"marzo\ufe0f", "title_characters"},
		"a tag on a letter":         {"marzo\U000e0067", "title_characters"},
		"a line separator":          {"marzo\u2028aprile", "title_characters"},
		"a dot":                     {".", "title_dot"},
		"two dots":                  {"..", "title_dot"},
		"a hidden name":             {".marzo", "title_dot"},
		"only the ending":           {".pdf", "title_dot"},
	} {
		t.Run(name, func(t *testing.T) {
			s, store := titleServer(t, "scan0001.pdf")
			code, body := putTitle(t, s, "d1", tc.title)
			if code != http.StatusBadRequest || body["error"] != tc.code || len(body) != 1 {
				t.Fatalf("title = %d %v, want %s", code, body, tc.code)
			}
			if keys := objectKeys(t, store); !slices.Equal(keys, []string{scanKey}) {
				t.Fatalf("a refused title wrote %q", keys)
			}
		})
	}
}

func TestATitleAnotherFileHasIsRefused(t *testing.T) {
	s, store := titleServer(t, "scan0001.pdf", "chat/Fattura marzo.pdf")
	if code, body := putTitle(t, s, "d1", "Fattura marzo"); code != http.StatusConflict || body["error"] != "title_taken" || len(body) != 1 {
		t.Fatalf("title = %d %v", code, body)
	}
	if keys := objectKeys(t, store); len(keys) != 2 {
		t.Fatalf("keys = %q", keys)
	}
	if code, body := putTitle(t, s, "d1", "fattura marzo"); code != http.StatusOK {
		t.Fatalf("one that differs by its case = %d %v", code, body)
	}
}

// halfDone is a file manager that cannot say how far the rename went.
type halfDone struct{ FileOperations }

func (halfDone) Rename(context.Context, string, string, string) (string, error) {
	return "", fmt.Errorf("%w: arcadedb: request: EOF", assets.ErrUnsettled)
}

func TestATitleThatMayHaveChangedSaysSo(t *testing.T) {
	s, _ := titleServer(t, "scan0001.pdf")
	s.SetFileOperations(halfDone{})
	if code, body := putTitle(t, s, "d1", "Fattura marzo"); code != http.StatusConflict || body["error"] != "title_unsettled" || len(body) != 1 {
		t.Fatalf("title = %d %v", code, body)
	}
}

// The title it has moves nothing: a chat's paper would leave the key its chat gave it for no reason.
func TestTheTitleItHasMovesNothing(t *testing.T) {
	s, store := titleServer(t, "scan0001.pdf")
	code, body := putTitle(t, s, "d1", "scan0001")
	if code != http.StatusOK || body["id"] != "d1" || body["file_name"] != "scan0001.pdf" {
		t.Fatalf("title = %d %v", code, body)
	}
	if keys := objectKeys(t, store); !slices.Equal(keys, []string{scanKey}) {
		t.Fatalf("keys = %q", keys)
	}
}

func TestATitleOfWhatIsNotThere(t *testing.T) {
	s, _ := titleServer(t, "scan0001.pdf")
	if code, body := putTitle(t, s, "theirs", "Fattura"); code != http.StatusNotFound || body["error"] != "not_found" {
		t.Fatalf("another identity's document = %d %v", code, body)
	}
	if code, _ := putTitle(t, s, "d1", "Fattura"); code != http.StatusOK {
		t.Fatalf("title = %d", code)
	}
	// Renamed by another tab between this one's two reads.
	if code, body := putTitle(t, s, "d1", "Bolla"); code != http.StatusNotFound || body["error"] != "not_found" {
		t.Fatalf("a paper that left its key = %d %v", code, body)
	}
}

func TestATitleNeedsItsBodyAndTheFileManager(t *testing.T) {
	s, _ := titleServer(t, "scan0001.pdf")
	if code, _ := documentsRequest(t, s, http.MethodPut, "/api/documents/d1/title", `{"name":"x"}`); code != http.StatusBadRequest {
		t.Fatalf("an undeclared field = %d", code)
	}
	if code, body := putTitle(t, documentsServer(&fakeDocumentsStore{}), "d1", "Fattura"); code != http.StatusServiceUnavailable {
		t.Fatalf("without a file manager = %d %v", code, body)
	}
}

// The page takes the ending off the name it shows (web/src/documents/documentsModel.ts, titleOf) and the
// server puts it back: both read these cases.
func TestTheEndingIsTheOneThePageHides(t *testing.T) {
	raw, err := os.ReadFile("testdata/document-titles.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ File, Title string }
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases, %v", len(cases), err)
	}
	for _, c := range cases {
		if got := strings.TrimSuffix(c.File, fileEnding(c.File)); got != c.Title {
			t.Errorf("%q shows %q, want %q", c.File, got, c.Title)
		}
	}
}
