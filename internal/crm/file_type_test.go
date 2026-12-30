package crm

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// archive is a zip with empty files of these names.
func archive(t *testing.T, names ...string) []byte {
	t.Helper()
	var written bytes.Buffer
	writer := zip.NewWriter(&written)
	for _, name := range names {
		if _, err := writer.Create(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return written.Bytes()
}

// compound is a compound file of this version, whose directory begins at sector with a root of that class.
func compound(shift uint16, sector uint32, class string) []byte {
	content := make([]byte, int(sector+2)<<shift)
	copy(content, "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")
	binary.LittleEndian.PutUint16(content[30:], shift)
	binary.LittleEndian.PutUint32(content[48:], sector)
	copy(content[(int(sector)+1)<<shift+80:], class)
	return content
}

func TestTypeOfContent(t *testing.T) {
	const (
		word97 = "\x06\x09\x02\x00\x00\x00\x00\x00\xc0\x00\x00\x00\x00\x00\x00\x46"
		word95 = "\x00\x09\x02\x00\x00\x00\x00\x00\xc0\x00\x00\x00\x00\x00\x00\x46"
		excel  = "\x20\x08\x02\x00\x00\x00\x00\x00\xc0\x00\x00\x00\x00\x00\x00\x46"
		png    = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	)
	far := compound(9, 3, word97)
	binary.LittleEndian.PutUint32(far[48:], 0xFFFFFFFE)
	big := make([]string, 0, 3000)
	for i := range cap(big) {
		big = append(big, fmt.Sprintf("customXml/item%d.xml", i))
	}
	office := []string{"[Content_Types].xml", "_rels/.rels", "docProps/app.xml"}
	for name, test := range map[string]struct {
		content []byte
		want    fileType
		isGood  bool
	}{
		"pdf":                      {[]byte("%PDF-1.7\n"), pdfType, true},
		"pdf after blanks":         {[]byte("\r\n \t%PDF-1.7\n"), pdfType, true},
		"pdf after a page":         {[]byte("<html>%PDF-1.7\n"), fileType{}, false},
		"png":                      {[]byte(png), pngType, true},
		"png with another first":   {[]byte(strings.Replace(png, "IHDR", "tEXt", 1)), fileType{}, false},
		"eight bytes of a png":     {[]byte(png[:8]), fileType{}, false},
		"jpeg":                     {[]byte("\xff\xd8\xff\xe0\x00\x10JFIF"), jpegType, true},
		"gif":                      {[]byte("GIF89a\x01\x00"), gifType, true},
		"webp":                     {[]byte("RIFF\x22\x00\x00\x00WEBPVP8 "), webpType, true},
		"bitmap":                   {[]byte("BM\x00\x00"), fileType{}, false},
		"docx":                     {archive(t, append(office, "word/document.xml")...), docxType, true},
		"xlsx":                     {archive(t, append(office, "xl/workbook.xml")...), xlsxType, true},
		"pptx":                     {archive(t, append(office, "ppt/presentation.xml")...), pptxType, true},
		"docx with its part last":  {archive(t, append(append(office, big...), "word/document.xml")...), docxType, true},
		"docx without its types":   {archive(t, "word/document.xml"), fileType{}, false},
		"types and nothing else":   {archive(t, office...), fileType{}, false},
		"jar":                      {archive(t, "META-INF/MANIFEST.MF", "words/a"), fileType{}, false},
		"zip cut short":            {archive(t, append(office, "word/document.xml")...)[:60], fileType{}, false},
		"doc of Word 97":           {compound(9, 3, word97), docType, true},
		"doc of Word 95":           {compound(9, 0, word95), docType, true},
		"doc in large sectors":     {compound(12, 1, word97), docType, true},
		"xls":                      {compound(9, 3, excel), fileType{}, false},
		"compound without a class": {compound(9, 3, ""), fileType{}, false},
		"compound cut short":       {compound(9, 3, word97)[:600], fileType{}, false},
		"compound of its first":    {compound(9, 3, word97)[:20], fileType{}, false},
		"directory out of it":      {far, fileType{}, false},
		"sectors of no size":       {append([]byte(nil), withShift(compound(9, 3, word97), 63)...), fileType{}, false},
		"nothing":                  {nil, fileType{}, false},
		"blanks alone":             {bytes.Repeat([]byte(" "), 2000), fileType{}, false},
	} {
		got, isGood := typeOfContent(bytes.NewReader(test.content), int64(len(test.content)))
		if isGood != test.isGood || isGood && got != test.want {
			t.Errorf("%s is %q %t, want %q %t", name, got.mime, isGood, test.want.mime, test.isGood)
		}
	}
}

// The documents that the office programs write.
func TestTypeOfRealDocuments(t *testing.T) {
	folder := filepath.Join("..", "..", "scripts", "fixtures", "document_pipeline_e2e")
	for name, want := range map[string]fileType{"sample.doc": docType, "sample.docx": docxType, "sample.xlsx": xlsxType, "sample.pptx": pptxType, "sample.xls": {}, "sample.ppt": {}} {
		content, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			t.Fatal(err)
		}
		if got, isGood := typeOfContent(bytes.NewReader(content), int64(len(content))); isGood != (want != fileType{}) || isGood && got != want {
			t.Errorf("%s is %q %t, want %q", name, got.mime, isGood, want.mime)
		}
	}
}

func withShift(content []byte, shift uint16) []byte {
	binary.LittleEndian.PutUint16(content[30:], shift)
	return content
}

// Which address in a text is a file's, as the recording has it (files-at-other-addresses).
func TestFileAt(t *testing.T) {
	const id = "0a11ce00-0000-4000-8000-000000000001"
	for address, want := range map[string]string{
		"http://crm.test/media/" + id: id, "/media/" + id: id, "https://altro.example/x/media/" + id + "?a=1#b": id,
		"HTTP://crm.test/media/" + strings.ToUpper(id): id, "http://crm.test/media/" + id + "/": id, "http://crm.test/media/" + id + "/x": id,
		"http://crm.test/?a=/media/" + id: id, "http://crm.test/altri-media/" + id: "", "http://crm.test/media/x/" + id: "", "media/" + id: "",
		"http://crm.test/media/" + id + "0": "", "http://crm.test/media/" + id[1:]: "", "http://crm.test/media/": "", "": "", id: "",
	} {
		if got := fileAt(address); got != want {
			t.Errorf("%q is the file %q, want %q", address, got, want)
		}
	}
}

func TestLinksToFiles(t *testing.T) {
	const (
		one, two = "0a11ce00-0000-4000-8000-000000000001", "0a11ce00-0000-4000-8000-000000000002"
		stranger = "0a11ce00-0000-4000-8000-000000000003"
		base     = "http://crm.test"
	)
	files := []string{one, two}
	open := func(id string) string { return base + "/media/" + id + "?expires=1&signature=s" }
	for sent, want := range map[string][2]string{
		`<a href="https://aura.example/api/crm/media/` + one + `?expires=1&amp;signature=x#page=3&amp;b=&#34;" rel="x">a</a>`: {
			`<a href="` + base + `/media/` + one + `#page=3&amp;b=&#34;" rel="x">a</a>`,
			`<a href="` + base + `/media/` + one + `?expires=1&amp;signature=s#page=3&amp;b=&#34;" rel="x">a</a>`,
		},
		`<img src="/media/` + one + `" alt="x">`: {`<img alt="x" data-id="` + one + `">`, `<img alt="x" data-id="` + one + `" src="` + base + `/media/` + one + `?expires=1&amp;signature=s">`},
		// The name comes before the address, unless it is nobody's.
		`<img data-id="` + two + `" src="/media/` + one + `">`:      {`<img data-id="` + two + `">`, `<img data-id="` + two + `" src="` + base + `/media/` + two + `?expires=1&amp;signature=s">`},
		`<img data-id="` + stranger + `" src="/media/` + one + `">`: {`<img data-id="` + one + `">`, `<img data-id="` + one + `" src="` + base + `/media/` + one + `?expires=1&amp;signature=s">`},
		// What is not a file of the record stays as it was written.
		`<a href="/media/` + stranger + `">a</a><img data-id="` + stranger + `"><img data-id="x" src="https://a.example/b.png">`: {
			`<a href="/media/` + stranger + `">a</a><img data-id="` + stranger + `"><img data-id="x" src="https://a.example/b.png">`,
			`<a href="/media/` + stranger + `">a</a><img data-id="` + stranger + `"><img data-id="x" src="https://a.example/b.png">`,
		},
		`<p>` + base + `/media/` + one + `</p><a title="/media/` + one + `" href="https://a.example">a</a>`: {
			`<p>` + base + `/media/` + one + `</p><a title="/media/` + one + `" href="https://a.example">a</a>`,
			`<p>` + base + `/media/` + one + `</p><a title="/media/` + one + `" href="https://a.example">a</a>`,
		},
	} {
		kept := keptLinks(sent, base, files)
		if kept != want[0] {
			t.Errorf("%s\nis kept as\n%s\nwant\n%s", sent, kept, want[0])
		}
		if signed := signedLinks(kept, files, open); signed != want[1] {
			t.Errorf("%s\nis answered as\n%s\nwant\n%s", sent, signed, want[1])
		}
	}
	if got := filesNamed(`<a href="/media/`+two+`">a</a>`, `<img data-id="`+one+`" src="/media/`+two+`">`); fmt.Sprint(got) != fmt.Sprint([]string{two, one}) {
		t.Errorf("the files named are %v", got)
	}
}

// An archive is refused for its entries before its directory is read: one of 10 MiB holds enough of them to
// take tens of megabytes.
func TestAnArchiveOfTooManyEntriesIsRefused(t *testing.T) {
	entries := func(count int) []byte {
		names := []string{"[Content_Types].xml", "word/document.xml"}
		for i := len(names); i < count; i++ {
			names = append(names, fmt.Sprintf("word/%d", i))
		}
		return archive(t, names...)
	}
	typed := func(content []byte) bool {
		kind, isGood := typeOfContent(bytes.NewReader(content), int64(len(content)))
		if isGood && kind != docxType {
			t.Errorf("typed as %v", kind)
		}
		return isGood
	}
	if !typed(entries(mostArchived)) || typed(entries(mostArchived+1)) {
		t.Errorf("the most entries an archive may have is not %d", mostArchived)
	}

	// An end record that says one entry: the directory would be read whole all the same.
	huge := entries(60_000)
	lying := slices.Clone(huge)
	end := bytes.LastIndex(lying, []byte("PK\x05\x06"))
	binary.LittleEndian.PutUint16(lying[end+8:], 1)
	binary.LittleEndian.PutUint16(lying[end+10:], 1)
	for name, content := range map[string][]byte{"honest": huge, "lying": lying} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		isGood := typed(content)
		runtime.ReadMemStats(&after)
		if took := after.TotalAlloc - before.TotalAlloc; isGood || took > 1<<20 {
			t.Errorf("%s: taken %t, %d bytes allocated for %d of archive", name, isGood, took, len(content))
		}
	}
}
