package crm

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"golang.org/x/net/html"
)

// The hostile texts, and the seeds of the fuzz test.
var hostileTexts = []string{
	// Scripts, whole, cut short and one inside the other.
	`<script>alert(1)</script>`, `<p><SCRIPT SRC=//a.example/x.js></SCRIPT>a</p>`, `<script/>alert(1)</script>`,
	`<scr<script>ipt>alert(1)</script>`, `<script>alert(1)`, `<p>a</p><script src=x`, `<<script>alert(1)//<</script>`,
	`</script><script>alert(1)</script>`,
	// Events.
	`<img src=x onerror=alert(1)>`, `<img/src=x/onerror=alert(1)//`, `<img src="x"onerror="alert(1)">`,
	"<p onclick\n=alert(1)>a</p>", `<IMG """><SCRIPT>alert(1)</SCRIPT>">`,
	// Addresses.
	`<a href="javascript:alert(1)">a</a>`, `<a href="JaVaScRiPt:alert(1)">a</a>`, `<a href="java&#10;script:alert(1)">a</a>`,
	"<a href=\"java\tscript:alert(1)\">a</a>", `<a href="&#1;javascript:alert(1)">a</a>`, `<a href="&#106;avascript&colon;alert(1)">a</a>`,
	`<a href=" &#14; javascript:alert(1)">a</a>`, `<a href="javascript&Tab;:alert(1)">a</a>`, `<a href="&#xA0;javascript:alert(1)">a</a>`,
	`<a href="vbscript:x">a</a>`, `<a href="//a.example/javascript:x">a</a>`, `<a href="blob:x">a</a>`, `<a href="file:///etc/passwd">a</a>`,
	`<a href="data:text/html,<script>alert(1)</script>">a</a>`, `<a href="data:image/png;base64,AAAA">a</a>`,
	`<a href='/"onmouseover="alert(1)'>a</a>`, `<a href="x" target="_top" rel="opener">a</a>`,
	`<img src="javascript:alert(1)">`, `<img src="data:image/svg+xml;base64,PHN2Zy8+">`, `<img src="data:text/html;base64,AAAA">`,
	`<img src="DATA:image/png;base64,AAAA">`, `<img src="data:image/png;base64,AAAA?x">`, `<img src="data:image/png,<svg onload=alert(1)>">`,
	"<img src=\"data:image/gif;base64,AA\nAA\">",
	// Style.
	`<p style="background:url(javascript:alert(1))">a</p>`, `<style>@import '//a.example';</style>a`,
	`<ul data-type="taskList" style="x"><li style="y">a</li></ul>`,
	// Drawings, formulas and what is read as text in one place and as tags in another.
	`<svg onload=alert(1)>`, `<svg><p>a</p><script>alert(1)</script></svg>b`, `<svg/><p>a</p>`, `</svg><p>a</p><svg><p>b</p>`,
	`<svg><style><img src=x onerror=alert(1)></style></svg>`, `<svg><svg></svg><a xlink:href="javascript:alert(1)">a</a></svg>`,
	`<math><mtext><table><mglyph><style><!--</style><img title="--&gt;&lt;img src=1 onerror=alert(1)&gt;">`,
	`<form><math><mtext></form><form><mglyph><style></math><img src onerror=alert(1)>`,
	`<noscript><p title="</noscript><img src=x onerror=alert(1)>">`, `<title><img src=x onerror=alert(1)></title>`,
	`<textarea><img src=x onerror=alert(1)></textarea>`, `<xmp><img src=x onerror=alert(1)></xmp>`, `<plaintext><img src=x onerror=alert(1)>`,
	`<template><script>alert(1)</script></template>`, `<iframe srcdoc="<script>alert(1)</script>"></iframe>`,
	`<object data="javascript:alert(1)"></object><embed src="javascript:alert(1)">`, `<base href="javascript:/a/"><a href="b">a</a>`,
	`<meta http-equiv=refresh content="0;javascript:alert(1)">`,
	`<form action="javascript:alert(1)"><input type=submit><button formaction="javascript:alert(1)">a`,
	`<input type="checkbox" onfocus=alert(1) autofocus>`,
	`<!--><img src=x onerror=alert(1)>-->`, `<!-- a --!><img src=x onerror=alert(1)>`, `<![CDATA[<img src=x onerror=alert(1)>]]>`,
	`<?xml version="1.0"?><p>a</p>`, `<!doctype html><p>a</p>`,
	// Tags closed in the wrong order or place, which a second reading may take otherwise.
	`<a href="/a"><p>b<a href="/c">d</p></a>e`, `<a><a href="/b">c</a>d`, `<table><a href="/a">b<tr><td><a href="/c">d</table>e`,
	`<table><tr>a<td>b</td>c</tr>d</table>`, `<table><td><table><b>a</table></b>c`, `<b><p><i>a</b>c</p></i>d`, `<p><table><p>a</table></p>`,
	`<s><h1>a</s><h2>b</h1>c`, `<ul><li>a<ul>b<li>c`, `<details><summary><p>a<summary>b</details>`, `<li data-type="taskItem">a`,
	"<pre>\n\na</pre>", "<h1><pre>\n</pre></h1>",
	`<ul data-type="taskList"><li data-type="taskItem" data-checked="true" onclick="x"><label><input type="checkbox" onclick="alert(1)"><span>a</span></label><div>b<p>c</p>d</div></li>e</ul>`,
	`<ul data-type="taskList"><p>a</p><li><ul data-type="taskList"><li><table><td>b`, `<label><input type="checkbox"><span>a</span></label>`,
	`<div>a</div>b<div> <div>c<div></div>d</div></div>`, `<div><b>a<div>b<i>c</div>d</b>e`, `<p>a<div>b</p>c</div>d`,
	`<h1>a<div><div>b</div>c</div>d`, `<pre><div>a</div><b><div>b</div></b>`, `<div><li>a<div>b</div><li><div><br>`,
	`<a href="/a"><div>b<a href="/c">d</div></a>e`, `<details><summary><div>a<div>b`, `<table><div>a<tr><div>b<td><div>c</table>d</div>`,
	`<div onclick=alert(1) style="x">a<script>alert(1)</script></div>`, `<div><br><br>`, `<div> `,
	`<ul data-type="taskList"><div>a</div><li><div><div>b</div><div><br></div>c</div>d`,
	// Characters written otherwise, and beginnings that are barely a tag.
	`<p>&lt;script&gt;alert(1)&lt;/script&gt; &amp;lt;b&amp;gt; &#39; &#34; &#x27;</p>`, `<p title="a">&`, `<`, `<p`, `</p`, `</`, `<!`, `<div`, "<div\na",
	"\ufeff<p>a</p>", "\u00a0<p>a</p>", "<p>\u00a0</p>", "a\u2028<b>", "a\r\n\r\n\tb\x01\x7f", `\<p>a`, `&lt;p>a`, `&#0;&#13;&#x110000;`,
	// Markdown.
	`[a](javascript:alert(1))`, `[a](java&#115;cript:alert(1))`, `[a]( <javascript:alert(1)> )`, `<javascript:alert(1)>`, `![a](javascript:alert(1))`,
	`![a](data:image/svg+xml;base64,AAAA)`, `[a](data:image/png;base64,AAAA)`, "[a]: javascript:alert(1)\n\n[a]",
	"a\n<script>alert(1)</script>\n\nb", "a <img src=x onerror=alert(1)> b", "```\"><script>alert(1)</script>\na\n```",
	"- [ ] <script>alert(1)</script>\n- [x] a\n\n  b", "1. [ ] a\n   - [x] b", "- [ ]", "- [x]a", "- a\n- [ ] b",
	"| <script> | b |\n|--|--|\n| `\\|` | [x](javascript:1) |", "> - [ ] a\n> b", "<div>\na\n</div>\nb\n\nc", "    <p>a</p>",
}

