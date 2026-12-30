package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/testenv"
)

// blankPDF is a PDF of empty pages that poppler opens; cut in half, one it does not.
func blankPDF(pages int) []byte {
	kids := make([]string, pages)
	for i := range kids {
		kids[i] = fmt.Sprintf("%d 0 R", i+3)
	}
	objects := []string{"<</Type/Catalog/Pages 2 0 R>>",
		fmt.Sprintf("<</Type/Pages/Kids[%s]/Count %d>>", strings.Join(kids, " "), pages)}
	for range pages {
		objects = append(objects, "<</Type/Page/Parent 2 0 R/MediaBox[0 0 612 792]>>")
	}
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
	whole := blankPDF(1)
	for name, test := range map[string]struct {
		content []byte
		code    int
	}{
		"cut in half": {whole[:len(whole)/2], exitCannotOpen},
		"too long":    {blankPDF(maxScannedPDFPages + 1), exitTooLong},
		"20 pages":    {blankPDF(maxScannedPDFPages), 1},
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

func TestAScanWithNothingOnAnyPageHasNoText(t *testing.T) {
	desk := newScanDesk(t, 2)
	desk.answer = func(int) pageAnswer { return says("  ") }
	if text, err := desk.pass(); err != nil || text != "" {
		t.Fatalf("text %q, %v", text, err)
	}
}

// A written scan with a blank page among its pages is read, under each page's own number.
func TestAScanWithABlankPageIsRead(t *testing.T) {
	desk := newScanDesk(t, 4)
	desk.answer = failing(says(" "), 1, 3)
	if text, err := desk.pass(); err != nil || text != "PDF page 2:\ntesto 2\n\nPDF page 4:\ntesto 4" {
		t.Fatalf("text %q, %v", text, err)
	}
}

// A picture the model did not finish keeps what it had: a blank description, and its row.
func TestAnUnfinishedEmptyAnswerDoesNotFailAPicture(t *testing.T) {
	desk := newScanDesk(t, 1)
	desk.answer = func(int) pageAnswer { return unfinished }
	picture := filepath.Join(t.TempDir(), "foto.png")
	if err := os.WriteFile(picture, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if text, err := desk.runtime.derive(t.Context(), mediaKindImage, picture, "foto.png"); err != nil || text != "" {
		t.Fatalf("text %q, %v", text, err)
	}
}
