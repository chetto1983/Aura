package agui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/objectstore"
)

const fileAPIIdentityID = "11111111-1111-4111-8111-111111111111"

type fakeFileBrowser struct {
	identity string
	prefix   string
	result   assets.BrowseResult
	err      error
}

func (f *fakeFileBrowser) List(
	_ context.Context, identityID, prefix string,
) (assets.BrowseResult, error) {
	f.identity, f.prefix = identityID, prefix
	return f.result, f.err
}

type fakeFileOpener struct {
	identity string
	key      string
	body     string
	mime     string
	fileName string
	err      error
}

// OpenSeekable serves body from a real SeekableObject over the fake store, so the route's
// Range handling runs against the same reader production hands it.
func (f *fakeFileOpener) OpenSeekable(
	ctx context.Context, identityID, key string,
) (*objectstore.SeekableObject, FileAttrs, error) {
	f.identity, f.key = identityID, key
	if f.err != nil {
		return nil, FileAttrs{}, f.err
	}
	store := objectstore.NewFake()
	ref := objectstore.ObjectRef{Bucket: "files", Key: key}
	if _, err := store.Put(ctx, ref, strings.NewReader(f.body), objectstore.PutOptions{MIMEType: f.mime}); err != nil {
		return nil, FileAttrs{}, err
	}
	object, err := objectstore.OpenSeekableObject(ctx, store, ref)
	if err != nil {
		return nil, FileAttrs{}, err
	}
	return object, FileAttrs{MIMEType: f.mime, SizeBytes: int64(len(f.body)), FileName: f.fileName}, nil
}

func fileServer(browser FileBrowser, opener FileObjectOpener) *Server {
	server := &Server{}
	server.files = browser
	server.fileObjects = opener
	return server
}

func serveFiles(t *testing.T, server *Server, target string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	server.registerFileRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, withPrincipal(httptest.NewRequest(http.MethodGet, target, nil), fileAPIIdentityID))
	return rec
}

func decodeEntries(t *testing.T, rec *httptest.ResponseRecorder) []fileEntry {
	t.Helper()
	var entries []fileEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &entries); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return entries
}

func browsePage() assets.BrowseResult {
	return assets.BrowseResult{
		Bucket: "aura-assets",
		Prefix: "contabilita/",
		Entries: []assets.BrowseEntry{
			{Key: "2026/", Folder: true},
			{
				Key:        "fattura-acme.pdf",
				SizeBytes:  22083,
				ModifiedAt: time.Date(2026, 6, 11, 10, 0, 0, 0, time.UTC),
			},
		},
	}
}

// A folder id must be the WHOLE path, because the widget derives every row's parent by
// splitting its id -- an id relative to the folder being viewed would reparent the row to
// the root and the tree would flatten.
func TestFileListReturnsAbsoluteIDs(t *testing.T) {
	browser := &fakeFileBrowser{result: browsePage()}
	rec := serveFiles(t, fileServer(browser, nil), fileManagerBase+"/files/"+"%2Fcontabilita")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	entries := decodeEntries(t, rec)
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	if entries[0].ID != "/contabilita/2026" || entries[0].Type != "folder" || !entries[0].Lazy {
		t.Fatalf("folder entry = %+v", entries[0])
	}
	// A folder is not an object: reporting a zero size or a zero date would be inventing one.
	if entries[0].Size != 0 || entries[0].Date != "" {
		t.Fatalf("folder carried object facts: %+v", entries[0])
	}
	if entries[1].ID != "/contabilita/fattura-acme.pdf" || entries[1].Type != "file" ||
		entries[1].Size != 22083 || entries[1].Date != "2026-06-11T10:00:00Z" {
		t.Fatalf("file entry = %+v", entries[1])
	}
}

type fakeFileAssets struct {
	keys  []string
	found map[string]assets.KeyedAsset
	err   error
}

func (f *fakeFileAssets) AssetsByKey(
	_ context.Context, _ string, keys []string,
) (map[string]assets.KeyedAsset, error) {
	f.keys = append([]string(nil), keys...)
	return f.found, f.err
}