var (
	keptNames = strings.Fields("p br h1 h2 h3 h4 h5 h6 strong em s u mark sub sup small ul ol li blockquote pre code hr " +
		"table tbody tr th td img a details summary")
	taskNames = append(strings.Fields("label input span div"), keptNames...)
	keptNamed = map[string]string{
		"a": "href target rel", "img": "src alt title width height loading", "code": "class", "ol": "start",
		"td": "colspan rowspan", "th": "colspan rowspan", "ul": "data-type", "li": "data-type data-checked", "input": "type checked",
	}
	begunWithAScheme = regexp.MustCompile(`^[a-z][a-z0-9+.-]*:`)
	addressesKept    = regexp.MustCompile(`^(?:https?|ftp|mailto|tel):`)
	imagesKept       = regexp.MustCompile(`^data:image/(?:png|jpeg|gif|webp);base64,[a-z0-9+/=]*$`)
	// A search reads a stored text by these alone (readable, in search.go).
	charactersRead = strings.NewReplacer("&amp;", "", "&lt;", "", "&gt;", "", "&quot;", "", "&#039;", "")
)

// harm is what a stored text may do to who opens it or looks for it; empty when nothing. It reads
// the text on its own, with no help from what wrote it.
func harm(stored string, checklists bool) string {
	names := keptNames
	if checklists {
		names = taskNames
	}
	read := html.NewTokenizer(strings.NewReader(stored))
	for read.Next() != html.ErrorToken {
		token := read.Token()
		switch token.Type {
		case html.TextToken, html.EndTagToken:
			continue
		case html.StartTagToken:
		default:
			return "a " + token.Type.String()
		}
		if !slices.Contains(names, token.Data) {
			return "the element " + token.Data
		}
		for _, attribute := range token.Attr {
			if !slices.Contains(strings.Fields(keptNamed[token.Data]), attribute.Key) {
				return "the attribute " + attribute.Key + " of " + token.Data
			}
			if (attribute.Key == "href" || attribute.Key == "src") && !harmlessAddress(token.Data, attribute.Val) {
				return "the address " + attribute.Val
			}
		}
	}
	if strings.Contains(charactersRead.Replace(stored), "&") {
		return "a character written as no search reads it"
	}
	return ""
}

