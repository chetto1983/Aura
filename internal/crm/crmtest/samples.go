//go:build db_integration || crm_oracle

package crmtest

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"regexp"
	"strings"
	"testing"
)

// mostFile is the size of the largest file a note takes.
const mostFile = 10 << 20

// Sample is a file that a scenario uploads. The recording keeps its name, never its bytes: they are made
// here, the same at every run.
func Sample(t testing.TB, name string) []byte {
	t.Helper()
	content := sample(name)
	if content == nil {
		t.Fatalf("no file is called %q", name)
	}
	return content
}

var sampleNames = []string{
	"pdf", "pdf after blanks", "png", "jpeg", "gif", "webp", "docx", "xlsx", "pptx", "doc", "empty", "largest",
	"too large", "page", "text", "drawing", "zip", "ole", "png in its first bytes", "gif then a page",
}

func sample(name string) []byte {
	switch name {
	case "pdf":
		return []byte("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n" +
			"3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 72 72]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n")
	case "pdf after blanks":
		return append([]byte("\n\n"), sample("pdf")...)
	case "png":
		return drawn(func(w *bytes.Buffer, i image.Image) error { return png.Encode(w, i) })
	case "jpeg":
		return drawn(func(w *bytes.Buffer, i image.Image) error { return jpeg.Encode(w, i, nil) })
	case "gif":
		return drawn(func(w *bytes.Buffer, i image.Image) error { return gif.Encode(w, i, nil) })
	case "webp":
		content, _ := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA")
		return content
	case "docx":
		return zipped("[Content_Types].xml", "_rels/.rels", "word/document.xml")
	case "xlsx":
		return zipped("[Content_Types].xml", "_rels/.rels", "xl/workbook.xml")
	case "pptx":
		return zipped("[Content_Types].xml", "_rels/.rels", "ppt/presentation.xml")
	case "doc":
		return wordDocument()
	case "empty":
		return []byte{}
	case "largest":
		return paddedPDF(mostFile)
	case "too large":
		return paddedPDF(mostFile + 1)
	case "page":
		return []byte("<!DOCTYPE html><html><body><script>alert(1)</script></body></html>")
	case "text":
		return []byte("solo testo")
	case "drawing":
		return []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	case "zip":
		return zipped("foto.txt")
	case "ole":
		return append([]byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"), make([]byte, 1016)...)
	case "png in its first bytes":
		return append([]byte("\x89PNG\r\n\x1a\n"), sample("page")...)
	case "gif then a page":
		return append(sample("gif"), sample("page")...)
	}
	return nil
}

// SampleMark is the mark of the file with these bytes, empty when they are none's.
func SampleMark(content []byte) string {
	for _, name := range sampleNames {
		if bytes.Equal(sample(name), content) {
			return "<file " + name + ">"
		}
	}
	return ""
}

var (
	fileMark   = regexp.MustCompile(`^<file ([^>]+)>$`)
	base64Mark = regexp.MustCompile(`<base64 of ([^>]+)>`)
)

// SampleMarked is the file whose mark a recorded step has for its body.
func SampleMarked(t testing.TB, mark any) []byte {
	t.Helper()
	text, _ := mark.(string)
	named := fileMark.FindStringSubmatch(text)
	if named == nil {
		t.Fatalf("%v is no file's mark", mark)
	}
	return Sample(t, named[1])
}

// WithSamples puts the files, in base64, where the arguments of a recorded call have their marks.
func WithSamples(t testing.TB, arguments any) any {
	t.Helper()
	return walk(arguments, func(text string) string {
		if !strings.Contains(text, "<base64 of ") {
			return text
		}
		return base64Mark.ReplaceAllStringFunc(text, func(mark string) string {
			return base64.StdEncoding.EncodeToString(Sample(t, base64Mark.FindStringSubmatch(mark)[1]))
		})
	})
}

func drawn(encode func(*bytes.Buffer, image.Image) error) []byte {
	small := image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.White, color.RGBA{R: 200, A: 255}})
	small.SetColorIndex(1, 1, 1)
	var written bytes.Buffer
	if err := encode(&written, small); err != nil {
		panic(err)
	}
	return written.Bytes()
}

func zipped(names ...string) []byte {
	var written bytes.Buffer
	archive := zip.NewWriter(&written)
	for _, name := range names {
		entry, err := archive.Create(name)
		if err == nil {
			_, err = entry.Write([]byte(`<?xml version="1.0"?><x/>`))
		}
		if err != nil {
			panic(err)
		}
	}
	if err := archive.Close(); err != nil {
		panic(err)
	}
	return written.Bytes()
}

func paddedPDF(size int) []byte {
	content := sample("pdf")
	return append(content, bytes.Repeat([]byte("\n"), size-len(content))...)
}

// wordDocument is the smallest compound file that Word 97 could have written: a header, one sector of the
// allocation table, one of the directory, and the stream with the text.
func wordDocument() []byte {
	const (
		sector     = 512
		streamSize = 4096 // a shorter one would need the table of the short streams
		ofTable    = 0xFFFFFFFD
		end        = 0xFFFFFFFE
		free       = 0xFFFFFFFF
	)
	le := binary.LittleEndian
	header := make([]byte, sector)
	copy(header, "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")
	le.PutUint16(header[24:], 0x3E)   // minor version
	le.PutUint16(header[26:], 3)      // major version
	le.PutUint16(header[28:], 0xFFFE) // byte order
	le.PutUint16(header[30:], 9)      // sectors of 512
	le.PutUint16(header[32:], 6)      // short sectors of 64
	le.PutUint32(header[44:], 1)      // one sector of table
	le.PutUint32(header[48:], 1)      // the directory is in sector 1
	le.PutUint32(header[56:], streamSize)
	le.PutUint32(header[60:], end) // no short streams
	le.PutUint32(header[68:], end) // no more tables
	for at := 76; at < sector; at += 4 {
		le.PutUint32(header[at:], free)
	}
	le.PutUint32(header[76:], 0) // the table is in sector 0

	table := make([]byte, sector)
	for at := 0; at < sector; at += 4 {
		le.PutUint32(table[at:], free)
	}
	le.PutUint32(table[0:], ofTable)
	le.PutUint32(table[4:], end)
	const first, last = 2, 2 + streamSize/sector - 1
	for i := uint32(first); i < last; i++ {
		le.PutUint32(table[4*i:], i+1)
	}
	le.PutUint32(table[4*last:], end)

	directory := make([]byte, sector)
	entry := func(at int, name string, kind byte, child, start, size uint32) []byte {
		one := directory[128*at : 128*(at+1)]
		for i := range len(name) {
			one[2*i] = name[i]
		}
		one[64] = byte(2 * (len(name) + 1))
		one[66], one[67] = kind, 1
		le.PutUint32(one[68:], free)
		le.PutUint32(one[72:], free)
		le.PutUint32(one[76:], child)
		le.PutUint32(one[116:], start)
		le.PutUint32(one[120:], size)
		return one
	}
	root := entry(0, "Root Entry", 5, 1, end, 0)
	copy(root[80:], "\x06\x09\x02\x00\x00\x00\x00\x00\xc0\x00\x00\x00\x00\x00\x00\x46") // Word.Document.8
	entry(1, "WordDocument", 2, free, first, streamSize)

	stream := make([]byte, streamSize)
	copy(stream, "\xec\xa5\xc1\x00") // the mark of a Word 97 text
	return bytes.Join([][]byte{header, table, directory, stream}, nil)
}