// A chat attachment's key is a uuid on purpose, so the tail of the id -- which is all the
// widget derives a label from -- is a uuid too. Measured in the browser 2026-08-16: every
// row of the file manager read as "b4e391e0-6141-48....pdf".
func TestFileListLabelsAnAttachmentWithItsRealName(t *testing.T) {
	page := browsePage()
	page.Entries = append(page.Entries, assets.BrowseEntry{
		Key: "b4e391e0-6141-4807-b8e5-88ca58f21162.pdf", SizeBytes: 122635,
	})
	lookup := &fakeFileAssets{found: map[string]assets.KeyedAsset{
		"contabilita/b4e391e0-6141-4807-b8e5-88ca58f21162.pdf": {
			ID: "b4e391e0-6141-4807-b8e5-88ca58f21162", FileName: "colm2025_conference.pdf",
		},
	}}
	server := fileServer(&fakeFileBrowser{result: page}, nil)
	server.fileAssets = lookup

	entries := decodeEntries(t, serveFiles(t, server, fileManagerBase+"/files/"+"%2Fcontabilita"))
	named := entries[len(entries)-1]
	if named.Name != "colm2025_conference.pdf" {
		t.Fatalf("name = %q, want the indexed name", named.Name)
	}
	// The id stays the key: it is the route back to the object, and the anti-leak boundary
	// is the whole reason the name is not in it.
	if named.ID != "/contabilita/b4e391e0-6141-4807-b8e5-88ca58f21162.pdf" {
		t.Fatalf("id = %q, want the object key", named.ID)
	}
	// The asset rides along, so an editor opens the file AS its asset instead of uploading it
	// again — every open of a library file used to add one more copy to the library.
	if named.AssetID != "b4e391e0-6141-4807-b8e5-88ca58f21162" {
		t.Fatalf("assetId = %q, want the asset behind the key", named.AssetID)
	}
	if entries[1].AssetID != "" {
		t.Fatalf("a file dropped in the bucket was given an asset: %+v", entries[1])
	}
	// Sent together or not at all: parent 0 is what stops the widget deriving the label,
	// and skipping that derivation also skips the ext that drives the icon.
	if named.Parent == nil || *named.Parent != 0 || named.Ext != "pdf" {
		t.Fatalf("entry = %+v, want parent 0 and an ext", named)
	}
	// Folders keep the derived label: a prefix name is a real name.
	if entries[0].Name != "" || entries[0].Parent != nil {
		t.Fatalf("folder was renamed: %+v", entries[0])
	}
	// An object with no indexed name keeps the old behaviour, which for a file dropped
	// straight into the bucket is already correct: its key IS its name.
	if entries[1].Name != "" || entries[1].Parent != nil {
		t.Fatalf("unnamed object was given a name: %+v", entries[1])
	}
	if len(lookup.keys) != 2 {
		t.Fatalf("asked for %v, want only the two objects and never the folder", lookup.keys)
	}
}

// A folder the operator can see beats a 500 raised because one lookup was unavailable.
func TestFileListSurvivesANameLookupFailure(t *testing.T) {
	server := fileServer(&fakeFileBrowser{result: browsePage()}, nil)
	server.fileAssets = &fakeFileAssets{err: errors.New("arcadedb unreachable")}

	rec := serveFiles(t, server, fileManagerBase+"/files/"+"%2Fcontabilita")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	entries := decodeEntries(t, rec)
	if entries[1].Name != "" || entries[1].ID != "/contabilita/fattura-acme.pdf" {
		t.Fatalf("entry = %+v, want the key-derived label", entries[1])
	}
}

// The percent-encoded id the widget sends must arrive as a real path. If it did not, every
// folder below the root would list the bucket root instead of itself.
func TestFileListPassesTheDecodedFolderAndTheCallerIdentity(t *testing.T) {
	browser := &fakeFileBrowser{result: browsePage()}
	serveFiles(t, fileServer(browser, nil), fileManagerBase+"/files/"+"%2Fcontabilita%2F2026")
	if browser.prefix != "/contabilita/2026" {
		t.Fatalf("prefix = %q", browser.prefix)
	}
	if browser.identity != fileAPIIdentityID {
		t.Fatalf("identity = %q, want the authenticated principal", browser.identity)
	}

	browser = &fakeFileBrowser{result: assets.BrowseResult{}}
	serveFiles(t, fileServer(browser, nil), fileManagerBase+"/files")
	if browser.prefix != "" {
		t.Fatalf("root prefix = %q, want empty", browser.prefix)
	}
}

// An empty folder must encode as [], not null: the widget reads null as a failed load and
// leaves the folder spinning rather than showing it as empty.
func TestFileListEncodesAnEmptyFolderAsAList(t *testing.T) {
	rec := serveFiles(t, fileServer(&fakeFileBrowser{}, nil), fileManagerBase+"/files")
	if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
		t.Fatalf("body = %q, want []", got)
	}
}