// harmlessAddress reads an address as a browser does at most: blanks and control characters are nothing.
func harmlessAddress(element, address string) bool {
	address = strings.ToLower(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, address))
	return !begunWithAScheme.MatchString(address) || addressesKept.MatchString(address) ||
		element == "img" && imagesKept.MatchString(address)
}

func checkHostile(t *testing.T, given string) {
	t.Helper()
	for _, checklists := range []bool{false, true} {
		kept, err := storedRichText(given, checklists)
		if err != nil {
			unstorable := errors.Is(err, errUnstorable) && strings.Contains(given, "\x00")
			// A hundred characters are enough for quotes a hundred deep.
			tangled := errors.Is(err, errTangled) && len(given) >= 100
			if kept != "" || !unstorable && !tangled {
				t.Errorf("%q: %q, %v", given, kept, err)
			}
			continue
		}
		if found := harm(kept, checklists); found != "" {
			t.Errorf("%q, checklists %v: %s is kept in %q", given, checklists, found, kept)
		}
		if again, err := storedRichText(kept, checklists); again != kept || err != nil {
			t.Errorf("%q, checklists %v: saved again\n     %q\n is  %q, %v", given, checklists, kept, again, err)
		}
	}
}

func TestHostileRichText(t *testing.T) {
	for _, given := range hostileTexts {
		checkHostile(t, "<p>prima</p>"+given)
		checkHostile(t, "<table><tr><td>"+given)
		checkHostile(t, given)
		for i := range given { // cut short anywhere
			checkHostile(t, given[:i])
		}
	}
}

func FuzzStoredRichText(f *testing.F) {
	for _, given := range hostileTexts {
		f.Add(given)
	}
	f.Fuzz(checkHostile)
}

// A long text is kept, and one knotted on purpose is refused before it takes minutes.
func TestLongRichText(t *testing.T) {
	const size, megabyte = 1 << 17, 1 << 20
	kept := map[string]string{
		"plain":                     strings.Repeat("Parola di una nota. ", megabyte/20),
		"paragraphs":                strings.Repeat("**a** [b](https://a.example)\n\n", size/30),
		"bullets":                   strings.Repeat("- a\n", size/4),
		"quotes":                    strings.Repeat(strings.Repeat(">", 90)+"a\n", size/92),
		"code":                      strings.Repeat("`a``", size/4),
		"angles":                    strings.Repeat("<", size),
		"tags in Markdown":          "a" + strings.Repeat("<a ", size/3),
		"entities":                  strings.Repeat("&#", size/2),
		"a table":                   strings.Repeat("|", size/2) + "\n" + strings.Repeat("|-", size/4),
		"blanks":                    strings.Repeat(" ", size),
		"a megabyte of HTML":        strings.Repeat("<p>Parlato con <b>Mario</b> del quadro nuovo.</p>\n", megabyte/49),
		"HTML":                      strings.Repeat("<p>a <b>b</b></p>", size/17),
		"a thousand unknown tags":   strings.Repeat("<section>", 1000) + "a",
		"links never closed":        "<p>" + strings.Repeat("<a href=x>", size/10),
		"closed in the wrong order": strings.Repeat("<b><p><i></b>", size/13),
		"divs in divs":              strings.Repeat("<div>a", 400) + strings.Repeat("<p>b</p><b>c</b>", size/16),
		"loose in tables":           strings.Repeat("<table>a", size/8),
		"checklists in checklists":  strings.Repeat(`<ul data-type="taskList"><li>`, 80) + strings.Repeat("<b>a</b>", size/8),
	}
	refused := map[string]string{
		"tags without number":  strings.Repeat("<b>a</b>", mostTags),
		"a thousand tags":      strings.Repeat("<b>", 1000) + "a",
		"a thousand divs":      strings.Repeat("<div>", 1000) + "a",
		"a thousand lists":     strings.Repeat("<ul><li>", 1000) + "a",
		"tags never closed":    strings.Repeat("<b>", size/3),
		"quotes in quotes":     strings.Repeat(">", size),
		"bullets in bullets":   strings.Repeat("+ ", size/2),
		"numbers in numbers":   strings.Repeat("1. ", size/3),
		"lines without number": strings.Repeat("+ a\n", megabyte/4),
		"brackets":             strings.Repeat("[", size),
		"links in links":       strings.Repeat("[a](", size/4),
		"images in images":     strings.Repeat("![a](", size/5),
		"images by paragraphs": strings.Repeat(strings.Repeat("![a](", 2000)+"\n\n", size/10_000),
		"stars and lines":      strings.Repeat("*a_", size/3),
		"names of links":       strings.Repeat("[a]: b\n", size/7),
	}
	for name, given := range kept {
		started := time.Now()
		stored, err := storedRichText(given, true)
		t.Logf("%s: %d bytes, %v", name, len(given), time.Since(started))
		if found := harm(stored, true); err != nil || found != "" {
			t.Errorf("%s: %s is kept, %v", name, found, err)
		}
	}
	for name, given := range refused {
		if stored, err := storedRichText(given, true); stored != "" || !errors.Is(err, errTangled) {
			t.Errorf("%s: %.60q is kept, %v", name, stored, err)
		}
	}
}
