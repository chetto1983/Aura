//go:build db_integration

package crmserver_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
	"github.com/chetto1983/aura/internal/objectstore"
)

const mostFile = 10 << 20

// A page sent as a picture or as a document is not kept, whichever way it comes; and a real picture with a page
// after it is answered in a way no browser runs.
func TestDisguisedPage(t *testing.T) {
	t.Parallel()
	f := newFiling(t, objectstore.NewFake())
	// A byte order mark is no reason to read a page as a PDF.
	marked := append([]byte("\xef\xbb\xbf"), sampleOf(t, "page")...)
	for _, content := range [][]byte{sampleOf(t, "page"), marked, sampleOf(t, "drawing"), sampleOf(t, "png in its first bytes"), sampleOf(t, "zip"), sampleOf(t, "ole"), sampleOf(t, "text")} {
		for _, name := range []string{"foto.png", "offerta.pdf", "a.docx", "a.doc"} {
			f.refused("upload-file", inBase64(t, name, content), "non è di un tipo che si può allegare")
		}
		announced := f.announce("foto.png")
		if status, said := f.send(announced.URL, content); status != http.StatusNoContent {
			t.Errorf("%.20q is answered %d %s", content, status, said)
		}
		f.refused("upload-file", `{"upload_id":"`+announced.UploadID+`"}`, "non è di un tipo che si può allegare")
		// Neither its address nor a text makes a file of it.
		id := strings.TrimSuffix(announced.UploadID, ".png")
		f.refused("create-note-tool", noteWith(t, "[a](http://crm.test/media/"+id+")"), "non si può usare qui")
	}
	if len(f.held()) != 0 {
		t.Errorf("the bucket holds %v", f.held())
	}

	both := sampleOf(t, "gif then a page")
	header := f.opens(f.upload("foto.gif", both).URL, both)
	for name, want := range map[string]string{
		"Content-Type": "image/gif", "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store, private",
		"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; sandbox", "Content-Disposition": "inline; filename=foto.gif",
	} {
		if header.Get(name) != want {
			t.Errorf("%s: %q, want %q", name, header.Get(name), want)
		}
	}
	if got := f.opens(f.upload("a.pdf", sampleOf(t, "pdf")).URL, sampleOf(t, "pdf")).Get("Content-Disposition"); got != "attachment; filename=a.pdf" {
		t.Errorf("a document is answered as %q", got)
	}
}

// Ten MiB pass and a byte more does not, whatever length is declared, and nothing of it is stored.
func TestTooLarge(t *testing.T) {
	t.Parallel()
	f := newFiling(t, objectstore.NewFake())
	tooLarge, largest := sampleOf(t, "too large"), sampleOf(t, "largest")
	announced := f.announce("grande.pdf")
	// A reader of an unknown length is sent in chunks, with none declared.
	for _, body := range []io.Reader{bytes.NewReader(tooLarge), io.MultiReader(bytes.NewReader(tooLarge))} {
		if status, _, said := f.link(http.MethodPut, announced.URL, body); status != http.StatusRequestEntityTooLarge || !strings.Contains(string(said), "10 MB") {
			t.Errorf("a byte too many: %d %s", status, said)
		}
	}
	f.refused("upload-file", inBase64(t, "grande.pdf", tooLarge), "supera 10 MB")
	if len(f.held()) != 0 {
		t.Errorf("the bucket holds %v", f.held())
	}
	// The link has not been used up by what was refused.
	if status, said := f.send(announced.URL, largest); status != http.StatusNoContent {
		t.Errorf("ten MiB: %d %s", status, said)
	}
	for _, file := range []crm.StoredFile{f.upload("grande.pdf", largest)} {
		f.opens(file.URL, largest)
	}
	// Far past the limit the call is not even read, and no other tool has the room of this one.
	status, _, err := f.service.send(http.MethodPost, "/mcp", calling("upload-file", `"filename":"a.pdf","base64":"`+strings.Repeat("A", 20<<20)+`"`), f.person, "admin")
	if err == nil && status != http.StatusRequestEntityTooLarge {
		t.Errorf("twenty MiB: %d", status)
	}
	status, _, err = f.service.send(http.MethodPost, "/mcp", calling("create-note-tool", `"title":"`+strings.Repeat("A", 12<<20)+`"`), f.person, "admin")
	if err == nil && status != http.StatusRequestEntityTooLarge {
		t.Errorf("a title of twelve MiB: %d", status)
	}
	// Nor has a route, even for a body that reads as that call.
	status, _, err = f.service.send(http.MethodPost, "/api/v1/companies/upsert", calling("upload-file", `"filename":"a.pdf","base64":"`+strings.Repeat("A", 12<<20)+`"`), f.person, "admin")
	if err == nil && status != http.StatusRequestEntityTooLarge {
		t.Errorf("twelve MiB to a route: %d", status)
	}
}

