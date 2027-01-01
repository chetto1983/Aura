package approvaltext

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gabriel-vasile/mimetype"

	"github.com/chetto1983/aura/internal/utf8cut"
)

// filesParam is the gateway card's list of the files its call sends, as JSON.
const filesParam = "files"

const (
	maxCardFiles       = 20
	maxFilesParamBytes = 8 << 10
	maxFileNameBytes   = 120
	// fileNameEndBytes is what a cut name keeps of its end, where the extension is.
	fileNameEndBytes = 24
	maxFileArgBytes  = 64
)

// CardFile is a file a waiting call sends, as its card shows it: Arg is the argument it stands in,
// MIME what its content is, whatever its name says, and SHA256 ties the card to those very bytes.
type CardFile struct {
	Arg    string `json:"arg"`
	Name   string `json:"name"`
	MIME   string `json:"mime"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// NewCardFile describes the file called name whose content is data.
func NewCardFile(arg, name string, data []byte) CardFile {
	mime, _, _ := strings.Cut(mimetype.Detect(data).String(), ";")
	return CardFile{
		Arg: utf8cut.Ellipsize(utf8cut.OneLine(arg), maxFileArgBytes), Name: shownFileName(name),
		MIME: mime, SHA256: FileDigest(data), Size: int64(len(data)),
	}
}

// FileDigest is the SHA256 of a CardFile.
func FileDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// shownFileName is a file's name as one visible line. A long one is cut in the middle, so that its
// extension still shows.
func shownFileName(name string) string {
	name = utf8cut.OneLine(name)
	if name == "" {
		return "file"
	}
	if len(name) <= maxFileNameBytes {
		return name
	}
	end := len(name) - fileNameEndBytes
	for !utf8.RuneStart(name[end]) {
		end++
	}
	return utf8cut.Prefix(name, maxFileNameBytes-fileNameEndBytes) + "…" + name[end:]
}

var errFilesTooLong = errors.New("the card cannot show this many files, or names this long: send them in more than one call, or under shorter names")

// WithFiles is the gateway's card p with the files its call sends.
func WithFiles(p Presentation, files []CardFile) (Presentation, error) {
	var list bytes.Buffer
	enc := json.NewEncoder(&list)
	enc.SetEscapeHTML(false) // a name of & and < would take six times its room
	if err := enc.Encode(files); err != nil {
		return p, fmt.Errorf("write the card's files: %w", err)
	}
	p.Params = maps.Clone(p.Params)
	p.Params[filesParam] = strings.TrimSuffix(list.String(), "\n")
	if len(p.Params[filesParam]) > maxFilesParamBytes || !validFiles(p) {
		return p, errFilesTooLong
	}
	return p, nil
}

// Files are the files a card lists, nil for a card with none.
func Files(p Presentation) []CardFile {
	var files []CardFile
	if json.Unmarshal([]byte(p.Params[filesParam]), &files) != nil {
		return nil
	}
	return files
}

// FilesFromContext are the files of the card a tool_approval context stores.
func FilesFromContext(raw json.RawMessage) []CardFile {
	p, ok := FromContext(raw)
	if !ok {
		return nil
	}
	return Files(p)
}

// validFiles reports a card that lists no files, or a list every surface can show.
func validFiles(p Presentation) bool {
	if _, listed := p.Params[filesParam]; !listed {
		return true
	}
	files := Files(p)
	return len(files) > 0 && len(files) <= maxCardFiles && !slices.ContainsFunc(files, func(f CardFile) bool {
		digest, err := hex.DecodeString(f.SHA256)
		return err != nil || len(digest) != sha256.Size || f.Size < 0 || f.MIME == "" || f.Name == "" || f.Name != utf8cut.OneLine(f.Name)
	})
}

// String is the file in a line of text: "prova.png, 3.1 MB".
func (f CardFile) String() string { return f.Name + ", " + sizeInWords(f.Size) }

// sizeInWords counts and rounds as the cockpit does (web/src/chat/artifacts/artifactMeta.ts, formatSize).
func sizeInWords(size int64) string {
	const kb, mb = 1 << 10, 1 << 20
	tenths := func(unit int64) string {
		n := (size*10 + unit/2) / unit
		return fmt.Sprintf("%d.%d", n/10, n%10)
	}
	switch {
	case size < kb:
		return strconv.FormatInt(size, 10) + " B"
	case size < mb:
		return tenths(kb) + " KB"
	}
	return tenths(mb) + " MB"
}

// italianFiles are the card's files as arguments of its Italian text, a file to a line, under the word
// for the argument they stand in and "File" when there is none. Which file goes where is part of what is
// approved, so among several arguments one with no word is named beside it.
func italianFiles(p Presentation) []GatewayArg {
	var args []GatewayArg
	last := ""
	for i, f := range Files(p) {
		line := f.Name + ", " + strings.Replace(sizeInWords(f.Size), ".", ",", 1)
		if i > 0 && f.Arg == last {
			args[len(args)-1].Value += "\n" + line
			continue
		}
		last = f.Arg
		args = append(args, GatewayArg{Name: f.Arg, Value: line})
	}
	for i, a := range args {
		word, known := messageFields[a.Name]
		switch {
		case known:
		case len(args) == 1:
			word = "File"
		default:
			word = "File (" + strings.ReplaceAll(a.Name, ": ", ":") + ")" // a name ends at its first ": " (parseGatewayArgs)
		}
		args[i].Name = word
	}
	return args
}
