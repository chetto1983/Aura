//go:build crm_oracle

package oracle

import (
	"strconv"
	"strings"
)

const (
	// atHome is how the texts of Relaticle name its files, and atTheCockpit how the page sends them back: the
	// address of a file is changed by Aura on its way there (internal/agui/crm_media_api.go) and is not
	// changed back.
	atHome       = "http://127.0.0.1:8089/media/"
	atTheCockpit = "https://aura.example/api/crm/media/"
	// signed is the query of a link as it was last answered.
	signed       = "?expires=<expires>&signature=<signature>"
	signedInHTML = "?expires=<expires>&amp;signature=<signature>"
	nobodysFile  = "00000000-0000-4000-8000-000000000000"
)

// extensions are the names Relaticle takes, with the file that each really is.
var extensions = [][2]string{
	{"pdf", "pdf"}, {"doc", "doc"}, {"docx", "docx"}, {"xlsx", "xlsx"}, {"pptx", "pptx"},
	{"jpg", "jpeg"}, {"jpeg", "jpeg"}, {"png", "png"}, {"gif", "gif"}, {"webp", "webp"},
}

// upload sends a file in base64, and announce, send and finish are the three steps of the cockpit's.
func (s *scenarios) upload(want outcome, by person, name any, file string) {
	s.add(want, by, nil, "upload-file", m{"filename": name, "base64": "<base64 of " + file + ">"})
}

func (s *scenarios) announce(by person, name string) {
	s.ok(by, nil, "create-upload-url", m{"filename": name})
}

func (s *scenarios) send(want outcome, by person, upload int, query, file string) {
	s.add(want, by, map[string]string{"Content-Type": "application/octet-stream"},
		"PUT /mcp/uploads/<upload "+strconv.Itoa(upload)+">"+query, m{"body": "<file " + file + ">"})
}

func (s *scenarios) finish(want outcome, by person, upload int, name string) {
	s.add(want, by, nil, "upload-file", m{"upload_id": "<upload " + strconv.Itoa(upload) + ">", "filename": name})
}

// open reads a file on its link.
func (s *scenarios) open(want outcome, file int, query string) {
	s.add(want, bruno, nil, "GET /media/"+uuid(file)+query, m{})
}

func uuid(file int) string { return "<uuid " + strconv.Itoa(file) + ">" }

// note adds a note with that text, rewrite gives another text to the one with that id.
func (s *scenarios) note(want outcome, by person, text string) {
	s.add(want, by, nil, "create-note-tool", withValue("note", "body", text))
}

func (s *scenarios) rewrite(want outcome, by person, id, text string) {
	s.add(want, by, nil, "update-note-tool", m{"id": id, "custom_fields": m{"body": text}})
}

func (s *scenarios) files() {
	s.filesSent()
	s.filesRefused()
	s.filesInNotes()
	s.filesElsewhere()
}