func calling(tool, arguments string) []byte {
	return []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":{` + arguments + `}}}`)
}

// With the bucket down, or silent, a file cannot be attached or opened and a person reads why; the rest of the
// CRM works.
func TestBucketDown(t *testing.T) {
	t.Parallel()
	silent := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(silent.Close)
	refusing := httptest.NewServer(nil)
	refusing.Close()
	for name, address := range map[string]string{"down": refusing.URL, "silent": silent.URL} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			away, err := objectstore.NewS3(t.Context(), objectstore.S3Config{Endpoint: address, Region: "garage", AccessKey: "GKtest", SecretKey: "test", PathStyle: true})
			if err != nil {
				t.Fatal(err)
			}
			bucket := &switched{FakeStore: objectstore.NewFake(), away: away}
			f := newFiling(t, bucket)
			file := f.upload("offerta.pdf", sampleOf(t, "pdf"))
			id := f.made("create-note-tool", noteWith(t, file.Markdown))
			announced := f.announce("dopo.pdf")
			bucket.isAway.Store(true)

			const why = "il CRM non riesce a leggere né a salvare i file"
			before := crmtest.Rows(t, f.pool)
			toolSays := func(tool, arguments string) func() {
				return func() {
					if refused, said := f.call(t, f.person, tool, arguments); !refused || !strings.Contains(said, why) {
						t.Errorf("%s: %t %s", tool, refused, said)
					}
				}
			}
			linkSays := func(method, url string, body []byte) func() {
				return func() {
					if status, _, said := f.link(method, url, bytes.NewReader(body)); status != http.StatusServiceUnavailable || !strings.Contains(string(said), why) {
						t.Errorf("%s: %d %s", method, status, said)
					}
				}
			}
			started := time.Now()
			together(toolSays("create-upload-url", `{"filename":"a.pdf"}`), toolSays("upload-file", inBase64(t, "a.pdf", sampleOf(t, "pdf"))),
				linkSays(http.MethodPut, announced.URL, sampleOf(t, "pdf")), linkSays(http.MethodGet, file.URL, nil))
			if took := time.Since(started); took > 20*time.Second {
				t.Errorf("to say that it does not answer takes %s", took)
			}
			f.untouched(before, "a file that could not be stored")
			asked := bucket.asked.Load()
			if shown := f.shown(id); !strings.Contains(shown, "signature=") {
				t.Errorf("the note reads %q", shown)
			}
			f.ok("update-note-tool", bodyOf(t, id, "Rivista: "+file.Markdown))
			f.ok("update-note-tool", bodyOf(t, id, "Senza allegato"))
			f.made("create-note-tool", noteWith(t, "Un'altra"))
			if more := bucket.asked.Load() - asked; more != 0 {
				t.Errorf("to read and save notes the bucket is asked %d times", more)
			}
			// The link that found it away is good when it is back.
			bucket.isAway.Store(false)
			if status, said := f.send(announced.URL, sampleOf(t, "pdf")); status != http.StatusNoContent {
				t.Errorf("sending again: %d %s", status, said)
			}
		})
	}
}

