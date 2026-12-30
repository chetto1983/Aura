//go:build db_integration

package crmserver_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"maps"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
	"github.com/chetto1983/aura/internal/objectstore"
)

// filing is a service on the recorded rows with a bucket for its files. colleague is another of its people.
type filing struct {
	changing
	bucket    objectstore.Store
	store     *crm.Store
	files     *crm.Files
	colleague string
	// later is how much later than now the service believes it is, in seconds.
	later *atomic.Int64
}

func newFiling(t *testing.T, bucket objectstore.Store) filing {
	t.Helper()
	recording := crmtest.ReadRecording(t)
	pool := crmtest.Open(t, crmtest.RecordedDatabase(t))
	later := &atomic.Int64{}
	files := filesIn(t, bucket)
	store := crm.New(pool, crm.Options{BaseURL: "http://crm.test", Files: files, Now: func() time.Time {
		return time.Now().Add(time.Duration(later.Load()) * time.Second)
	}})
	return filing{changing{serve(t, store, recording), t, pool, recording.People[0].Email}, bucket, store, files, recording.People[1].Email, later}
}

// as is the same service called by another person.
func (f filing) as(person string) filing {
	f.person = person
	return f
}

func (f filing) held() map[string]crmtest.Object {
	f.t.Helper()
	return crmtest.TakeBucket(f.t, f.bucket, crmtest.Bucket)
}

func (f filing) read(tool, arguments string, into any) {
	f.t.Helper()
	if said := f.ok(tool, arguments); json.Unmarshal([]byte(said), into) != nil {
		f.t.Fatalf("%s answers %s", tool, said)
	}
}

func (f filing) announce(name string) crm.Announced {
	f.t.Helper()
	var announced crm.Announced
	f.read("create-upload-url", asArguments(f.t, map[string]any{"filename": name}), &announced)
	return announced
}

// send is the PUT of a file, and link the request on any signed link, without a token.
func (f filing) send(url string, content []byte) (int, string) {
	status, _, said := f.link(http.MethodPut, url, bytes.NewReader(content))
	return status, string(said)
}

func (f filing) link(method, url string, body io.Reader) (int, http.Header, []byte) {
	f.t.Helper()
	request, err := http.NewRequestWithContext(f.t.Context(), method, url, body)
	if err != nil {
		f.t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	said, err := io.ReadAll(response.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	return response.StatusCode, response.Header, said
}

func (f filing) opens(url string, want []byte) http.Header {
	f.t.Helper()
	status, header, content := f.link(http.MethodGet, url, nil)
	if status != http.StatusOK || !bytes.Equal(content, want) {
		f.t.Fatalf("%s answers %d and %d bytes (%.200q), want %d", url, status, len(content), content, len(want))
	}
	return header
}

// upload stores a file in one call.
func (f filing) upload(name string, content []byte) crm.StoredFile {
	f.t.Helper()
	var stored crm.StoredFile
	f.read("upload-file", inBase64(f.t, name, content), &stored)
	return stored
}

func inBase64(t *testing.T, name string, content []byte) string {
	t.Helper()
	return asArguments(t, map[string]any{"filename": name, "base64": base64.StdEncoding.EncodeToString(content)})
}

func asArguments(t *testing.T, arguments map[string]any) string {
	t.Helper()
	written, err := json.Marshal(arguments)
	if err != nil {
		t.Fatal(err)
	}
	return string(written)
}

func noteWith(t *testing.T, body any) string {
	t.Helper()
	return asArguments(t, map[string]any{"title": "Con allegato", "custom_fields": map[string]any{"body": body}})
}

func bodyOf(t *testing.T, id string, body any) string {
	t.Helper()
	return asArguments(t, map[string]any{"id": id, "custom_fields": map[string]any{"body": body}})
}

// shown is the text of a note as an answer has it.
func (f filing) shown(id string) string {
	f.t.Helper()
	var note struct {
		Data struct {
			Attributes struct {
				Custom struct{ Body string } `json:"custom_fields"`
			}
		}
	}
	f.read("get-note-tool", `{"id":"`+id+`"}`, &note)
	return note.Data.Attributes.Custom.Body
}

// owner is whose a file is and in which collection.
func (f filing) owner(file crm.StoredFile) string {
	f.t.Helper()
	return f.one("SELECT model_type || ' ' || model_id || ' ' || collection_name FROM media WHERE uuid = $1", file.ID)
}

func (f filing) pending() string {
	f.t.Helper()
	return "workspace " + f.one("SELECT id FROM workspaces") + " pending-uploads"
}

func sampleOf(t *testing.T, name string) []byte { return crmtest.Sample(t, name) }

// The file sent in three steps leaves the row that Relaticle left, but for the ids and the times.
func TestThreeStepsLeaveTheRecordedRow(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "relaticle", "scenarios", "files-in-three-steps.json"))
	if err != nil {
		t.Fatal(err)
	}
	var played struct {
		Steps []struct {
			Rows []struct{ After map[string]any }
		}
	}
	if err := json.Unmarshal(raw, &played); err != nil || len(played.Steps) < 3 || len(played.Steps[2].Rows) != 1 {
		t.Fatalf("files-in-three-steps has another shape: %v", err)
	}
	want := played.Steps[2].Rows[0].After

	f := newFiling(t, objectstore.NewFake())
	announced := f.announce("Offerta n. 0.pdf")
	if status, said := f.send(announced.URL, sampleOf(t, "pdf")); status != http.StatusNoContent {
		t.Fatalf("%d %s", status, said)
	}
	f.ok("upload-file", `{"filename":"Offerta n. 0.pdf","upload_id":"`+announced.UploadID+`"}`)
	var got map[string]any
	if err := json.Unmarshal([]byte(f.one("SELECT jsonb_strip_nulls(to_jsonb(m))::text FROM media m")), &got); err != nil {
		t.Fatal(err)
	}
	if name, _ := got["file_name"].(string); !strings.HasSuffix(name, ".pdf") || len(name) != len("01MAWK000000000000000000AC.pdf") {
		t.Errorf("the file is called %q in the bucket", name)
	}
	for _, column := range []string{"id", "uuid", "file_name", "created_at", "updated_at"} {
		delete(got, column)
		delete(want, column)
	}
	who := f.one("SELECT id FROM users WHERE email = $1", f.person)
	maps.Copy(want["custom_properties"].(map[string]any), map[string]any{"uploaded_by": who})
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the row is\n%v\nand was recorded as\n%v", got, want)
	}
}

