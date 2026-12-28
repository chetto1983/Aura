package crm

import (
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// onItsLine are the elements a browser puts on a line of their own and Relaticle does not keep, with
// what is read in their place (W38). A caption is one too: loose in a table, it goes before it.
var onItsLine = map[string]string{
	"address": "div", "article": "div", "aside": "div", "caption": "div", "center": "div", "dialog": "div", "dl": "div",
	"fieldset": "div", "figcaption": "div", "figure": "div", "footer": "div", "form": "div", "header": "div", "hgroup": "div",
	"legend": "div", "main": "div", "nav": "div", "optgroup": "div", "search": "div", "section": "div",
	"dir": "ul", "menu": "ul", "listing": "pre", "plaintext": "pre", "xmp": "pre",
	entry: "div", "dt": entry, "dd": entry, "option": entry,
}

// entry stands for an element that the next of its kind closes: people leave its end out.
const entry = "entry"

// asPasted rewrites, in the HTML a person pastes, what the sanitiser would drop at a loss: an element
// on a line of its own, and an address with a blank inside. It copies the rest as it is.
func asPasted(sent string) string {
	var written strings.Builder
	end, inEntry, isLiteral := 0, false, false
	read := html.NewTokenizer(strings.NewReader(sent))
	for {
		kind := read.Next()
		if kind == html.ErrorToken {
			return written.String()
		}
		start := end
		end += len(read.Raw())
		raw := sent[start:end]
		switch kind {
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
		default:
			if isLiteral { // inside an xmp a tag is text
				raw = html.EscapeString(raw)
			}
			written.WriteString(raw)
			continue
		}
		token := read.Token()
		isEnd := kind == html.EndTagToken
		isLiteral = !isEnd && (token.Data == "xmp" || token.Data == "plaintext")
		name := onItsLine[token.Data]
		switch {
		case name == entry:
			if inEntry {
				written.WriteString("</div>")
			}
			if inEntry = !isEnd; inEntry {
				written.WriteString("<div>")
			}
		case name != "" && isEnd:
			written.WriteString("</" + name + ">")
		case name != "":
			written.WriteString("<" + name + ">")
		case mendAddress(&token):
			written.WriteString(token.String())
		default:
			written.WriteString(raw)
		}
	}
}

// mendAddress writes the blanks of an address as a browser reads them, and says whether there were any.
func mendAddress(tag *html.Token) bool {
	mended := false
	for i, a := range tag.Attr {
		if a.Key == "href" || a.Key == "src" {
			tag.Attr[i].Val = withoutBlanks(a.Val)
			mended = mended || tag.Attr[i].Val != a.Val
		}
	}
	return mended
}

// withoutBlanks drops the ends of line inside an address and writes a blank as %20. In a telephone
// number, or in an image written out, a blank means nothing.
func withoutBlanks(address string) string {
	address = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(strings.TrimSpace(address))
	scheme, _, _ := strings.Cut(address, ":")
	if strings.EqualFold(scheme, "tel") || strings.EqualFold(scheme, "data") {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, address)
	}
	return strings.ReplaceAll(address, " ", "%20")
}