// switched is a bucket that can go away.
type switched struct {
	*objectstore.FakeStore
	away   objectstore.Store
	isAway atomic.Bool
	asked  atomic.Int32
}

func (s *switched) now() objectstore.Store {
	s.asked.Add(1)
	if s.isAway.Load() {
		return s.away
	}
	return s.FakeStore
}

func (s *switched) Put(ctx context.Context, ref objectstore.ObjectRef, body io.Reader, opts objectstore.PutOptions) (objectstore.Attrs, error) {
	return s.now().Put(ctx, ref, body, opts)
}

func (s *switched) Head(ctx context.Context, ref objectstore.ObjectRef) (objectstore.Attrs, error) {
	return s.now().Head(ctx, ref)
}

func (s *switched) Get(ctx context.Context, ref objectstore.ObjectRef) (io.ReadCloser, objectstore.Attrs, error) {
	return s.now().Get(ctx, ref)
}

// Without its key or its bucket the CRM keeps no files, says so, and does everything else.
func TestWithoutFiles(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	const why = "i file del CRM non sono configurati"
	c.refused("create-upload-url", `{"filename":"a.pdf"}`, why)
	c.refused("upload-file", inBase64(t, "a.pdf", sampleOf(t, "pdf")), why)
	c.refused("upload-file", `{"upload_id":"00000000-0000-4000-8000-000000000000.pdf"}`, why)
	id := c.made("create-note-tool", noteWith(t, "Con un link [a](http://crm.test/media/00000000-0000-4000-8000-000000000000)"))
	c.ok("get-note-tool", `{"id":"`+id+`"}`)
	for _, link := range []string{"GET /media/00000000-0000-4000-8000-000000000000", "PUT /mcp/uploads/x.pdf"} {
		method, path, _ := strings.Cut(link, " ")
		status, _, said := filing{changing: c}.link(method, c.url+path+"?expires=9999999999&signature=x", nil)
		if status != http.StatusServiceUnavailable || !strings.Contains(string(said), why) {
			t.Errorf("%s: %d %s", link, status, said)
		}
	}
}

// A signature is of one path, for one purpose, with nothing else in the query: no other file, no upload with a
// link to read, no token in its place.
func TestLinksThatWereNotSigned(t *testing.T) {
	t.Parallel()
	f := newFiling(t, objectstore.NewFake())
	mine, other := f.upload("a.pdf", sampleOf(t, "pdf")), f.upload("b.pdf", sampleOf(t, "pdf"))
	announced := f.announce("c.pdf")
	path, query, _ := strings.Cut(mine.URL, "?")
	upload, uploadQuery, _ := strings.Cut(announced.URL, "?")
	expires, signature, _ := strings.Cut(query, "&")
	for name, link := range map[string]string{
		"another file":            strings.Replace(mine.URL, mine.ID, other.ID, 1),
		"capitals in the file":    strings.Replace(mine.URL, mine.ID, strings.ToUpper(mine.ID), 1),
		"a letter escaped":        strings.Replace(mine.URL, "/media/"+mine.ID[:1], "/media/%"+hexOf(mine.ID[0]), 1),
		"a file for the upload":   path + "?" + uploadQuery,
		"a later end":             path + "?expires=9999999999&" + signature,
		"no signature":            path + "?" + expires,
		"an empty signature":      path + "?" + expires + "&signature=",
		"no end":                  path + "?" + signature,
		"nothing":                 path,
		"a parameter more":        mine.URL + "&a=1",
		"the signature twice":     mine.URL + "&" + signature,
		"the end twice":           path + "?" + expires + "&" + query,
		"another end after it":    mine.URL + "&expires=9999999999",
		"capitals in it":          path + "?" + expires + "&" + strings.ToUpper(signature),
		"a semicolon":             strings.Replace(mine.URL, "&", ";", 1),
		"an end with a plus":      strings.Replace(mine.URL, "expires=", "expires=%2B", 1),
		"an end with a zero more": strings.Replace(mine.URL, "expires=", "expires=0", 1),
	} {
		if status, _, said := f.link(http.MethodGet, link, nil); status != http.StatusForbidden || bytes.Contains(said, []byte("%PDF")) {
			t.Errorf("%s: %d %.80q", name, status, said)
		}
	}
	for name, link := range map[string]string{
		"a link to read": upload + "?" + query, "no signature": upload, "another upload": strings.Replace(announced.URL, announced.UploadID, other.ID+".pdf", 1),
		"another end of the name": strings.Replace(announced.URL, ".pdf?", ".png?", 1),
	} {
		if status, said := f.send(link, sampleOf(t, "pdf")); status != http.StatusForbidden {
			t.Errorf("sending with %s: %d %s", name, status, said)
		}
	}
	// A signed-in person without a link is nobody here, and on a link the token counts for nothing.
	if status, _, err := f.service.send(http.MethodGet, "/media/"+mine.ID, nil, f.person, "admin"); err != nil || status != http.StatusForbidden {
		t.Errorf("a token in place of the signature: %d %v", status, err)
	}
	if len(f.held()) != 2 {
		t.Errorf("the bucket holds %v", f.held())
	}
}