// The file of a deleted note stays, and whoever had the note open still opens it.
func TestFileOfADeletedNoteStays(t *testing.T) {
	t.Parallel()
	f := newFiling(t, objectstore.NewFake())
	file := f.upload("offerta.pdf", sampleOf(t, "pdf"))
	id := f.made("create-note-tool", noteWith(t, file.Markdown))
	f.ok("delete-note-tool", `{"id":"`+id+`"}`)
	f.opens(file.URL, sampleOf(t, "pdf"))
	if owner := f.owner(file); owner != "note "+id+" attachments" || len(f.held()) != 1 {
		t.Errorf("the file is %s, and the bucket holds %v", owner, f.held())
	}
}

// A name is the one the person gave, in the row, in the text of the link and in the header, whatever is in
// it; and no name comes out of its folder.
func TestNamesOfFiles(t *testing.T) {
	t.Parallel()
	f := newFiling(t, objectstore.NewFake())
	for sent, want := range map[string]string{
		"../../etc/passwd.pdf": "passwd.pdf", `C:\Documenti\offerta.pdf`: "offerta.pdf", "a\r\nSet-Cookie: x=1.pdf": "aSet-Cookie: x=1.pdf",
		`a"; filename="b.pdf`: "", "Città è qui.pdf": "", "😀 😀.pdf": "", "a](x:y) b.pdf": "", "**a** _b_ `c` ~~d~~.pdf": "",
		"<script>alert(1).pdf": "", "&lt;b&gt;.pdf": "", `a\*b.pdf`: "*b.pdf", "%2e%2e%2fa.pdf": "", "# 1. - a.pdf": "", "![a.pdf": "", "\u202egnp.pdf": "",
		"http://a.example/b.pdf": "b.pdf", "a@b.example.pdf": "", "a.example c.pdf": "", strings.Repeat("è", 251) + ".pdf": "", "Offerta n. 3.pdf.PDF": "",
	} {
		if want == "" {
			want = sent
		}
		file := f.upload(sent, sampleOf(t, "pdf"))
		if file.Name != want || f.one("SELECT name FROM media WHERE uuid = $1", file.ID) != want {
			t.Errorf("%q is called %q", sent, file.Name)
		}
		_, read, err := mime.ParseMediaType(f.opens(file.URL, sampleOf(t, "pdf")).Get("Content-Disposition"))
		if err != nil || read["filename"] != want {
			t.Errorf("%q is saved as %q, %v", sent, read["filename"], err)
		}
		id := f.made("create-note-tool", noteWith(t, file.Markdown))
		before, after, _ := strings.Cut(f.value(id, "body", "text_value"), `<p><a href="http://crm.test/media/`+file.ID+`">`)
		if text, _, _ := strings.Cut(after, "</a>"); before != "" || html.UnescapeString(text) != want {
			t.Errorf("%q in a note is %q", sent, f.value(id, "body", "text_value"))
		}
	}
	for _, name := range []string{"", " ", ".", "..", "/", "a", "a.exe", "a.pdf.html", "a.pdf/", "a.svg", strings.Repeat("x", 296) + ".pdf", "pdf", "a.pdf\x00.exe"} {
		f.refused("upload-file", inBase64(t, name, sampleOf(t, "pdf")), "")
		f.refused("create-upload-url", asArguments(t, map[string]any{"filename": name}), "")
	}
}

