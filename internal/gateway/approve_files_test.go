package gateway

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
)

// What stands at a file's place leaves the card, with the object or the list that only held it; every
// other value stays as the call wrote it, in its order.
func TestTheCardLosesThePathsAlone(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		raw    string
		places [][]any
		want   string
	}{
		"at the top":              {`{"b":1,"file":"/w/a","a":2}`, [][]any{{"file"}}, `{"b":1,"a":2}`},
		"alone":                   {`{"file":"/w/a"}`, [][]any{{"file"}}, ""},
		"in a list of objects":    {`{"z":"x","at":[{"name":"n","c":"/w/a"},{"c":"/w/b","name":"m"}]}`, [][]any{{"at", 0, "c"}, {"at", 1, "c"}}, `{"z":"x","at":[{"name":"n"},{"name":"m"}]}`},
		"one of the list":         {`{"at":["/w/a",null,"/w/b"]}`, [][]any{{"at", 0}, {"at", 2}}, `{"at":[null]}`},
		"all of the list":         {`{ "at" : [ {"c":"/w/a"} , {"c":"/w/b"} ] , "s" : "x" }`, [][]any{{"at", 0, "c"}, {"at", 1, "c"}}, `{"s":"x"}`},
		"a key that looks nested": {`{"a.c":"hidden?","a":{"c":"/w/a"},"[0]":"<&>"}`, [][]any{{"a", "c"}}, `{"a.c":"hidden?","[0]":"<&>"}`},
		"no file":                 {`{"a":1}`, nil, `{"a":1}`},
	} {
		var places []filePlace
		for _, steps := range c.places {
			places = append(places, filePlace{steps: steps})
		}
		got, kept, err := withoutFiles(json.RawMessage(c.raw), places, nil)
		if err != nil || kept != (c.want != "") || kept && string(got) != c.want {
			t.Errorf("%s: %s, kept %v, %v; want %s", name, got, kept, err, c.want)
		}
	}
	if _, _, err := withoutFiles(json.RawMessage(`{"a":`), []filePlace{{steps: []any{"a"}}}, nil); err == nil {
		t.Error("arguments that are not JSON were read")
	}
}

func TestReviewWithFilesShowsThemAndNoPath(t *testing.T) {
	t.Parallel()
	const schema = `{"type":"object","properties":{"to":{"type":"string"},"pin":{"type":"string","writeOnly":true},"photo":{"type":"string"}}}`
	files := tools.CallFiles{
		Files: []approvaltext.CardFile{approvaltext.NewCardFile("photo", "prova.png", []byte("x"))}, Places: [][]any{{"photo"}}, Binding: "b",
	}
	for raw, want := range map[string]string{
		`{"photo":"/workspace/prova.png","to":"a@example.net","pin":"s3cret"}`: "to: a@example.net\npin: ••••",
		`{"photo":"/workspace/prova.png"}`:                                     "",
	} {
		r, err := reviewCard(t, mailSpec(schema), raw).WithFiles(mailSpec(schema), json.RawMessage(raw), files)
		if err != nil {
			t.Fatal(err)
		}
		assertShown(t, r, want, "s3cret")
		italian, _ := approvaltext.RenderItalian(r.Presentation, "fallback")
		for surface, text := range map[string]string{"question": r.Question, "telegram": italian, "card": r.Presentation.Params["files"]} {
			if !strings.Contains(text, "prova.png") || strings.Contains(text, "/workspace") {
				t.Errorf("the %s = %q, want the file by its name alone", surface, text)
			}
		}
	}

	// The cut of a long text is counted again, once its card has lost the path.
	long := `{"photo":"/workspace/` + strings.Repeat("p", 2_000) + `","to":"` + strings.Repeat("t", approvaltext.MaxGatewayArgsBytes-100) + `"}`
	before := reviewCard(t, mailSpec(schema), long)
	after, err := before.WithFiles(mailSpec(schema), json.RawMessage(long), files)
	if _, cut := after.Presentation.Params["omitted"]; err != nil || cut || before.Presentation.Params["omitted"] == "" {
		t.Errorf("cut before %q, after %v (%v); want the text whole once the path is gone", before.Presentation.Params["omitted"], cut, err)
	}

	plain := reviewCard(t, mailSpec(schema), `{"to":"a"}`)
	if same, err := plain.WithFiles(mailSpec(schema), json.RawMessage(`{"to":"a"}`), tools.CallFiles{}); err != nil || same.Question != plain.Question {
		t.Errorf("a call with no file: %+v, %v", same, err)
	}
}

// pngStart is how a PNG begins, enough to tell one.
var pngStart = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