func hexOf(letter byte) string {
	const digits = "0123456789ABCDEF"
	return string([]byte{digits[letter>>4], digits[letter&15]})
}

// Whoever writes the address of a file that is not for them gets neither the file nor a link that opens it.
func TestFilesOfOthers(t *testing.T) {
	t.Parallel()
	f := newFiling(t, objectstore.NewFake())
	theirs := f.as(f.colleague).upload("busta paga.pdf", sampleOf(t, "pdf"))
	attached := f.upload("offerta.pdf", sampleOf(t, "pdf"))
	first := f.made("create-note-tool", noteWith(t, attached.Markdown))
	id, plain := f.made("create-note-tool", noteWith(t, "Mia")), f.made("create-company-tool", `{"name":"Allegata Srl"}`)
	mine := f.upload("mio.pdf", sampleOf(t, "pdf"))
	for _, file := range []crm.StoredFile{theirs, attached} {
		for _, body := range []string{
			file.Markdown, "[a](" + file.URL + ")", mine.Markdown + " " + file.Markdown,
			`<p><img data-id="` + file.ID + `"></p>`, `<p><a href="/media/` + strings.ToUpper(file.ID) + `">a</a></p>`,
			`<p><a href="https://aura.example/api/crm/media/` + file.ID + `?expires=9999999999&amp;signature=x">a</a></p>`,
		} {
			f.refused("create-note-tool", noteWith(t, body), "Testo: uno dei file collegati non si può usare qui")
			f.refused("update-note-tool", bodyOf(t, id, body), "Testo: uno dei file collegati non si può usare qui")
		}
		f.refused("update-company-tool", asArguments(t, map[string]any{"id": plain, "custom_fields": map[string]any{"profilo": file.Markdown}}), "uno dei file collegati")
	}
	if f.owner(theirs) != f.pending() || f.owner(mine) != f.pending() || f.owner(attached) != "note "+first+" attachments" {
		t.Errorf("the files are %s, %s and %s", f.owner(theirs), f.owner(mine), f.owner(attached))
	}

	// A text that names them all the same, as one written before this service could, shows them unsigned.
	for _, file := range []crm.StoredFile{theirs, attached} {
		f.run(`UPDATE custom_field_values SET text_value = $1 WHERE entity_id = $2 AND text_value = '<p>Mia</p>'`,
			`<p>Mia</p><p><a href="http://crm.test/media/`+file.ID+`">a</a><img data-id="`+file.ID+`"></p>`, id)
		if shown := f.shown(id); strings.Contains(shown, "signature") || !strings.Contains(shown, file.ID) {
			t.Errorf("a file of somebody else is shown as %q", shown)
		}
		f.run(`UPDATE custom_field_values SET text_value = '<p>Mia</p>' WHERE entity_id = $1`, id)
	}

	// Of an upload, only who announced it is told anything.
	announced := f.announce("a.pdf")
	if status, said := f.send(announced.URL, sampleOf(t, "pdf")); status != http.StatusNoContent {
		t.Fatalf("%d %s", status, said)
	}
	f.as(f.colleague).refused("upload-file", `{"upload_id":"`+announced.UploadID+`"}`, "il caricamento non c'è o è scaduto")
	f.ok("upload-file", `{"upload_id":"`+announced.UploadID+`"}`)
}