func TestFileListRefusesWithoutAPrincipalOrAProvider(t *testing.T) {
	mux := http.NewServeMux()
	fileServer(&fakeFileBrowser{}, nil).registerFileRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, fileManagerBase+"/files", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous listing = %d, want 401", rec.Code)
	}

	// An unwired browser is a DEPLOYMENT fault and must not read as "this identity has no
	// files", which is what an empty success would say.
	if got := serveFiles(t, &Server{}, fileManagerBase+"/files").Code; got != http.StatusServiceUnavailable {
		t.Fatalf("unwired listing = %d, want 503", got)
	}
	if got := serveFiles(t, &Server{}, fileManagerBase+"/direct?id=x").Code; got != http.StatusServiceUnavailable {
		t.Fatalf("unwired download = %d, want 503", got)
	}
}

func TestFileListSurfacesBrowseFailures(t *testing.T) {
	browser := &fakeFileBrowser{err: errors.New("bucket unreachable")}
	if got := serveFiles(t, fileServer(browser, nil), fileManagerBase+"/files").Code; got != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", got)
	}
}

// Downloads are the stored-XSS surface: user-supplied bytes served from the cockpit's own
// origin. The response must never invite the browser to render them.
func TestFileDirectServesAnAttachmentAndNeverTheObjectsOwnType(t *testing.T) {
	opener := &fakeFileOpener{body: "<script>alert(1)</script>"}
	rec := serveFiles(t, fileServer(nil, opener),
		fileManagerBase+"/direct?id=%2Fcontabilita%2Fevil.html&download=true")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment") {
		t.Fatalf("Content-Disposition = %q, want an attachment", got)
	}
	if rec.Body.String() != opener.body {
		t.Fatalf("body = %q", rec.Body.String())
	}
	// The leading slash of the widget's id is not part of the S3 key: a key that started
	// with one would match nothing and read as a missing file.
	if opener.key != "contabilita/evil.html" {
		t.Fatalf("key = %q", opener.key)
	}
	if opener.identity != fileAPIIdentityID {
		t.Fatalf("identity = %q, want the authenticated principal", opener.identity)
	}
}

// The operator reported this one from their own browser: the listing said
// saggio_crittografia.md and the download saved deedee78-….md, because the header was built
// from the key. Both parameters are asserted — a browser that understands filename* uses it,
// and an older one falls back to the quoted form.
func TestFileDirectNamesTheDownloadAfterTheObjectAndNotItsKey(t *testing.T) {
	for name, tc := range map[string]struct{ carried, ascii, extended string }{
		"plain": {"saggio_crittografia.md", "saggio_crittografia.md", "saggio_crittografia.md"},
		// An accented name survives whole on the extended parameter and is folded, not
		// mangled, on the ASCII one.
		"accented": {"Perizia città di Ghèdi.txt", "Perizia citta di Ghedi.txt", "Perizia%20citt%C3%A0%20di%20Gh%C3%A8di.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			opener := &fakeFileOpener{body: "x", fileName: tc.carried}
			rec := serveFiles(t, fileServer(nil, opener),
				fileManagerBase+"/direct?id=%2Fchat%2Fdeedee78-b835-4aab-9d30-44e60f60d4cc.md&download=true")
			got := rec.Header().Get("Content-Disposition")
			if !strings.Contains(got, `filename="`+tc.ascii+`"`) {
				t.Fatalf("Content-Disposition = %q, want the ascii fallback %q", got, tc.ascii)
			}
			if !strings.HasSuffix(got, "filename*=UTF-8''"+tc.extended) {
				t.Fatalf("Content-Disposition = %q, want the extended param %q", got, tc.extended)
			}
		})
	}
}

// An object carrying no name is not a failure: it is every object written before the metadata
// channel existed, and its key is the only name there is.
func TestDownloadFileNameFallsBackToTheKey(t *testing.T) {
	for name, tc := range map[string]struct {
		key, carried, want string
	}{
		"no name":    {"contabilita/nota.pdf", "", "nota.pdf"},
		"blank name": {"contabilita/nota.pdf", "   ", "nota.pdf"},
		"name wins":  {"chat/deedee78.md", "saggio.md", "saggio.md"},
		"root level": {"nota.pdf", "", "nota.pdf"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := downloadFileName(tc.key, FileAttrs{FileName: tc.carried}); got != tc.want {
				t.Fatalf("downloadFileName = %q, want %q", got, tc.want)
			}
		})
	}
}

type fakeFileWriter struct {
	identity, key, mime string
	size                int64
	body                string
	err                 error
}

func (f *fakeFileWriter) PutObject(
	_ context.Context, identityID, key, mimeType string, size int64, body io.Reader,
) error {
	f.identity, f.key, f.mime, f.size = identityID, key, mimeType, size
	read, _ := io.ReadAll(body)
	f.body = string(read)
	return f.err
}