// messageSpec is a mail whose server declares what of it may be corrected.
func messageSpec() tools.Spec {
	return tools.Spec{
		Name: "mail__send_message", Mutating: true, Destructive: true, Parameters: json.RawMessage(`{"type":"object"}`),
		DeclaresMessage: true, RecipientFields: []string{"to", "cc"}, MessageFields: []string{"subject", "body", "caption"},
	}
}

// A file's line says its name, so a text beside the file that repeats it, or that says its kind, is not
// said again. Where one of an argument's files is called something else, its items stay whole and in
// order, or the card would not say which one that is. A message's own text is never left out.
func TestTheCardSaysEachFileOnce(t *testing.T) {
	t.Parallel()
	photo := approvaltext.NewCardFile("attachments", "prova.png", pngStart)
	page := approvaltext.NewCardFile("attachments", "nota.txt", []byte("ciao"))
	one, two := []approvaltext.CardFile{photo}, []approvaltext.CardFile{photo, page}
	first, both := [][]any{{"attachments", 0, "c"}}, [][]any{{"attachments", 0, "c"}, {"attachments", 1, "c"}}
	for name, c := range map[string]struct {
		attachments string
		files       []approvaltext.CardFile
		places      [][]any
		want        string
	}{
		"its name and its kind":        {`[{"filename":"prova.png","content_type":"image/png","c":"/w/prova.png"}]`, one, first, ""},
		"another name":                 {`[{"filename":"cantiere.png","content_type":"image/png","c":"/w/prova.png"}]`, one, first, "\nattachments: filename: cantiere.png\n  content_type: image/png"},
		"another kind":                 {`[{"filename":"prova.png","content_type":"text/html","c":"/w/prova.png"}]`, one, first, "\nattachments: filename: prova.png\n  content_type: text/html"},
		"the name of the other file":   {`[{"filename":"nota.txt","c":"/w/prova.png"},{"filename":"nota.txt","c":"/w/nota.txt"}]`, two, both, "\nattachments: 1. filename: nota.txt\n  2. filename: nota.txt"},
		"the first of two renamed":     {`[{"filename":"Offerta.png","c":"/w/prova.png"},{"filename":"nota.txt","c":"/w/nota.txt"}]`, two, both, "\nattachments: 1. filename: Offerta.png\n  2. filename: nota.txt"},
		"both repeated":                {`[{"filename":"prova.png","c":"/w/prova.png"},{"filename":"nota.txt","c":"/w/nota.txt"}]`, two, both, ""},
		"two names under one key":      {`[{"filename":"contratto.pdf","filename":"prova.png","c":"/w/prova.png"}]`, one, first, "\nattachments: filename: contratto.pdf\n  filename: prova.png"},
		"no text":                      {`[{"filename":["prova.png"],"c":"/w/prova.png"}]`, one, first, "\nattachments: filename: [\"prova.png\"]"},
		"in an object of its own":      {`[{"about":{"filename":"prova.png"},"c":"/w/prova.png"}]`, one, first, "\nattachments: about: {\"filename\":\"prova.png\"}"},
		"in a list with the file":      {`["/w/prova.png","prova.png"]`, one, [][]any{{"attachments", 0}}, "\nattachments: prova.png"},
		"the second under the first's": {`[{"c":"/w/prova.png","d":"/w/nota.txt","d_name":"prova.png"}]`, two, [][]any{{"attachments", 0, "c"}, {"attachments", 0, "d"}}, "\nattachments: d_name: prova.png"},
		"two files, names exchanged":   {`[{"c":"/w/prova.png","c_name":"nota.txt","d":"/w/nota.txt","d_name":"prova.png"}]`, two, [][]any{{"attachments", 0, "c"}, {"attachments", 0, "d"}}, "\nattachments: c_name: nota.txt\n  d_name: prova.png"},
	} {
		raw := `{"to":"a@example.net","attachments":` + c.attachments + `}`
		r, err := reviewCard(t, messageSpec(), raw).WithFiles(messageSpec(), json.RawMessage(raw), tools.CallFiles{Files: c.files, Places: c.places})
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Presentation.Params["args"]; got != "to: a@example.net"+c.want {
			t.Errorf("%s: the values are %q, want %q after the recipient", name, got, c.want)
		}
	}

	raw := `{"to":"a@example.net","filename":"prova.png","photo":"/w/prova.png","caption":"prova.png"}`
	r, err := reviewCard(t, messageSpec(), raw).WithFiles(messageSpec(), json.RawMessage(raw), tools.CallFiles{Files: one, Places: [][]any{{"photo"}}})
	if got := r.Presentation.Params["args"]; err != nil || got != "to: a@example.net\nfilename: prova.png\ncaption: prova.png" {
		t.Errorf("the values are %q (%v), want the name of a file in no list, and the caption", got, err)
	}
	if _, shown := approvaltext.WithGatewayArgs(r.Presentation, map[string]string{"caption": "prova.png"}, map[string]string{"caption": "Il cantiere"}); !shown {
		t.Error("the caption cannot be corrected on its card")
	}
}