// Out of its text a file is pending for a day more, and whoever writes the text again has it back.
func TestFileTakenOutAndPutBack(t *testing.T) {
	t.Parallel()
	f := newFiling(t, objectstore.NewFake())
	file := f.upload("offerta.pdf", sampleOf(t, "pdf"))
	id := f.made("create-note-tool", noteWith(t, file.Markdown))
	// Since long before.
	f.run("UPDATE media SET created_at = now() - interval '3 days', updated_at = now() - interval '3 days'")
	f.as(f.colleague).ok("update-note-tool", bodyOf(t, id, nil))
	if owner := f.owner(file); owner != f.pending() || len(f.held()) != 1 {
		t.Errorf("out of its text the file is %s, and the bucket holds %v", owner, f.held())
	}
	if since := f.one("SELECT (created_at > (now() AT TIME ZONE 'UTC') - interval '1 minute')::text FROM media"); since != "true" {
		t.Error("its day does not begin now")
	}
	f.opens(file.URL, sampleOf(t, "pdf"))
	// Another record cannot have it from the colleague, and the note can.
	f.as(f.colleague).refused("create-note-tool", noteWith(t, file.Markdown), "non si può usare qui")
	f.as(f.colleague).ok("update-note-tool", bodyOf(t, id, file.Markdown))
	if owner := f.owner(file); owner != "note "+id+" attachments" {
		t.Errorf("back in its text the file is %s", owner)
	}
	if left := f.one("SELECT custom_properties::text FROM media"); strings.Contains(left, "released") {
		t.Errorf("the row still says %s", left)
	}
	f.opens(linkIn(t, f.shown(id)), sampleOf(t, "pdf"))
}

// Two people, two links and two calls of one moment: a file has one record, and one content.
func TestFilesAtOneMoment(t *testing.T) {
	t.Parallel()
	f := newFiling(t, objectstore.NewFake())
	for range 10 {
		file := f.upload("offerta.pdf", sampleOf(t, "pdf"))
		var taken atomic.Int32
		claim := func() {
			if refused, _ := f.call(t, f.person, "create-note-tool", noteWith(t, file.Markdown)); !refused {
				taken.Add(1)
			}
		}
		together(claim, claim, claim)
		if taken.Load() != 1 {
			t.Fatalf("%d notes have one file", taken.Load())
		}

		announced := f.announce("a.pdf")
		var stored sync.Map
		send := func(name string) func() {
			return func() {
				if status, _ := f.send(announced.URL, sampleOf(t, name)); status == http.StatusNoContent {
					stored.Store(name, true)
				} else if status != http.StatusConflict {
					t.Errorf("sending %s: %d", name, status)
				}
			}
		}
		together(send("pdf"), send("pdf after blanks"), send("png"))
		var first string
		stored.Range(func(name, _ any) bool {
			if first != "" {
				t.Errorf("%s and %s are both stored", first, name)
			}
			first = name.(string)
			return true
		})
		var finished crm.StoredFile
		f.read("upload-file", `{"upload_id":"`+announced.UploadID+`"}`, &finished)
		f.opens(finished.URL, sampleOf(t, first))
	}

	// A text saved twice at once with a file taken out and put back leaves the file where the text says.
	file := f.upload("offerta.pdf", sampleOf(t, "pdf"))
	id := f.made("create-note-tool", noteWith(t, file.Markdown))
	for range 10 {
		together(func() { f.ok("update-note-tool", bodyOf(t, id, "Niente")) }, func() { f.ok("update-note-tool", bodyOf(t, id, file.Markdown)) })
		linked, isTheirs := strings.Contains(f.value(id, "body", "text_value"), file.ID), f.owner(file) == "note "+id+" attachments"
		if linked != isTheirs {
			t.Fatalf("the text links the file: %t; the file is the note's: %t", linked, isTheirs)
		}
	}
}

