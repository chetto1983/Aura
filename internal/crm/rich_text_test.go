package crm

import (
	"encoding/json"
	"testing"
)

// Where storedRichText answers otherwise than Relaticle: the step, what it keeps and why.
var richTextDifferences = map[string]struct{ kept, reason string }{
	"create-note-from-html/13": {
		`<p><a href="https://esempio.example" rel="x" target="_blank">a</a><a href="mailto:a@esempio.example">m</a><a href="tel:+39">t</a><a href="/dentro">d</a></p>`,
		"W10: the attributes of a link are in alphabetical order",
	},
	"create-note-from-other-html/2": {
		`<p>hmf<img src="https://a.example/b.png">c</p><details><summary>s</summary>d</details>`,
		"a text that begins loose is Markdown when it is saved again, and its tags would be shown",
	},
	"create-note-from-other-html/3": {"<p>botnti</p>", "the same"},
	"create-note-from-other-html/4": {"<p>attributi</p><p>d</p>", "W28: a div is a paragraph"},
	"create-note-from-other-html/5": {
		`<img src="http://a.example/a.png" width="10" height="20" title="t" loading="lazy"><img src="data:image/png;base64,AAAA">`,
		"W10: style is never kept, and Relaticle adds one with the sizes; attributes stay in the order they came",
	},
	"create-note-from-other-html/6": {
		`<a href="http://A.example">1</a><a href="ftp://a.example">2</a>3<a href="//a.example">4</a><a href="#a">5</a><a href="https://a.example">6</a>7`,
		"W10: an address is written as the sanitiser read it, without blanks and with its scheme in small letters",
	},
	"create-note-from-other-html/7": {
		`<p>c</p><table><tbody><tr><th>a</th></tr><tr><td rowspan="2">b</td></tr></tbody></table>`,
		"W10: a caption loose inside a table is moved before it by every browser",
	},
	"create-note-from-text/13": {"<p>12</p>", "W25: a number is its text"},
	"create-note-from-text/14": {"<p>1</p>", "W25: so is a boolean"},
}

// asText is a value as the text that a field of text takes for it.
func asText(given any) (string, bool) {
	switch given := given.(type) {
	case string:
		return given, true
	case float64:
		text, err := json.Marshal(given)
		return string(text), err == nil
	case bool:
		return map[bool]string{true: "1", false: "0"}[given], true
	}
	return "", false
}

func TestStoredRichTextIsAsRecorded(t *testing.T) {
	compared, differences := 0, 0
	for _, field := range []struct {
		code       string
		checklists bool
	}{{"body", false}, {"description", true}} {
		for _, write := range recordedWrites(t, field.code, "text_value") {
			given, ok := asText(write.given)
			want, stored := write.stored.(string)
			if !ok || !stored {
				continue
			}
			compared++
			if ours, ok := richTextDifferences[write.at]; ok {
				differences++
				if want == ours.kept {
					t.Errorf("%s: no longer differs", write.at)
				}
				want = ours.kept
			}
			if kept, err := storedRichText(given, field.checklists); kept != want || err != nil {
				t.Errorf("%s: %.300q\n got %.600q, %v\nwant %.600q", write.at, given, kept, err, want)
			}
		}
	}
	if compared < 70 || differences != len(richTextDifferences) {
		t.Errorf("compared %d texts, %d of the %d differences", compared, differences, len(richTextDifferences))
	}
}

// What Relaticle gave out and got back was no change: update-a-text-read-and-sent-back.
func TestStoredRichTextSentBack(t *testing.T) {
	const stored = "<p>Con D&#039;Amico &amp; <strong>figli</strong></p>"
	for _, sent := range []string{"Con D'Amico & **figli**", stored, "<p>Con D'Amico &amp; <strong>figli</strong></p>"} {
		if kept, err := storedRichText(sent, false); kept != stored || err != nil {
			t.Errorf("%q: %q, %v", sent, kept, err)
		}
	}
}