// A message reads as a mail does, whatever order the model wrote it in, and its fields still pair with
// their values; the card of any other call keeps the call's order.
func TestTheCardOfAMessageReadsInTheOrderOfAMail(t *testing.T) {
	t.Parallel()
	const raw = `{"z":"1","photo":"/w/prova.png","body":"Ciao,\necco","original_subject":"Cantiere","from":"b@example.net","Subject":"?","bcc":"d@example.net","subject":"Foto","a":"2","cc":"c@example.net","to":"a@example.net"}`
	files := tools.CallFiles{Files: []approvaltext.CardFile{approvaltext.NewCardFile("photo", "prova.png", nil)}, Places: [][]any{{"photo"}}}
	const ordered = `from: b@example.net
to: a@example.net
cc: c@example.net
bcc: d@example.net
subject: Foto
original_subject: Cantiere
body: Ciao,
  ecco
z: 1
`
	plain := reviewCard(t, messageSpec(), raw)
	if got := plain.Presentation.Params["args"]; got != ordered+"photo: /w/prova.png\nSubject: ?\na: 2" {
		t.Errorf("before its files are read the card is\n%s", got)
	}
	r, err := plain.WithFiles(messageSpec(), json.RawMessage(raw), files)
	if got := r.Presentation.Params["args"]; err != nil || got != ordered+"Subject: ?\na: 2" {
		t.Errorf("the card is (%v)\n%s", err, got)
	}
	edited, ok := approvaltext.WithGatewayArgs(r.Presentation, map[string]string{"body": "Ciao,\necco"}, map[string]string{"body": "Buongiorno"})
	if got := edited.Params["args"]; !ok || !strings.Contains(got, "subject: Foto\noriginal_subject: Cantiere\nbody: Buongiorno\nz: 1") {
		t.Errorf("corrected, the card is\n%s", got)
	}
	other := messageSpec()
	other.DeclaresMessage = false
	if got := reviewCard(t, other, raw).Presentation.Params["args"]; !strings.HasPrefix(got, "z: 1\nphoto: /w/prova.png\nbody: ") {
		t.Errorf("a call that is no message is\n%s\nwant its own order", got)
	}
}