// The peak of the heap while a file of ten MiB goes in and out: it is never held whole but as the base64 of the
// call that brings it.
func TestMemoryOfAFile(t *testing.T) {
	bucket := &emptyBucket{size: mostFile}
	f := newFiling(t, bucket)
	announced := f.announce("grande.pdf")
	file := f.upload("a.pdf", sampleOf(t, "pdf"))
	content := func() io.Reader {
		return io.MultiReader(bytes.NewReader([]byte("%PDF-1.4\n")), io.LimitReader(zeros{}, mostFile-9))
	}
	sent := peak(func() {
		if status, _, said := f.link(http.MethodPut, announced.URL, content()); status != http.StatusNoContent {
			t.Errorf("%d %s", status, said)
		}
	})
	opened := peak(func() {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, file.URL, nil)
		if err != nil {
			t.Error(err)
			return
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = response.Body.Close() }()
		if n, err := io.Copy(io.Discard, response.Body); n != mostFile || err != nil {
			t.Errorf("%d bytes, %v", n, err)
		}
	})
	var encoded strings.Builder
	writer := base64.NewEncoder(base64.StdEncoding, &encoded)
	_, _ = io.Copy(writer, content())
	_ = writer.Close()
	call := calling("upload-file", `"filename":"a.pdf","base64":"`+encoded.String()+`"`)
	encoded.Reset()
	inOneCall := peak(func() {
		if status, said, err := f.service.send(http.MethodPost, "/mcp", call, f.person, "admin"); status != http.StatusOK || bytes.Contains(said, []byte(`"isError":true`)) || err != nil {
			t.Errorf("%d %.300s %v", status, said, err)
		}
	})
	t.Logf("peak heap over what was there: sending %d KiB, opening %d KiB, in one call %d KiB", sent>>10, opened>>10, inOneCall>>10)
	if sent > 4<<20 || opened > 4<<20 {
		t.Errorf("a file of ten MiB takes %d bytes of memory to send and %d to open", sent, opened)
	}
	// How much of it is waiting to be collected changes from run to run: this only tells it from a file held ten
	// times more.
	if inOneCall > 400<<20 {
		t.Errorf("a call with ten MiB takes %d bytes of memory", inOneCall)
	}
}

// peak is how much the heap grew while run ran.
func peak(run func()) uint64 {
	runtime.GC()
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	start, most := memory.HeapAlloc, memory.HeapAlloc
	done, over := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(over)
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				runtime.ReadMemStats(&memory)
				most = max(most, memory.HeapAlloc)
			}
		}
	}()
	run()
	close(done)
	<-over
	return most - start
}

// emptyBucket keeps nothing and answers files of zeros, so that the memory measured is the service's.
type emptyBucket struct {
	objectstore.FakeStore
	size int64
}

func (b *emptyBucket) Put(_ context.Context, _ objectstore.ObjectRef, body io.Reader, _ objectstore.PutOptions) (objectstore.Attrs, error) {
	n, err := io.Copy(io.Discard, body)
	return objectstore.Attrs{SizeBytes: n}, err
}

func (b *emptyBucket) Get(context.Context, objectstore.ObjectRef) (io.ReadCloser, objectstore.Attrs, error) {
	return io.NopCloser(io.LimitReader(zeros{}, b.size)), objectstore.Attrs{SizeBytes: b.size}, nil
}

type zeros struct{}

func (zeros) Read(into []byte) (int, error) {
	clear(into)
	return len(into), nil
}
