package approvaltext

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"
	"unicode/utf8"
)

func cardWith(t *testing.T, params map[string]string, files ...CardFile) Presentation {
	t.Helper()
	p := Presentation{Key: GatewayKey, Params: map[string]string{"tool": "mail__send_message", "risk": "destructive", "args": "to: a@example.com"}, Message: true}
	maps.Copy(p.Params, params)
	p, err := WithFiles(p, files)
	if err != nil || !Valid(p) {
		t.Fatalf("WithFiles = %v, %v", p, err)
	}
	return p
}

// What a file is called on a card is one visible line, and what it is comes from its content.
func TestACardFileReadsAsWhatItIs(t *testing.T) {
	png := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	long := strings.Repeat("lunghissimo ", 20) + "finale.pdf"
	for name, c := range map[string]struct{ file, content, name, mime string }{
		"a picture":            {"prova.png", png, "prova.png", "image/png"},
		"a page with its name": {"prova.png", "<!DOCTYPE html><html></html>", "prova.png", "text/html"},
		"a drawing":            {"prova.png", `<svg xmlns="http://www.w3.org/2000/svg"></svg>`, "prova.png", "image/svg+xml"},
		"a document":           {"a.pdf", "%PDF-1.7", "a.pdf", "application/pdf"},
		"nothing in it":        {"vuoto", "", "vuoto", "text/plain"},
		"bytes of no kind":     {"x.bin", "\x00\x01\x02", "x.bin", "application/octet-stream"},
		"two lines":            {"a\nb: c\r\n.png", png, "a b: c .png", "image/png"},
		"written backwards":    {"foto\u202egnp.exe", png, "fotognp.exe", "image/png"},
		"a name nobody sees":   {"\u200b\u2063", png, "file", "image/png"},
		"a name of no text":    {"a\xffb", png, "a\ufffdb", "image/png"},
		"a long name":          {long, png, long[:96] + "…" + long[len(long)-24:], "image/png"},
	} {
		f := NewCardFile("attachments", c.file, []byte(c.content))
		if f.Name != c.name || f.MIME != c.mime || f.Size != int64(len(c.content)) || len(f.SHA256) != 64 {
			t.Errorf("%s: %+v, want %q and %s", name, f, c.name, c.mime)
		}
		cardWith(t, nil, f)
	}
	if f := NewCardFile("x", strings.Repeat("🙂", 100), nil); !utf8.ValidString(f.Name) || len(f.Name) > 130 {
		t.Errorf("a cut name is %q", f.Name)
	}
}