// The model names the file, and a page it read can have chosen the name. So a value that may say who
// receives, who sends or what is sent is on the card, whatever the file beside it is called.
func TestAFilesNameHidesNoValue(t *testing.T) {
	t.Parallel()
	const address, number = "a@example.net", "393471234567"
	undeclared, mail := mailSpec(`{"type":"object"}`), messageSpec()
	phone, batch, event := messageSpec(), messageSpec(), messageSpec()
	phone.RecipientFields, batch.RecipientFields = []string{"phone"}, []string{"messages"}
	event.NamedBy = map[string]string{"event_id": "event"}
	const gowa = `{"type":"image","phone":"39347","device_id":"Lavoro","scheduled_at":"2027-01-03T09:00:00Z","recurrence":"daily","photo":"/workspace/x"}`
	const gowaShown = "type: image\nphone: 39347\ndevice_id: Lavoro\nscheduled_at: 2027-01-03T09:00:00Z\nrecurrence: daily"
	top, nested := []any{"photo"}, []any{"messages", 0, "content"}
	for name, c := range map[string]struct {
		spec           tools.Spec
		raw, file      string
		place          []any
		want, telegram string
	}{
		"a recipient nobody declares":    {undeclared, `{"to":"a@example.net","photo":"/workspace/a@example.net"}`, address, top, "to: a@example.net", "to: a@example.net"},
		"a declared one":                 {mail, `{"to":"a@example.net","photo":"/workspace/a@example.net"}`, address, top, "to: a@example.net", "A: a@example.net"},
		"beside the file":                {undeclared, `{"messages":[{"to":"a@example.net","content":"/workspace/a@example.net"}]}`, address, nested, "messages: to: a@example.net", "messages: to: a@example.net"},
		"beside it and declared":         {mail, `{"messages":[{"to":"Anna","content":"/workspace/Anna"}]}`, "Anna", nested, "messages: to: Anna", "messages: to: Anna"},
		"beside it under another name":   {mail, `{"messages":[{"recipient":"a@example.net","content":"/workspace/a@example.net"}]}`, address, nested, "messages: recipient: a@example.net", "messages: recipient: a@example.net"},
		"in the list declared as such":   {batch, `{"messages":[{"name":"Anna","content":"/workspace/Anna"}]}`, "Anna", nested, "messages: name: Anna", "messages: name: Anna"},
		"a number":                       {phone, `{"phone":"393471234567","photo":"/workspace/393471234567"}`, number, top, "phone: 393471234567", "phone: 393471234567"},
		"a number nobody declares":       {undeclared, `{"phone":"393471234567","photo":"/workspace/393471234567"}`, number, top, "phone: 393471234567", "phone: 393471234567"},
		"called as the file's kind":      {mail, `{"to":"image/png","photo":"/workspace/x"}`, "x", top, "to: image/png", "A: image/png"},
		"declared in other letters":      {phone, `{"Phone":"Anna","photo":"/workspace/Anna"}`, "Anna", top, "Phone: Anna", "Phone: Anna"},
		"declared, with an unseen mark":  {phone, `{"pho\u200bne":"Anna","photo":"/workspace/Anna"}`, "Anna", top, "phone: Anna", "phone: Anna"},
		"an unseen mark in the file":     {mail, `{"to":"a@example.net","photo":"/workspace/a@\u200bexample.net"}`, "a@\u200bexample.net", top, "to: a@example.net", "A: a@example.net"},
		"an unseen mark in the value":    {mail, `{"to":"a@\u200bexample.net","photo":"/workspace/a@example.net"}`, address, top, "to: a@example.net", "A: a@example.net"},
		"in capitals":                    {mail, `{"to":"A@Example.net","photo":"/workspace/a@example.net"}`, address, top, "to: A@Example.net", "A: A@Example.net"},
		"with a space":                   {mail, `{"to":"a@example.net ","photo":"/workspace/a@example.net"}`, address, top, "to: a@example.net ", "A: a@example.net "},
		"the sender":                     {mail, `{"to":"b@example.net","from":"a@example.net","photo":"/workspace/a@example.net"}`, address, top, "from: a@example.net\n" + "to: b@example.net", "Da: a@example.net\nA: b@example.net"},
		"a text of the message, renamed": {mail, `{"to":"b@example.net","Caption":"prova.png","photo":"/workspace/prova.png"}`, "prova.png", top, "to: b@example.net\nCaption: prova.png", "A: b@example.net\nCaption: prova.png"},
		"the name an id goes by":         {event, `{"to":"b@example.net","event_id":"42","event":"prova.png","photo":"/workspace/prova.png"}`, "prova.png", top, "to: b@example.net\nevent: prova.png", "A: b@example.net\nEvento: prova.png"},
		"how often it is sent":           {phone, gowa, "daily", top, gowaShown, gowaShown},
		"when it is sent":                {phone, gowa, "2027-01-03T09:00:00Z", top, gowaShown, gowaShown},
		"what it is sent as":             {phone, gowa, "image", top, gowaShown, gowaShown},
		"the number it is sent from":     {phone, gowa, "Lavoro", top, gowaShown, gowaShown},
		"in a plain object":              {phone, `{"phone":"39347","media":{"recurrence":"daily","content":"/workspace/daily"}}`, "daily", []any{"media", "content"}, "phone: 39347\nmedia: {\"recurrence\":\"daily\"}", "phone: 39347\nmedia: {\"recurrence\":\"daily\"}"},
		"in a list nobody declares":      {undeclared, `{"messages":[{"to":"Anna","content":"/workspace/Anna"}]}`, "Anna", nested, "messages: to: Anna", "messages: to: Anna"},
		"in a list, in other letters":    {mail, `{"messages":[{"T\u200bo":"Anna","content":"/workspace/Anna"}]}`, "Anna", nested, "messages: To: Anna", "messages: To: Anna"},
		"in a list, called as the kind":  {mail, `{"messages":[{"to":"image/png","content":"/workspace/x"}]}`, "x", nested, "messages: to: image/png", "messages: to: image/png"},
		"a text of a message in a list":  {mail, `{"messages":[{"caption":"prova.png","content":"/workspace/prova.png"}]}`, "prova.png", nested, "messages: caption: prova.png", "messages: caption: prova.png"},
		"a name for an id in a list":     {event, `{"messages":[{"event_id":"42","event":"prova.png","content":"/workspace/prova.png"}]}`, "prova.png", nested, "messages: event: prova.png", "messages: event: prova.png"},
		"an id with no name in a list":   {event, `{"messages":[{"event_id":"42","content":"/workspace/42"}]}`, "42", nested, "messages: event_id: 42", "messages: event_id: 42"},
		"a name with no id in a list":    {event, `{"messages":[{"event":"prova.png","content":"/workspace/prova.png"}]}`, "prova.png", nested, "messages: event: prova.png", "messages: event: prova.png"},
	} {
		files := tools.CallFiles{Files: []approvaltext.CardFile{approvaltext.NewCardFile("photo", c.file, pngStart)}, Places: [][]any{c.place}}
		r, err := reviewCard(t, c.spec, c.raw).WithFiles(c.spec, json.RawMessage(c.raw), files)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := r.Presentation.Params["args"]; got != c.want {
			t.Errorf("%s: the card's values are %q, want %q", name, got, c.want)
		}
		if !strings.Contains(r.Question, "\nargs: "+c.want+"\nfile: ") {
			t.Errorf("%s: the question is %q, want it to say %q", name, r.Question, c.want)
		}
		if italian, _ := approvaltext.RenderItalian(r.Presentation, "fallback"); !strings.Contains(italian, c.telegram+"\n") {
			t.Errorf("%s: on Telegram it is %q, want it to say %q", name, italian, c.telegram)
		}
	}
}