func (s *scenarios) filesSent() {
	s.begin("files-each-type")
	for i, one := range extensions {
		s.upload(some, askers[i%len(askers)], "Prova."+one[0], one[1])
		s.open(some, i+1, signed)
	}

	s.begin("files-in-three-steps")
	for i, one := range extensions {
		by := askers[i%len(askers)]
		s.announce(by, "Offerta n. "+strconv.Itoa(i)+"."+one[0])
		s.send(some, by, i+1, signed, one[1])
		s.finish(some, by, i+1, "Offerta n. "+strconv.Itoa(i)+"."+one[0])
	}
	s.open(some, 1, signed)

	// The type is the content's: a photo renamed is still that photo.
	s.begin("files-named-otherwise")
	for i, one := range [][2]string{
		{"p.jpg", "png"}, {"p.png", "jpeg"}, {"p.pdf", "png"}, {"p.png", "pdf"}, {"p.xlsx", "docx"}, {"p.doc", "docx"},
		{"p.docx", "doc"}, {"p.gif", "gif then a page"}, {"p.pdf", "pdf after blanks"},
	} {
		s.upload(some, anna, one[0], one[1])
		s.open(some, i+1, signed)
	}

	s.begin("files-names")
	for i, name := range []string{
		"../../etc/x.pdf", "a/b.pdf", `a\b.pdf`, `a"b.pdf`, "a\nb.pdf", "a\tb\x00c.pdf", "😀 è.pdf", "Offerta (1) [bozza].pdf", " a .pdf", "a.PDF",
		".pdf", "a;b=c.pdf", "D'Amico & figli <b>.pdf", "a%20b.pdf", "a*b_c`d.pdf", "a](x) b.pdf", "Città d’Àgorà.pdf", "x.exe.pdf",
		strings.Repeat("x", 251) + ".pdf", strings.Repeat("è", 251) + ".pdf",
	} {
		s.upload(some, carla, name, "pdf")
		s.open(some, i+1, signed)
	}
	s.upload(some, carla, "foto è.png", "png")
	s.open(some, 21, signed)

	s.begin("files-names-in-three-steps")
	for i, name := range []string{"Senza Nome È.PDF", "../a b.pdf", "a\"b;c\n.pdf", "😀.pdf"} {
		s.announce(carla, name)
		s.send(some, carla, i+1, signed, "pdf")
		// Without its name again.
		s.ok(carla, nil, "upload-file", m{"upload_id": "<upload " + strconv.Itoa(i+1) + ">"})
	}

	s.begin("files-of-the-largest-size")
	s.announce(anna, "grande.pdf")
	s.send(some, anna, 1, signed, "largest")
	s.finish(some, anna, 1, "grande.pdf")
	s.upload(some, anna, "grande.pdf", "largest")
	s.open(some, 1, signed)

	s.begin("files-with-an-argument-nobody-declared")
	s.ok(anna, nil, "create-upload-url", m{"filename": "a.pdf", "folder": "x"})
	s.ok(anna, nil, "upload-file", m{"filename": "a.pdf", "base64": "<base64 of pdf>", "folder": "x"})

	s.begin("files-base64-written-otherwise")
	s.ok(anna, nil, "upload-file", m{"filename": "a.pdf", "base64": "<base64 of pdf>\n"})
	s.refuse(anna, nil, "upload-file", m{"filename": "a.pdf", "base64": "data:application/pdf;base64,<base64 of pdf>"})
	s.refuse(anna, nil, "upload-file", m{"filename": "a.pdf", "base64": "%%%"})
}