// What the recording does not show.
func TestStoredRichText(t *testing.T) {
	const box = `<label><input type="checkbox"><span></span></label>`
	for _, test := range []struct {
		name, given string
		checklists  bool
		want        string
	}{
		{"a loose beginning is one paragraph", `<div>Ciao <b>Mario</b><p>poi</p></div>`, false, `<p>Ciao <strong>Mario</strong></p><p>poi</p>`},
		{
			"an address at the beginning is no tag", `<https://a.example/b> da leggere`, false,
			`<p><a href="https://a.example/b">https://a.example/b</a> da leggere</p>`,
		},
		{"nor is a mail address", `<a@b.example>`, false, `<p><a href="mailto:a@b.example">a@b.example</a></p>`},
		{"nor an arrow", `<- vedi sopra`, false, `<p>&lt;- vedi sopra</p>`},
		{"a break in the old way", "<P>uno<BR/>\n due</P>", false, `<p>uno<br>due</p>`},
		{"blanks between words stay", `<p>a <b>b</b> <i>c</i></p>`, false, `<p>a <strong>b</strong> <em>c</em></p>`},
		{"blanks inside pre stay", "<pre>\n\n  a\n   <b> </b>\n</pre>", false, "<pre>\n\n  a\n   <strong> </strong>\n</pre>"},
		{"a link without an address closes no other", `<p><a name="su">su <a href="/b">b</a> c</p>`, false, `<p>su <a href="/b">b</a> c</p>`},
		{"a carriage return by number", `<p>a&#13;b</p>`, false, "<p>a\nb</p>"},
		{"an invalid byte", "a\xffb", false, "<p>a\uFFFDb</p>"},
		{"a link called x is no box", `- [x](https://a.example)`, true, `<ul><li><a href="https://a.example">x</a></li></ul>`},
		{
			"a checklist inside a checklist", "- [ ] a\n  - [x] b", true,
			`<ul data-type="taskList"><li data-checked="false" data-type="taskItem">` + box + `<div><p>a</p>` +
				`<ul data-type="taskList"><li data-checked="true" data-type="taskItem"><label><input type="checkbox" checked="checked"><span></span></label>` +
				`<div><p>b</p></div></li></ul></div></li></ul>`,
		},
		{
			"an empty entry of a checklist", `<ul data-type="taskList"><li></li></ul>`, true,
			`<ul data-type="taskList"><li data-checked="false" data-type="taskItem">` + box + `<div><p></p></div></li></ul>`,
		},
		{"an entry of no checklist", `<ul><li data-type="taskItem" data-checked="true">a</li></ul>`, true, `<ul><li>a</li></ul>`},
		{
			"a checklist in a note is a list", `<ul data-type="taskList"><li data-type="taskItem" data-checked="true"><p>a</p></li></ul>`, false,
			`<ul><li><p>a</p></li></ul>`,
		},
		{"a checklist in Markdown in a note", "- [x] a", false, `<ul><li>[x] a</li></ul>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			if kept, err := storedRichText(test.given, test.checklists); kept != test.want || err != nil {
				t.Errorf("%q\n got %q, %v\nwant %q", test.given, kept, err, test.want)
			}
		})
	}
	if kept, err := storedRichText("a\x00b", false); err == nil {
		t.Errorf("a NUL is stored: %q", kept)
	}
}

// W28: a div is a paragraph, and one that only wraps blocks disappears. The mails are as Gmail and
// Outlook put them in the clipboard, shortened.
func TestStoredDivs(t *testing.T) {
	for _, test := range []struct{ name, given, want string }{
		{"lines", `<div>uno</div><div>due</div>`, `<p>uno</p><p>due</p>`},
		{"lines apart", "<div>uno</div>\n  <div>due <b>tre</b> </div>\n", `<p>uno</p><p>due <strong>tre</strong></p>`},
		{"an empty one is nothing", `<div>uno</div><div> </div><div></div><div>due</div>`, `<p>uno</p><p>due</p>`},
		{"a break alone is an empty line", `<div>uno</div><div><br></div><div>due<br>tre<br></div>`, `<p>uno</p><p></p><p>due<br>tre</p>`},
		{"a hard blank is a line", `<div>&nbsp;</div>`, "<p>\u00a0</p>"},
		{"wrappers", `<div><div><div><h2>a</h2><ul><li><div>b</div></li></ul></div></div></div>`, `<h2>a</h2><ul><li><p>b</p></li></ul>`},
		{"text among blocks", `<div>uno <i>due</i><p>tre</p>quattro</div>`, `<p>uno <em>due</em></p><p>tre</p><p>quattro</p>`},
		{"lines all in bold", `<b><div>uno</div><div>due</div></b>`, `<strong><p>uno</p><p>due</p></strong>`},
		{
			"a cell", `<table><tr><td><div>a</div><div>b</div></td></tr></table>`,
			`<table><tbody><tr><td><p>a</p><p>b</p></td></tr></tbody></table>`,
		},
		{"a title has no paragraph", `<h1>zero<div>uno</div><div>due</div></h1>`, "<h1>zero\nuno\ndue</h1>"},
		{"nor has code", `<pre><div><div>if a {</div><div>  b</div></div></pre>`, "<pre>if a {\n  b\n</pre>"},
		{
			"Gmail",
			`<div dir="ltr">Buongiorno Mario,<div><br></div><div>ti mando il <b>prezzo</b>.</div><div><br></div>` +
				`<div>Anna<br clear="all"><div><br></div><span class="gmail_signature_prefix">-- </span><br>` +
				`<div dir="ltr" class="gmail_signature"><div dir="ltr">Anna Prova<div>Esempio Srl</div></div></div></div></div>`,
			`<p>Buongiorno Mario,</p><p></p><p>ti mando il <strong>prezzo</strong>.</p><p></p><p>Anna</p><p></p>` +
				`<p>-- </p><p>Anna Prova</p><p>Esempio Srl</p>`,
		},
		{
			"Outlook",
			`<html xmlns:o="urn:schemas-microsoft-com:office:office"><head><style><!-- p.MsoNormal {margin:0cm;} --></style>` +
				`<!--[if gte mso 9]><xml><o:x/></xml><![endif]--></head><body lang=IT link=blue><div class=WordSection1>` +
				`<p class=MsoNormal><span style='font-size:11.0pt'>Buongiorno,<o:p></o:p></span></p>` + "\r\n\r\n" +
				`<p class=MsoNormal><o:p>&nbsp;</o:p></p>` + "\r\n" +
				`<p class=MsoNormal>vedi <a href="https://a.example/x">qui</a>.<o:p></o:p></p></div></body></html>`,
			"<p>Buongiorno,</p><p>\u00a0</p><p>vedi <a href=\"https://a.example/x\">qui</a>.</p>",
		},
		{
			"a quote in a quote",
			`<div dir="ltr">Va bene</div><br><div class="gmail_quote"><div dir="ltr" class="gmail_attr">Il 3 dic ha scritto:<br></div>` +
				`<blockquote class="gmail_quote" style="margin:0px"><div dir="ltr">Confermi?<div><br></div>` +
				`<div class="gmail_quote"><div>Prima ancora:</div><blockquote style="border:0"><div><p>Ecco il prezzo</p></div>` +
				`<div>Anna</div></blockquote></div></div></blockquote></div>`,
			`<p>Va bene</p><br><p>Il 3 dic ha scritto:</p><blockquote><p>Confermi?</p><p></p><p>Prima ancora:</p>` +
				`<blockquote><p>Ecco il prezzo</p><p>Anna</p></blockquote></blockquote>`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, checklists := range []bool{false, true} {
				kept, err := storedRichText(test.given, checklists)
				if kept != test.want || err != nil {
					t.Errorf("%q\n got %q, %v\nwant %q", test.given, kept, err, test.want)
				}
				if again, err := storedRichText(kept, checklists); again != kept || err != nil {
					t.Errorf("saved again\n    %q\n is %q, %v", kept, again, err)
				}
			}
		})
	}
}
