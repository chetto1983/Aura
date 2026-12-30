package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/testenv"
)

// onePagePDF is a PDF poppler opens; cut in half, one it does not.
func onePagePDF() []byte {
	objects := []string{"<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[3 0 R]/Count 1>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 612 792]>>"}
	out := bytes.NewBufferString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, body := range objects {
		offsets[i] = out.Len()
		fmt.Fprintf(out, "%d 0 obj%s endobj\n", i+1, body)
	}
	xref := out.Len()
	fmt.Fprintf(out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(out, "trailer<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return out.Bytes()
}

// A file poppler cannot open has its own exit code, whatever the settings store is doing: here
// it does not answer, which fails a file that does open.
func TestRunSaysAPDFCannotBeOpenedEvenWithTheServicesDown(t *testing.T) {
	testenv.Executable(t, "pdfinfo")
	t.Chdir(t.TempDir())
	t.Setenv("AURA_DB_URL", "postgres://aura_app:x@127.0.0.1:1/aura?connect_timeout=1")
	whole := onePagePDF()
	for name, test := range map[string]struct {
		content []byte
		code    int
	}{
		"cut in half": {whole[:len(whole)/2], exitCannotOpen},
		"whole":       {whole, 1},
	} {
		path := filepath.Join(t.TempDir(), "scan.pdf")
		if err := os.WriteFile(path, test.content, 0o600); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		if code := run(t.Context(), []string{"-kind", "pdf", path}, &stdout, &stderr); code != test.code {
			t.Errorf("%s: exit %d, want %d; stderr %q", name, code, test.code, stderr.String())
		}
	}
}

func TestRunSaysWhyAPasswordStopsIt(t *testing.T) {
	testenv.Executable(t, "pdfinfo")
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"-kind", "pdf", "testdata/password.pdf"}, &stdout, &stderr); code != exitCannotOpen ||
		!strings.Contains(stderr.String(), "Incorrect password") {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
}

// scanOf reads a scan of as many pages as there are answers, one vision reply each.
func scanOf(t *testing.T, answers ...string) (string, int, error) {
	t.Helper()
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"content":%q},"finish_reason":"stop"}]}`, answers[asked])
		asked++
	}))
	t.Cleanup(srv.Close)
	cfg := &config.Config{LLM: llm.Config{Provider: "ollama", Model: "m", BaseURL: srv.URL}}
	runtime := newMediaRuntime(cfg, storedServicesKey("k"), srv.Client(), true, nil)
	runtime.renderPDF = func(_ context.Context, _, outDir string) ([]string, error) {
		pages := make([]string, len(answers))
		for i := range pages {
			pages[i] = filepath.Join(outDir, fmt.Sprintf("page-%d.png", i+1))
			if err := os.WriteFile(pages[i], []byte("page"), 0o600); err != nil {
				return nil, err
			}
		}
		return pages, nil
	}
	text, err := runtime.describeScannedPDF(t.Context(), "scan.pdf")
	return text, asked, err
}

func TestAScanWithNothingOnAnyPageHasNoText(t *testing.T) {
	text, asked, err := scanOf(t, "", "  ")
	if err != nil || text != "" || asked != 2 {
		t.Fatalf("text %q after %d pages, %v", text, asked, err)
	}
}

// A page with nothing on it beside written ones is still a failure, as before: indexing the
// rest would keep a cut document for good.
func TestAScanWithOnePageMissingStillFails(t *testing.T) {
	for _, answers := range [][]string{{"uno", ""}, {"", "due", "tre"}} {
		if text, asked, err := scanOf(t, answers...); err == nil || asked != 2 {
			t.Errorf("%q: text %q after %d pages, %v", answers, text, asked, err)
		}
	}
}
