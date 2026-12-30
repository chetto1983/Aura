package crm

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// fileType is a kind of file that a note takes.
type fileType struct {
	mime string
	// extension names the file in the bucket.
	extension string
	// shown is whether a browser shows it in the page. Anything else it saves.
	shown bool
}

var (
	pdfType  = fileType{mime: "application/pdf", extension: "pdf"}
	docType  = fileType{mime: "application/msword", extension: "doc"}
	docxType = fileType{mime: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", extension: "docx"}
	xlsxType = fileType{mime: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", extension: "xlsx"}
	pptxType = fileType{mime: "application/vnd.openxmlformats-officedocument.presentationml.presentation", extension: "pptx"}
	pngType  = fileType{mime: "image/png", extension: "png", shown: true}
	jpegType = fileType{mime: "image/jpeg", extension: "jpg", shown: true}
	gifType  = fileType{mime: "image/gif", extension: "gif", shown: true}
	webpType = fileType{mime: "image/webp", extension: "webp", shown: true}

	fileTypes = []fileType{pdfType, docType, docxType, xlsxType, pptxType, pngType, jpegType, gifType, webpType}
	// fileMimes are what claims and links ask of a row, so that one that says anything else is no file of ours.
	fileMimes = func() []string {
		var mimes []string
		for _, one := range fileTypes {
			mimes = append(mimes, one.mime)
		}
		return mimes
	}()
)

func fileTypeOf(mime string) (fileType, bool) {
	i := slices.IndexFunc(fileTypes, func(one fileType) bool { return one.mime == mime })
	if i < 0 {
		return fileType{}, false
	}
	return fileTypes[i], true
}

// acceptedNames are the ends of the names taken, and acceptedText how a refusal says them.
var acceptedNames = []string{"pdf", "doc", "docx", "xlsx", "pptx", "jpg", "jpeg", "png", "gif", "webp"}

const (
	acceptedText = "Accettati: PDF, Word (doc, docx), Excel (xlsx), PowerPoint (pptx) e immagini (jpg, png, gif, webp), fino a 10 MB."
	fileLabel    = "File"
)

// storedFileName is a file's name as it is kept: without the folders it came from and what cannot be
// written on one line.
func storedFileName(sent string) (string, error) {
	name := sent[strings.LastIndexAny(sent, `/\`)+1:]
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, "")))
	extension := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	switch {
	case name == "":
		return "", fileError("serve il nome, con la sua estensione. " + acceptedText)
	case utf8.RuneCountInString(name) > nameLimit:
		return "", fileError("il nome non può superare 255 caratteri.")
	case !slices.Contains(acceptedNames, extension):
		return "", fileError("«" + short(name) + "» non è di un tipo che si può allegare. " + acceptedText)
	}
	return name, nil
}

func fileError(text string) error { return &InputError{fileLabel + ": " + text} }

// headSize is how much of a file is read to know its type.
const headSize = 1024

// typeOfContent says what a file is by what is in it, whatever its name. The type is what the browser is
// told, so a page never passes for a picture.
func typeOfContent(content io.ReaderAt, size int64) (fileType, bool) {
	head := make([]byte, min(size, headSize))
	if _, err := content.ReadAt(head, 0); err != nil && err != io.EOF {
		return fileType{}, false
	}
	switch mime := http.DetectContentType(bytes.TrimLeft(head, blanks)); mime {
	case pdfType.mime:
		return pdfType, true
	case pngType.mime:
		// Eight bytes make a PNG for the detector: a page may follow them.
		return pngType, len(head) >= 16 && string(head[12:16]) == "IHDR"
	case jpegType.mime, gifType.mime, webpType.mime:
		return fileTypeOf(mime)
	case "application/zip":
		return officeType(content, size)
	}
	return docType, isWordDocument(content, head)
}

// mostArchived is how many entries the archive of an Office document may have.
const mostArchived = 5000

// centralHeader begins each entry of an archive's directory.
var centralHeader = []byte("PK\x01\x02")

// isOverfull says whether content holds more entry headers than an archive may. archive/zip reads a
// directory to its last header whatever count the archive gives, so they are counted as bytes before it
// reads any. One that cannot be read counts as overfull.
func isOverfull(content io.ReaderAt, size int64) bool {
	from, buffer := io.NewSectionReader(content, 0, size), make([]byte, 32<<10)
	for count, kept := 0, 0; ; {
		n, err := from.Read(buffer[kept:])
		n += kept
		count += bytes.Count(buffer[:n], centralHeader)
		if count > mostArchived {
			return true
		}
		if err != nil {
			return err != io.EOF
		}
		// A header cut in two is counted with what follows: too few bytes are kept to count one twice.
		kept = copy(buffer, buffer[max(0, n-len(centralHeader)+1):n])
	}
}

// officeType tells which of the three an archive is, by the folder of its main part.
func officeType(content io.ReaderAt, size int64) (fileType, bool) {
	if isOverfull(content, size) {
		return fileType{}, false
	}
	archive, err := zip.NewReader(content, size)
	if err != nil || !slices.ContainsFunc(archive.File, func(f *zip.File) bool { return f.Name == "[Content_Types].xml" }) {
		return fileType{}, false
	}
	for _, file := range archive.File {
		for folder, kind := range map[string]fileType{"word/": docxType, "xl/": xlsxType, "ppt/": pptxType} {
			if strings.HasPrefix(file.Name, folder) {
				return kind, true
			}
		}
	}
	return fileType{}, false
}

// isWordDocument tells the document of Word 97 among the compound files, which are also those of Excel, of a
// message and of an installer: by the class of its root, the first entry of the directory (MS-CFB 2.6).
func isWordDocument(content io.ReaderAt, head []byte) bool {
	if len(head) < 512 || !bytes.HasPrefix(head, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")) {
		return false
	}
	shift := binary.LittleEndian.Uint16(head[30:])
	if shift != 9 && shift != 12 {
		return false
	}
	directory := (int64(binary.LittleEndian.Uint32(head[48:])) + 1) << shift
	class := make([]byte, 16)
	if _, err := content.ReadAt(class, directory+80); err != nil {
		return false
	}
	// Word.Document.8 and Word.Document.6.
	return (class[0] == 0x06 || class[0] == 0x00) && string(class[1:]) == "\x09\x02\x00\x00\x00\x00\x00\xc0\x00\x00\x00\x00\x00\x00\x46"
}