// Gofer takes its files in a list and the card says each once. GOWA takes one beside all its other
// arguments, where the card leaves nothing out but the path.
func TestTheCardOfARealSend(t *testing.T) {
	t.Parallel()
	gofer, gowa := messageSpec(), messageSpec()
	gofer.RecipientFields, gofer.MessageFields = []string{"to", "cc", "bcc"}, []string{"subject", "body", "html_body"}
	gowa.RecipientFields, gowa.MessageFields = []string{"phone"}, []string{"message", "caption"}
	for name, c := range map[string]struct {
		spec           tools.Spec
		raw            string
		place          []any
		want, telegram string
		said           int
	}{
		"Gofer": {
			gofer, `{"to":["a@example.net"],"subject":"Foto","attachments":[{"content_base64":"/workspace/prova.png","filename":"prova.png","content_type":"image/png"}]}`,
			[]any{"attachments", 0, "content_base64"}, "to: a@example.net\nsubject: Foto", "A: a@example.net\nOggetto: Foto\nAllegati: prova.png, 16 B", 1,
		},
		"GOWA": {
			gowa, `{"type":"image","phone":"393471234567","content_base64":"/workspace/prova.png","filename":"prova.png","mime_type":"image/png"}`,
			[]any{"content_base64"}, "type: image\nphone: 393471234567\nfilename: prova.png\nmime_type: image/png",
			"type: image\nphone: 393471234567\nfilename: prova.png\nmime_type: image/png\nAllegati: prova.png, 16 B", 2,
		},
	} {
		files := tools.CallFiles{Files: []approvaltext.CardFile{approvaltext.NewCardFile("attachments", "prova.png", pngStart)}, Places: [][]any{c.place}}
		r, err := reviewCard(t, c.spec, c.raw).WithFiles(c.spec, json.RawMessage(c.raw), files)
		if err != nil {
			t.Fatal(err)
		}
		italian, _ := approvaltext.RenderItalian(r.Presentation, "fallback")
		if got := r.Presentation.Params["args"]; got != c.want || !strings.HasSuffix(italian, c.telegram) || strings.Count(r.Question, "prova.png") != c.said {
			t.Errorf("%s: the values are %q, the question %q and Telegram %q; want %q and the file", name, got, r.Question, italian, c.want)
		}
	}
}

// A file may stand 16 levels down (the bridge's maxFilePlaceDepth). Two levels more must not cost the
// walk four times as much.
func TestTheCardWalksADeepCallOnce(t *testing.T) {
	walk := func(depth int) float64 {
		raw := json.RawMessage(strings.Repeat(`{"a":`, depth) + `{"c":"/w/a","filename":"another"}` + strings.Repeat("}", depth))
		place := filePlace{steps: append(slices.Repeat([]any{"a"}, depth), "c"), said: []string{"prova.png"}}
		return testing.AllocsPerRun(1, func() {
			if left, kept, err := withoutFiles(raw, []filePlace{place}, nil); err != nil || !kept || !strings.Contains(string(left), `{"filename":"another"}`) {
				t.Fatalf("%d levels: %s, kept %v, %v", depth, left, kept, err)
			}
		})
	}
	if twelve, fourteen := walk(12), walk(14); fourteen > 2*twelve {
		t.Errorf("12 levels take %.0f allocations and 14 take %.0f", twelve, fourteen)
	}
}
