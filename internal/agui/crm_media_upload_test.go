package agui

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

// uploadCRM answers each upload verb with its own payload, as Relaticle's two tools do.
type uploadCRM struct {
	answers map[string]mcp.ToolPayload
	errs    map[string]error
	calls   []crmCall
}

func (u *uploadCRM) Call(ctx context.Context, entity, verb string, args map[string]any) (mcp.ToolPayload, error) {
	u.calls = append(u.calls, crmCall{identityctx.IdentityID(ctx), entity, verb, args})
	return u.answers[verb], u.errs[verb]
}

// relaticleUploads stands in for Relaticle's ReceiveUploadController, recording what it got.
type relaticleUploads struct {
	status int
	body   []byte
	header http.Header
	length int64
	puts   int
}

func (f *relaticleUploads) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.puts++
	f.header, f.length = r.Header.Clone(), r.ContentLength
	f.body, _ = io.ReadAll(r.Body)
	w.WriteHeader(f.status)
}

func uploadForm(t *testing.T, field, name string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	part, err := form.CreateFormFile(field, name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(content)
	_ = form.Close()
	return &buf, form.FormDataContentType()
}

func postFile(t *testing.T, handler http.Handler, field, name string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	body, contentType := uploadForm(t, field, name, content)
	req := withPrincipal(httptest.NewRequest(http.MethodPost, "/api/crm/files", body), "id-1")
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func uploadAnswers(base string) map[string]mcp.ToolPayload {
	return map[string]mcp.ToolPayload{
		mcp.CRMUploadURL: {Text: `{"upload_id":"WS.ID.a.pdf","url":"` + base + `/mcp/uploads/WS.ID.a.pdf?expires=1&signature=` +
			testMediaSig + `","headers":{"Content-Type":"application/octet-stream"},"expires_at":"2026-12-10T21:07:47+00:00"}`},
		mcp.CRMUploadFile: {Text: `{"file_id":"` + testMediaUUID + `","name":"a.pdf","url":"` + base + `/media/` + testMediaUUID +
			`?expires=1765400000&signature=` + testMediaSig + `","mime_type":"application/pdf","size":8}`},
	}
}

// The file goes to Relaticle in its three steps, as the person, and the answer's link is the
// daemon's.
func TestCRMFileUploadRunsRelaticlesSteps(t *testing.T) {
	relaticle := &relaticleUploads{status: http.StatusNoContent}
	srv := httptest.NewServer(relaticle)
	defer srv.Close()
	crm := &uploadCRM{answers: uploadAnswers(srv.URL)}
	rec := postFile(t, crmMediaServer(srv.URL, crm), "file", `C:\Documenti\a.pdf`, []byte("%PDF-1.4"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	want := `{"file_id":"` + testMediaUUID + `","name":"a.pdf","url":"/api/crm/media/` + testMediaUUID +
		`?expires=1765400000&signature=` + testMediaSig + `","mime_type":"application/pdf","size":8}`
	if rec.Body.String() != want {
		t.Fatalf("body\n got %s\nwant %s", rec.Body, want)
	}
	if string(relaticle.body) != "%PDF-1.4" || relaticle.length != 8 ||
		relaticle.header.Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("PUT got %q, length %d, type %q", relaticle.body, relaticle.length, relaticle.header.Get("Content-Type"))
	}
	for _, call := range crm.calls {
		if call.identity != "id-1" {
			t.Fatalf("a step ran as %q", call.identity)
		}
	}
	if len(crm.calls) != 2 || crm.calls[0].verb != mcp.CRMUploadURL || crm.calls[0].args["filename"] != "a.pdf" ||
		crm.calls[1].verb != mcp.CRMUploadFile || crm.calls[1].args["upload_id"] != "WS.ID.a.pdf" ||
		crm.calls[1].args["filename"] != "a.pdf" {
		t.Fatalf("calls %+v", crm.calls)
	}
}

// Each way the upload can fail says which, and stops before the next step.
func TestCRMFileUploadFailures(t *testing.T) {
	refusal := mcp.DecodeToolCallError("crm", "create-upload-url", "I file di tipo exe non sono accettati.")
	for name, c := range map[string]struct {
		field, file string
		size        int
		put         int
		answers     func(base string) map[string]mcp.ToolPayload
		errs        map[string]error
		status      int
		code        string
		calls, puts int
	}{
		"no file field":    {field: "other", file: "a.pdf", size: 8, status: http.StatusBadRequest, code: "invalid_file"},
		"a hidden name":    {field: "file", file: ".env", size: 8, status: http.StatusBadRequest, code: "invalid_file"},
		"over the limit":   {field: "file", file: "a.pdf", size: crmMediaMaxBytes + 1, status: http.StatusRequestEntityTooLarge, code: "crm_file_too_large"},
		"a refused type":   {field: "file", file: "a.exe", size: 8, errs: map[string]error{mcp.CRMUploadURL: refusal}, status: http.StatusUnprocessableEntity, code: "crm_refused", calls: 1},
		"another host":     {field: "file", file: "a.pdf", size: 8, answers: func(string) map[string]mcp.ToolPayload { return uploadAnswers("http://elsewhere") }, status: http.StatusBadGateway, code: "crm_unreadable", calls: 1},
		"PUT too large":    {field: "file", file: "a.pdf", size: 8, put: http.StatusRequestEntityTooLarge, status: http.StatusRequestEntityTooLarge, code: "crm_file_too_large", calls: 1, puts: 1},
		"PUT refused":      {field: "file", file: "a.pdf", size: 8, put: http.StatusForbidden, status: http.StatusBadGateway, code: "crm_unreachable", calls: 1, puts: 1},
		"upload-file says": {field: "file", file: "a.pdf", size: 8, put: http.StatusNoContent, errs: map[string]error{mcp.CRMUploadFile: refusal}, status: http.StatusUnprocessableEntity, code: "crm_refused", calls: 2, puts: 1},
	} {
		t.Run(name, func(t *testing.T) {
			relaticle := &relaticleUploads{status: c.put}
			srv := httptest.NewServer(relaticle)
			defer srv.Close()
			answers := uploadAnswers(srv.URL)
			if c.answers != nil {
				answers = c.answers(srv.URL)
			}
			crm := &uploadCRM{answers: answers, errs: c.errs}
			rec := postFile(t, crmMediaServer(srv.URL, crm), c.field, c.file, bytes.Repeat([]byte("x"), c.size))
			if rec.Code != c.status || crmErrorCode(t, rec)["error"] != c.code {
				t.Fatalf("status %d body %s", rec.Code, rec.Body)
			}
			if len(crm.calls) != c.calls || relaticle.puts != c.puts {
				t.Fatalf("calls %d puts %d", len(crm.calls), relaticle.puts)
			}
		})
	}
}

// Without a media base, or without a session, nothing is sent.
func TestCRMFileUploadNeedsTheCRMAndASession(t *testing.T) {
	crm := &uploadCRM{}
	body, contentType := uploadForm(t, "file", "a.pdf", []byte("x"))
	req := httptest.NewRequest(http.MethodPost, "/api/crm/files", body)
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	crmMediaServer("http://crm", crm).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session: %d", rec.Code)
	}
	if rec := postFile(t, crmServer(crm), "file", "a.pdf", []byte("x")); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("no media base: %d", rec.Code)
	}
	if len(crm.calls) != 0 {
		t.Fatalf("calls %+v", crm.calls)
	}
}