func (s *scenarios) filesRefused() {
	s.begin("files-names-refused")
	for _, name := range []any{"a.exe", "a", "", "a.pdf.exe", "a.svg", "a.html", "a.txt", "a.pdf.", strings.Repeat("x", 252) + ".pdf", 7, nil} {
		s.refuse(anna, nil, "create-upload-url", m{"filename": name})
	}
	s.refuse(anna, nil, "create-upload-url", m{})
	for _, name := range []any{"", strings.Repeat("x", 252) + ".pdf", 7, nil} {
		s.upload(refused, anna, name, "pdf")
	}

	// Relaticle looks at the end of a name only when an upload is announced.
	s.begin("files-names-of-another-type")
	for _, name := range []string{"a.exe", "a", "a.pdf.exe", "a.svg", "a.html", "a.pdf."} {
		s.upload(some, anna, name, "pdf")
	}

	s.begin("files-content-refused")
	for _, one := range [][2]string{
		{"p.png", "page"}, {"p.pdf", "page"}, {"p.pdf", "text"}, {"p.docx", "zip"}, {"p.doc", "ole"}, {"p.png", "png in its first bytes"},
		{"p.png", "drawing"}, {"p.jpg", "empty"},
	} {
		s.upload(refused, anna, one[0], one[1])
	}
	s.announce(anna, "p.png")
	s.send(some, anna, 1, signed, "page")
	s.finish(refused, anna, 1, "p.png")
	s.announce(anna, "vuoto.pdf")
	s.send(refused, anna, 2, signed, "empty")
	s.finish(refused, anna, 2, "vuoto.pdf")

	s.begin("files-too-large")
	s.announce(anna, "grande.pdf")
	s.send(refused, anna, 1, signed, "too large")
	s.finish(refused, anna, 1, "grande.pdf")
	s.upload(refused, anna, "grande.pdf", "too large")

	s.begin("files-asked-wrongly")
	s.refuse(anna, nil, "upload-file", m{})
	s.refuse(anna, nil, "upload-file", m{"filename": "a.pdf"})
	s.refuse(anna, nil, "upload-file", m{"base64": "<base64 of pdf>"})
	s.refuse(anna, nil, "upload-file", m{"filename": "a.pdf", "base64": 7})
	s.refuse(anna, nil, "upload-file", m{"filename": "a.pdf", "upload_id": 7})
	s.refuse(anna, nil, "upload-file", m{"filename": "a.pdf", "upload_id": "inventato"})
	s.refuse(anna, nil, "upload-file", m{"filename": "a.pdf", "base64": "<base64 of pdf>", "upload_id": "inventato"})

	s.begin("files-upload-links")
	s.announce(anna, "a.pdf")
	s.send(refused, anna, 1, "", "pdf")
	s.send(refused, anna, 1, "?expires=<expires>&signature=<another signature>", "pdf")
	s.send(refused, anna, 1, "?expires=9999999999&signature=<signature>", "pdf")
	s.send(refused, anna, 1, signed+"&a=1", "pdf")
	s.finish(refused, anna, 1, "a.pdf")

	// The link is used again, before the file is claimed and after it.
	s.begin("files-uploaded-twice")
	s.announce(anna, "a.pdf")
	s.send(some, anna, 1, signed, "pdf")
	s.send(some, anna, 1, signed, "pdf after blanks")
	s.finish(some, anna, 1, "a.pdf")
	s.finish(refused, anna, 1, "a.pdf")
	s.send(some, anna, 1, signed, "png")
	s.finish(some, anna, 1, "a.pdf")

	s.begin("files-finished-by-another-person")
	s.announce(anna, "a.pdf")
	s.send(some, anna, 1, signed, "pdf")
	s.finish(some, bruno, 1, "a.pdf")

	s.begin("files-finished-under-another-name")
	s.announce(anna, "a.pdf")
	s.send(some, anna, 1, signed, "pdf")
	s.finish(some, anna, 1, "programma.exe")

	s.begin("files-read-links")
	s.upload(some, anna, "a.pdf", "pdf")
	s.upload(some, anna, "b.pdf", "pdf")
	for _, query := range []string{
		"", "?signature=<signature>", "?expires=<expires>", "?expires=<expires>&signature=<another signature>", "?expires=9999999999&signature=<signature>",
		signed + "&a=1", signed + "&expires=<expires>", "?expires=0<expires>&signature=<signature>", "?expires=<expires>&signature[]=<signature>",
	} {
		s.open(refused, 1, query)
	}
	s.open(some, 1, signed+"&signature=<signature>")
	s.open(some, 1, "?signature=<signature>&expires=<expires>")
	s.refuse(anna, nil, "GET /media/"+nobodysFile+"?expires=9999999999&signature="+strings.Repeat("0", 64), m{})
}