func uploadRequest(t *testing.T, target, filename, content string) *http.Request {
	t.Helper()
	var buf strings.Builder
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(buf.String()))
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return withPrincipal(req, fileAPIIdentityID)
}

func serveUpload(t *testing.T, server *Server, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	server.registerFileRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// An upload lands in the folder the user is LOOKING AT. That is the whole reason it does not
// go through the asset service, which picks its own key space and would have stored the file
// somewhere other than where the UI just showed it.
func TestFileUploadStoresInTheBrowsedFolder(t *testing.T) {
	writer := &fakeFileWriter{}
	server := fileServer(nil, nil)
	server.fileWrites = writer
	rec := serveUpload(t, server,
		uploadRequest(t, fileManagerBase+"/upload?id=%2Fcontabilita", "fattura.pdf", "%PDF-1.7"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	if writer.key != "contabilita/fattura.pdf" {
		t.Fatalf("key = %q", writer.key)
	}
	if writer.body != "%PDF-1.7" {
		t.Fatalf("body = %q", writer.body)
	}
	if writer.identity != fileAPIIdentityID {
		t.Fatalf("identity = %q, want the authenticated principal", writer.identity)
	}
	// The response is the row the widget just created optimistically, so its id must be the
	// one a later download will resolve.
	var created fileEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID != "/contabilita/fattura.pdf" || created.Type != "file" {
		t.Fatalf("created = %+v", created)
	}
}

// On a name a rename has checked and is copying to, it would be written over, or removed with the old one.
func TestFileUploadWaitsForARename(t *testing.T) {
	writer := &fakeFileWriter{}
	server := fileServer(nil, nil)
	server.fileWrites = writer
	unlock := assets.LockFiles(fileAPIIdentityID)
	stored := make(chan int, 1)
	go func() {
		stored <- serveUpload(t, server, uploadRequest(t, fileManagerBase+"/upload", "nota.txt", "x")).Code
	}()
	select {
	case <-stored:
		t.Error("it did not wait")
		unlock()
		return
	case <-time.After(50 * time.Millisecond):
	}
	unlock()
	if code := <-stored; code != http.StatusOK || writer.key != "nota.txt" {
		t.Fatalf("status = %d, key = %q", code, writer.key)
	}
}

func TestFileUploadStoresAtTheRootWithNoFolder(t *testing.T) {
	writer := &fakeFileWriter{}
	server := fileServer(nil, nil)
	server.fileWrites = writer
	serveUpload(t, server, uploadRequest(t, fileManagerBase+"/upload", "nota.txt", "x"))
	if writer.key != "nota.txt" {
		t.Fatalf("root key = %q", writer.key)
	}
}

// The name becomes part of an object key, so a directory inside it would put the bytes
// somewhere other than the folder the user chose -- including outside it.
func TestFileUploadRefusesAnEscapingName(t *testing.T) {
	for _, name := range []string{"../../etc/passwd", `..\..\evil.exe`, "..", ".", ".bashrc"} {
		writer := &fakeFileWriter{}
		server := fileServer(nil, nil)
		server.fileWrites = writer
		rec := serveUpload(t, server,
			uploadRequest(t, fileManagerBase+"/upload?id=%2Fcontabilita", name, "x"))
		switch name {
		case "..", ".", ".bashrc":
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%q = %d, want 400", name, rec.Code)
			}
			if writer.key != "" {
				t.Fatalf("%q still wrote %q", name, writer.key)
			}
		default:
			if writer.key != "contabilita/"+path.Base(strings.ReplaceAll(name, `\`, "/")) {
				t.Fatalf("%q escaped to %q", name, writer.key)
			}
		}
	}
}

func TestFileUploadRefusesWithoutAProviderPrincipalOrFile(t *testing.T) {
	if got := serveUpload(t, &Server{},
		uploadRequest(t, fileManagerBase+"/upload", "a.txt", "x")).Code; got != http.StatusServiceUnavailable {
		t.Fatalf("unwired upload = %d, want 503", got)
	}

	server := fileServer(nil, nil)
	server.fileWrites = &fakeFileWriter{}
	mux := http.NewServeMux()
	server.registerFileRoutes(mux)
	rec := httptest.NewRecorder()
	anonymous := uploadRequest(t, fileManagerBase+"/upload", "a.txt", "x")
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, fileManagerBase+"/upload", anonymous.Body))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous upload = %d, want 401", rec.Code)
	}

	// A POST with no multipart file field is a malformed client, not a store failure.
	bodyless := withPrincipal(
		httptest.NewRequest(http.MethodPost, fileManagerBase+"/upload", strings.NewReader("")),
		fileAPIIdentityID)
	bodyless.Header.Set("Content-Type", "multipart/form-data; boundary=zzz")
	if got := serveUpload(t, server, bodyless).Code; got != http.StatusBadRequest {
		t.Fatalf("fieldless upload = %d, want 400", got)
	}
}

// A store that refuses the write must not read as a successful upload: the widget has
// already drawn the row, so a silent failure would leave a file on screen that is not there.
func TestFileUploadSurfacesStoreFailures(t *testing.T) {
	server := fileServer(nil, nil)
	server.fileWrites = &fakeFileWriter{err: errors.New("bucket full")}
	if got := serveUpload(t, server,
		uploadRequest(t, fileManagerBase+"/upload", "a.txt", "x")).Code; got != http.StatusBadGateway {
		t.Fatalf("failed write = %d, want 502", got)
	}
}

func TestFileDirectValidatesItsInput(t *testing.T) {
	opener := &fakeFileOpener{}
	if got := serveFiles(t, fileServer(nil, opener), fileManagerBase+"/direct").Code; got != http.StatusBadRequest {
		t.Fatalf("missing id = %d, want 400", got)
	}

	// Not-found and not-owned collapse to the same 404 so the response cannot be used to
	// probe which keys exist in somebody else's bucket.
	failing := &fakeFileOpener{err: errors.New("no such key")}
	if got := serveFiles(t, fileServer(nil, failing), fileManagerBase+"/direct?id=x").Code; got != http.StatusNotFound {
		t.Fatalf("unreadable object = %d, want 404", got)
	}
}

// A generated page with its libraries inside is over the 256 KiB the source viewer stops at: the
// route serves it whole, under the asset route's sealed policy, from the caller's own bucket.
func TestFileRenderServesASealedDocument(t *testing.T) {
	page := `<html><head><base href="https://evil.test/"></head><body><p>ciao</p><script>var pad="` +
		strings.Repeat("a", 300<<10) + `"</script></body></html>`
	opener := &fakeFileOpener{body: page, mime: "application/octet-stream", fileName: "kpi.html"}

	rec := serveFiles(t, fileServer(nil, opener), fileManagerBase+"/render?id=%2Fchat%2Fa1b2.html")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if opener.identity != fileAPIIdentityID || opener.key != "chat/a1b2.html" {
		t.Fatalf("opened %q as %q, want the caller's chat/a1b2.html", opener.key, opener.identity)
	}
	if got := rec.Header().Get("Content-Security-Policy"); got != artifactRenderCSP() {
		t.Fatalf("policy = %q, want the sealed one", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("content type = %q", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "<p>ciao</p>") || len(body) < len(page)-100 {
		t.Fatalf("the page came back cut: %d bytes of %d", len(body), len(page))
	}
	if strings.Contains(body, "evil.test") {
		t.Fatal("the scrub did not run")
	}
}

func TestFileRenderRefusals(t *testing.T) {
	page := &fakeFileOpener{body: "<p>x</p>", mime: "text/html"}
	svg := &fakeFileOpener{body: "<svg/>", mime: "image/svg+xml", fileName: "a.svg"}
	huge := &fakeFileOpener{body: strings.Repeat("a", maxRenderableArtifactBytes+1), mime: "text/html"}
	missing := &fakeFileOpener{err: errors.New("no such key")}
	cases := []struct {
		name   string
		opener *fakeFileOpener
		query  string
		want   int
	}{
		{"no id", page, "", http.StatusBadRequest},
		{"Aura's own storage", page, "?id=.aura-trash/x.html", http.StatusNotFound},
		{"missing or somebody else's", missing, "?id=x.html", http.StatusNotFound},
		{"not a page", svg, "?id=a.svg", http.StatusUnsupportedMediaType},
		{"over the cap", huge, "?id=x.html", http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := serveFiles(t, fileServer(nil, tc.opener), fileManagerBase+"/render"+tc.query).Code; got != tc.want {
				t.Fatalf("status = %d, want %d", got, tc.want)
			}
		})
	}

	mux := http.NewServeMux()
	fileServer(nil, page).registerFileRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, fileManagerBase+"/render?id=x.html", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", rec.Code)
	}
	if got := serveFiles(t, fileServer(nil, nil), fileManagerBase+"/render?id=x.html").Code; got != http.StatusServiceUnavailable {
		t.Fatalf("no store = %d, want 503", got)
	}
}