// A file taken from the bucket is gone for whoever has a link to it, and its note still reads and saves.
func TestFileGoneFromTheBucket(t *testing.T) {
	t.Parallel()
	bucket := objectstore.NewFake()
	f := newFiling(t, bucket)
	file := f.upload("offerta.pdf", sampleOf(t, "pdf"))
	id := f.made("create-note-tool", noteWith(t, file.Markdown))
	key := f.one("SELECT 'uploads/' || uuid || '/' || file_name FROM media")
	for range 2 {
		if err := filesIn(t, bucket).Delete(t.Context(), key); err != nil {
			t.Fatal(err)
		}
	}
	if status, _, said := f.link(http.MethodGet, file.URL, nil); status != http.StatusNotFound || !strings.Contains(string(said), "Il file non c'è più.") {
		t.Errorf("%d %s", status, said)
	}
	f.ok("update-note-tool", bodyOf(t, id, f.shown(id)+"<p>Rivista</p>"))
}

// The link that a colleague's answer has is of the same file, and lasts half an hour from that answer.
func TestLinksOfAnAnswerEnd(t *testing.T) {
	t.Parallel()
	f := newFiling(t, objectstore.NewFake())
	file := f.upload("offerta.pdf", sampleOf(t, "pdf"))
	id := f.made("create-note-tool", noteWith(t, file.Markdown))
	first := linkIn(t, f.as(f.colleague).shown(id))
	f.opens(first, sampleOf(t, "pdf"))
	f.later.Store(31 * 60)
	if status, _, said := f.link(http.MethodGet, first, nil); status != http.StatusForbidden || !strings.Contains(string(said), "scaduto") {
		t.Errorf("after half an hour: %d %s", status, said)
	}
	f.opens(linkIn(t, f.shown(id)), sampleOf(t, "pdf"))

	announced := f.announce("altra.pdf")
	f.later.Store(37 * 60)
	if status, said := f.send(announced.URL, sampleOf(t, "pdf")); status != http.StatusForbidden || len(f.held()) != 1 {
		t.Errorf("after five minutes: %d %s, and the bucket holds %v", status, said, f.held())
	}
}

// The address of a file in a plain text is a text: it neither keeps the file for the record nor takes one.
func TestAddressInAPlainText(t *testing.T) {
	t.Parallel()
	f := newFiling(t, objectstore.NewFake())
	file := f.upload("offerta.pdf", sampleOf(t, "pdf"))
	link := `<a href="http://crm.test/media/` + file.ID + `">a</a>`
	id := f.made("create-company-tool", asArguments(t, map[string]any{"name": "In chiaro", "custom_fields": map[string]any{"settore": link}}))
	if f.owner(file) != f.pending() {
		t.Errorf("the file is %s", f.owner(file))
	}
	f.ok("update-company-tool", asArguments(t, map[string]any{"id": id, "custom_fields": map[string]any{"profilo": file.Markdown}}))
	f.ok("update-company-tool", asArguments(t, map[string]any{"id": id, "custom_fields": map[string]any{"profilo": nil}}))
	if f.owner(file) != f.pending() || f.value(id, "settore", "text_value") != link {
		t.Errorf("the file is %s, the text %s", f.owner(file), f.value(id, "settore", "text_value"))
	}
}

// linkIn is the first link in a formatted text.
func linkIn(t *testing.T, text string) string {
	t.Helper()
	_, after, found := strings.Cut(text, `="http`)
	address, _, _ := strings.Cut(after, `"`)
	if !found {
		t.Fatalf("%q has no link", text)
	}
	return "http" + html.UnescapeString(address)
}

// A save that brings back the text an answer gave, links signed and all, changes nothing, from the CRM's own
// address and through the cockpit's.
func TestTextSentBackAsItWasAnswered(t *testing.T) {
	t.Parallel()
	f := newFiling(t, objectstore.NewFake())
	picture := f.upload("foto.png", sampleOf(t, "png"))
	paper := f.upload("offerta.pdf", sampleOf(t, "pdf"))
	id := f.made("create-note-tool", noteWith(t, "Visita\n\n"+picture.Markdown+"\n\n"+paper.Markdown))
	kept, lines := f.value(id, "body", "text_value"), f.history(id)
	if want := fmt.Sprintf(`<p>Visita</p><p><img alt="foto.png" data-id="%s"></p><p><a href="http://crm.test/media/%s">offerta.pdf</a></p>`, picture.ID, paper.ID); kept != want {
		t.Errorf("kept\n%s\nwant\n%s", kept, want)
	}
	f.later.Store(60)
	shown := f.shown(id)
	through := strings.ReplaceAll(shown, f.url+"/media/", "https://aura.example/api/crm/media/")
	for _, sent := range []string{shown, through} {
		f.ok("update-note-tool", bodyOf(t, id, sent))
		if again := f.value(id, "body", "text_value"); again != kept || f.history(id) != lines {
			t.Errorf("sent back\n%s\nis kept\n%s\nwith %s lines of history, not %s", sent, again, f.history(id), lines)
		}
	}
}