func (s *scenarios) filesInNotes() {
	document, picture := "[a.pdf]("+atHome+uuid(1)+")", "![foto.png]("+atHome+uuid(2)+")"

	s.begin("files-in-a-note")
	s.upload(some, anna, "a.pdf", "pdf")
	s.upload(some, anna, "foto.png", "png")
	s.note(some, anna, "Ecco "+document+"\n\n"+picture)
	s.ok(bruno, nil, "get-note-tool", m{"id": "<id 1>"})
	s.open(some, 1, signed)
	s.open(some, 2, signed)
	s.ok(carla, nil, "list-notes-tool", m{"per_page": 1, "sort": m{"field": "created_at", "direction": "desc"}})
	// As it was answered: nothing changes.
	read := `<p>Ecco <a href="` + atHome + uuid(1) + signedInHTML + `">a.pdf</a></p><p><img alt="foto.png" data-id="` + uuid(2) + `" src="` + atHome + uuid(2) + signedInHTML + `"></p>`
	s.rewrite(some, bruno, "<id 1>", read)
	s.ok(bruno, nil, "update-note-tool", m{"id": "<id 1>", "title": "Solo il titolo"})
	// As the cockpit sends it, with a line more.
	s.rewrite(some, bruno, "<id 1>", strings.ReplaceAll(read, atHome, atTheCockpit)+"<p>Visto</p>")
	s.rewrite(some, bruno, "<id 1>", strings.ReplaceAll(read, atHome, "/api/crm/media/")+"<p>Rivisto</p>")
	s.ok(carla, nil, "list-activity-tool", m{"record_type": "note", "record_id": "<id 1>"})

	s.begin("files-in-a-new-note-of-the-cockpit")
	s.announce(bruno, "Preventivo 12.pdf") //nolint:misspell // Italian.
	s.send(some, bruno, 1, signed, "pdf")
	s.finish(some, bruno, 1, "Preventivo 12.pdf")                                                                            //nolint:misspell // Italian.
	s.note(some, bruno, `<p>Visita di oggi</p><p><a href="`+atTheCockpit+uuid(1)+signedInHTML+`">Preventivo 12.pdf</a></p>`) //nolint:misspell // Italian.
	s.open(some, 1, signed)

	s.begin("files-taken-out-of-a-note")
	s.upload(some, anna, "a.pdf", "pdf")
	s.upload(some, anna, "foto.png", "png")
	s.note(some, anna, document+"\n\n"+picture)
	s.rewrite(some, bruno, "<id 1>", "Solo "+document)
	s.open(refused, 2, signed)
	s.rewrite(some, anna, "<id 1>", "Niente")
	s.open(refused, 1, signed)
	// Who has changed their mind writes the link again.
	s.rewrite(some, anna, "<id 1>", "Di nuovo "+document)

	s.begin("files-exchanged-in-a-note")
	s.upload(some, anna, "a.pdf", "pdf")
	s.upload(some, anna, "foto.png", "png")
	s.note(some, anna, document)
	s.rewrite(some, anna, "<id 1>", picture)
	s.ok(anna, nil, "update-note-tool", m{"id": "<id 1>", "custom_fields": m{"body": nil}})

	s.begin("files-in-two-notes")
	s.upload(some, anna, "a.pdf", "pdf")
	s.upload(some, anna, "foto.png", "png")
	s.note(some, anna, document)
	s.note(refused, anna, document)
	s.note(refused, anna, document+" "+picture)
	s.note(refused, anna, `<p><a href="`+atTheCockpit+uuid(1)+signedInHTML+`">a.pdf</a></p>`)
	s.note(some, anna, "Senza file")
	s.rewrite(refused, anna, "<id 2>", document)

	s.begin("files-of-another-person")
	s.upload(some, bruno, "a.pdf", "pdf")
	s.note(some, anna, document)

	s.begin("files-linked-twice-in-a-note")
	s.upload(some, anna, "a.pdf", "pdf")
	s.note(some, anna, document+" e "+document)
	s.rewrite(some, anna, "<id 1>", document)

	s.begin("files-that-do-not-exist")
	for _, text := range []string{
		"[a](" + atHome + nobodysFile + ")", "[a](https://altro.example/media/" + nobodysFile + ")", "![a](" + atHome + nobodysFile + ")",
		`<p>a<img alt="x" data-id="` + nobodysFile + `"></p>`, `<p>a<img src="https://altro.example/a.png" data-id="inventato"></p>`,
		`<p>a<a data-id="` + nobodysFile + `" href="https://altro.example/a">b</a></p>`,
	} {
		s.note(some, anna, text)
	}

	// Which addresses are of a file of the CRM: each is of a file of its own, all stored first, because the
	// uuids of the history are numbered with theirs.
	addresses := []string{
		"https://altro.example/x/media/%s", "/media/%s", atHome + "%s?a=1#b", "HTTP://127.0.0.1:8089/media/%s", atHome + "%s/", atHome + "%s/x",
		"http://127.0.0.1:8089/altri-media/%s", "http://127.0.0.1:8089/media/x/%s", "media/%s", "ftp://127.0.0.1/media/%s", "http://127.0.0.1:8089/?a=/media/%s",
	}
	s.begin("files-at-other-addresses")
	for range len(addresses) + 1 {
		s.upload(some, anna, "a.pdf", "pdf")
	}
	for i, address := range addresses {
		s.note(some, anna, `<p><a href="`+strings.ReplaceAll(address, "%s", uuid(i+1))+`">a</a></p>`)
	}
	s.note(some, anna, "<p>"+atHome+uuid(12)+" come testo</p>")
	s.note(some, anna, "Anche qui "+atHome+uuid(12)+" come testo")

	s.begin("files-pictures-in-html")
	s.upload(some, anna, "a.png", "png")
	s.upload(some, anna, "b.png", "png")
	s.upload(some, anna, "c.png", "png")
	s.upload(some, anna, "d.pdf", "pdf")
	s.upload(some, anna, "e.png", "png")
	s.note(some, anna, `<p>a<img data-id="`+uuid(1)+`"></p>`)
	s.note(some, anna, `<p>b<img data-id="`+uuid(2)+`" src="`+atHome+uuid(3)+signedInHTML+`" title="t" alt="q" width="30" height="20" loading="lazy"></p>`)
	s.note(some, anna, `<p>c<img data-id="`+uuid(3)+`" src="https://altro.example/a.png" alt="q"></p>`)
	s.note(some, anna, `<p>d<img src="`+atTheCockpit+uuid(4)+signedInHTML+`" alt="un pdf"></p>`)
	s.note(some, anna, `<p>e<a href="`+atHome+uuid(5)+signedInHTML+`">una foto</a></p>`)
}