func TestACardListsNoMoreThanItCanShow(t *testing.T) {
	plain := Presentation{Key: GatewayKey, Params: map[string]string{"tool": "t", "risk": "r", "args": ""}}
	heavy := NewCardFile(strings.Repeat(`\`, 64), strings.Repeat(`\`, 300), nil)
	many := func(n int, f CardFile) []CardFile {
		files := make([]CardFile, n)
		for i := range files {
			files[i] = f
		}
		return files
	}
	if p, err := WithFiles(plain, many(20, NewCardFile("attachments", strings.Repeat("è", 200), nil))); err != nil || len(Files(p)) != 20 {
		t.Errorf("twenty files: %v", err)
	}
	for name, files := range map[string][]CardFile{"21 files": many(21, NewCardFile("a", "b", nil)), "over 8 KB": many(20, heavy)} {
		if _, err := WithFiles(plain, files); err == nil || !strings.Contains(err.Error(), "under shorter names") {
			t.Errorf("%s: %v, want it refused", name, err)
		}
	}
	if len(plain.Params) != 3 {
		t.Errorf("the card given was changed: %v", plain.Params)
	}
}

// A list a surface could not show makes the card the question, never a card that hides a file.
func TestACardWithABrokenListIsNotValid(t *testing.T) {
	good := NewCardFile("a", "b.png", nil)
	entry := func(change func(*CardFile)) string {
		f := good
		change(&f)
		raw, _ := json.Marshal([]CardFile{f})
		return string(raw)
	}
	for _, list := range []string{
		"", "null", "[]", "{}", `["a.png"]`, "[" + entry(func(*CardFile) {}),
		entry(func(f *CardFile) { f.Name = "" }), entry(func(f *CardFile) { f.Name = "a\nb" }), entry(func(f *CardFile) { f.MIME = "" }),
		entry(func(f *CardFile) { f.SHA256 = "x" }), entry(func(f *CardFile) { f.Size = -1 }),
	} {
		p := cardWith(t, nil, good)
		p.Params["files"] = list
		if Valid(p) {
			t.Errorf("a card that lists %q is valid", list)
		}
	}
	shell := Presentation{Key: ShellKey, Params: map[string]string{"cwd": "/", "command": "ls", "digest": "d", "files": entry(func(*CardFile) {})}}
	if Valid(shell) {
		t.Error("a shell card lists files")
	}
}

func TestTelegramNamesTheFiles(t *testing.T) {
	photo, page := NewCardFile("attachments", "prova.png", make([]byte, 3_250_000)), NewCardFile("attachments", "nota.txt", []byte("ciao"))
	const head = "Messaggio da inviare (mail)\nA: a@example.com\n"
	kind := map[string]string{"kind": "new"}
	front, back := NewCardFile("front", "a.png", make([]byte, 2048)), NewCardFile("cover: x", "b.png", nil)
	for name, c := range map[string]struct {
		card Presentation
		want string
	}{
		"one":                  {cardWith(t, kind, photo), head + "Allegati: prova.png, 3,1 MB"},
		"in no known place":    {cardWith(t, kind, front), head + "File: a.png, 2,0 KB"},
		"two":                  {cardWith(t, kind, photo, page), head + "Allegati: prova.png, 3,1 MB\n  nota.txt, 4 B"},
		"in two places":        {cardWith(t, kind, front, back, photo), head + "File (front): a.png, 2,0 KB\nFile (cover:x): b.png, 0 B\nAllegati: prova.png, 3,1 MB"},
		"with nothing else":    {cardWith(t, map[string]string{"kind": "new", "args": ""}, photo), "Messaggio da inviare (mail)\nAllegati: prova.png, 3,1 MB"},
		"before what was cut":  {cardWith(t, map[string]string{"kind": "new", "omitted": "3"}, photo), head + "Allegati: prova.png, 3,1 MB\n… 3 caratteri oltre il limite della scheda."},
		"of a call of no mail": {notAMessage(cardWith(t, nil, photo)), "Approva mail__send_message (rischio=destructive)?\nQuesta azione mutante resta BLOCCATA finché non accetti.\nargomenti: to: a@example.com\nAllegati: prova.png, 3,1 MB"},
		"and alone in it":      {notAMessage(cardWith(t, map[string]string{"args": ""}, photo)), "Approva mail__send_message (rischio=destructive)?\nQuesta azione mutante resta BLOCCATA finché non accetti.\nAllegati: prova.png, 3,1 MB"},
	} {
		if got, whole := RenderItalian(c.card, "fallback"); got != c.want || !whole {
			t.Errorf("%s: whole %v\n%s\nwant\n%s", name, whole, got, c.want)
		}
	}
}

func notAMessage(p Presentation) Presentation {
	p.Message = false
	return p
}

// A card Telegram cannot show whole offers no approval there, and is never over one message.
func TestTelegramSendsACardOfManyFilesToTheCockpit(t *testing.T) {
	files := make([]CardFile, 20)
	for i := range files {
		files[i] = NewCardFile(fmt.Sprintf("argomento %02d %s", i, strings.Repeat("x", 60)), strings.Repeat("n", 300)+".png", nil)
	}
	for name, c := range map[string]struct {
		body  string
		whole bool
	}{"names alone": {"", true}, "and a text": {"body: " + strings.Repeat("a", 100), false}, "and a long one": {"body: " + strings.Repeat("a", 9_000), false}} {
		got, whole := RenderItalian(cardWith(t, map[string]string{"args": c.body}, files...), "fallback")
		if whole != c.whole || utf16Len(got) > telegramMessageCap || strings.Contains(got, "nel cockpit") == whole || !strings.Contains(got, "File (argomento 19") {
			t.Errorf("%s: whole %v, %d units: %s", name, whole, utf16Len(got), got)
		}
	}
}

// A text the person corrects rewrites the card around its files.
func TestACorrectedCardKeepsItsFiles(t *testing.T) {
	card := cardWith(t, map[string]string{"args": "to: a@example.com\nsubject: Foto"}, NewCardFile("attachments", "prova.png", []byte("x")))
	edited, ok := WithGatewayArgs(card, map[string]string{"subject": "Foto"}, map[string]string{"subject": "Mare"})
	if !ok || edited.Params["files"] != card.Params["files"] || edited.Params["args"] != "to: a@example.com\nsubject: Mare" {
		t.Errorf("the card became %v, %v", edited.Params, ok)
	}
}

func TestFilesFromContextReadsTheStoredCard(t *testing.T) {
	card := cardWith(t, nil, NewCardFile("attachments", `a "b" <c> & d.png`, []byte("x")))
	raw, err := ToolApprovalContext("mail__send_message", card)
	if err != nil {
		t.Fatal(err)
	}
	if files := FilesFromContext(raw); len(files) != 1 || files[0] != Files(card)[0] || files[0].Name != `a "b" <c> & d.png` {
		t.Errorf("files = %+v", files)
	}
	for _, other := range []string{"", "{}", `{"type":"x","approval_presentation":{"key":"approval.gateway.mutation"}}`} {
		if files := FilesFromContext(json.RawMessage(other)); files != nil {
			t.Errorf("%s: %+v, want none", other, files)
		}
	}
}

// The page rounds a half up (Intl.NumberFormat), and the two must not say two sizes.
func TestASizeRoundsAsThePageDoes(t *testing.T) {
	t.Parallel()
	for size, want := range map[int64]string{
		0: "0 B", 1023: "1023 B", 1024: "1.0 KB", 1280: "1.3 KB", 1<<20 - 1: "1024.0 KB", 1 << 20: "1.0 MB", 1310720: "1.3 MB", 25 << 20: "25.0 MB",
	} {
		if got := sizeInWords(size); got != want {
			t.Errorf("%d bytes read %q, want %q", size, got, want)
		}
	}
}