func (s *scenarios) filesElsewhere() {
	document := "[a.pdf](" + atHome + uuid(1) + ")"

	s.begin("files-in-a-task")
	s.upload(some, anna, "a.pdf", "pdf")
	s.ok(anna, nil, "create-task-tool", withValue("task", "description", "Allego "+document))
	s.ok(bruno, nil, "get-task-tool", m{"id": "<id 1>"})
	s.ok(bruno, nil, "update-task-tool", m{"id": "<id 1>", "custom_fields": m{"description": "Tolto"}})

	s.begin("files-in-a-company")
	s.upload(some, anna, "a.pdf", "pdf")
	s.ok(anna, nil, "create-company-tool", withValue("company", "profilo", document))
	s.ok(anna, nil, "POST /api/v1/companies/upsert", m{"match": m{"field": "domains", "value": "agora.example"}, "name": "Società Àgorà & Figli", "custom_fields": m{"profilo": "Dal file"}})

	s.begin("files-in-an-import")
	s.upload(some, anna, "a.pdf", "pdf")
	s.ok(anna, nil, "POST /api/v1/companies/upsert", m{"match": m{"field": "domains", "value": "nuova.example"}, "name": "Nuova Srl", "custom_fields": m{"profilo": document}})
	s.ok(anna, nil, "POST /api/v1/companies/upsert", m{"match": m{"field": "domains", "value": "nuova.example"}, "name": "Nuova Srl", "custom_fields": m{"profilo": document}})

	// What the page of a company reads: its notes, and the files in them.
	company := s.id("companies", "Acme Nord")
	s.begin("files-in-a-note-of-a-company")
	s.upload(some, anna, "a.pdf", "pdf")
	s.ok(anna, nil, "create-note-tool", m{"title": "Con file", "company_ids": l{company}, "custom_fields": m{"body": document}})
	s.ok(bruno, nil, "get-company-tool", m{"id": company, "include": l{"notes"}})
	s.ok(bruno, nil, "search", m{"query": "a.pdf"})
	s.ok(anna, nil, "detach-note-from-entities-tool", m{"id": "<id 1>", "company_ids": l{company}})

	s.begin("files-of-a-deleted-note")
	s.upload(some, anna, "a.pdf", "pdf")
	s.note(some, anna, document)
	s.ok(anna, nil, "delete-note-tool", m{"id": "<id 1>"})
	s.open(some, 1, signed)
	s.note(refused, anna, document)

	s.begin("files-sent-by-the-agent")
	s.ok(bruno, agent, "upload-file", m{"filename": "a.pdf", "base64": "<base64 of pdf>"})
	s.ok(bruno, agent, "create-note-tool", withValue("note", "body", document))

	// A daemon outside Compose asks at another address, and gets its links there.
	s.begin("files-asked-at-another-address")
	elsewhere := map[string]string{"Host": "127.0.0.1:9999"}
	s.ok(anna, elsewhere, "create-upload-url", m{"filename": "a.pdf"})
	s.add(some, anna, map[string]string{"Host": "127.0.0.1:9999", "Content-Type": "application/octet-stream"}, "PUT /mcp/uploads/<upload 1>"+signed, m{"body": "<file pdf>"})
	s.ok(anna, elsewhere, "upload-file", m{"upload_id": "<upload 1>", "filename": "a.pdf"})
	s.ok(anna, elsewhere, "create-note-tool", withValue("note", "body", strings.ReplaceAll(document, "8089", "9999")))
	s.ok(anna, elsewhere, "get-note-tool", m{"id": "<id 1>"})
	s.add(some, anna, elsewhere, "GET /media/"+uuid(1)+signed, m{})
	s.ok(anna, nil, "get-note-tool", m{"id": "<id 1>"})
}
