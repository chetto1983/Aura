package crm

import (
	"cmp"
	"slices"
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
	"dt": entry, "dd": entry, "option": entry,
}

// entry stands for an element that the next of its kind closes: people leave its end out.
const entry = "entry"

// asPasted rewrites, in the HTML a person pastes, what the sanitiser would drop at a loss: an element
// on a line of its own, an address with a blank inside, what follows a block inside a paragraph. It
// copies the rest as it is.
func asPasted(sent string) string {
	var written strings.Builder
	end, inEntry, isLiteral := 0, false, false
	around := paragraph{}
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
			if kind == html.TextToken && strings.Trim(raw, blanks) != "" {
				if before, _ := around.next("", false); before != "" {
					raw = before + strings.TrimLeft(raw, blanks)
				}
			}
			written.WriteString(raw)
			continue
		}
		token := read.Token()
		isEnd := kind == html.EndTagToken
		isLiteral = !isEnd && (token.Data == "xmp" || token.Data == "plaintext")
		name := onItsLine[token.Data]
		before, isGone := around.next(cmp.Or(name, token.Data), isEnd)
		if isGone {
			continue
		}
		written.WriteString(before)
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
	var written strings.Builder
	for i, r := range address {
		switch {
		case r == ' ':
			written.WriteString("%20")
		case r == '%' && !beginsWithHex(address[i+1:]):
			written.WriteString("%25") // "50%" is an address people type
		default:
			written.WriteRune(r)
		}
	}
	return written.String()
}

func beginsWithHex(text string) bool {
	return len(text) >= 2 && strings.Trim(text[:2], "0123456789abcdefABCDEF") == ""
}

// paragraph follows a <p> that a block inside it cuts in two: the parser would leave what comes after
// the block loose, and make an empty paragraph of its </p>.
type paragraph struct {
	isOpen, isCut bool
	// blocks are those still open since the cut.
	blocks int
}

// cutting are the blocks that end a paragraph and that people close.
var cutting = strings.Fields("blockquote details div h1 h2 h3 h4 h5 h6 ol pre table ul")

// next takes a tag, or a text that has no name, and answers what goes before it and whether it goes itself.
func (p *paragraph) next(name string, isEnd bool) (before string, isGone bool) {
	switch {
	case p.isCut && p.blocks > 0:
		if slices.Contains(cutting, name) && isEnd {
			p.blocks--
		} else if slices.Contains(cutting, name) {
			p.blocks++
		}
	case name == "p" && isEnd:
		isGone = p.isCut
		*p = paragraph{}
	case name == "p":
		*p = paragraph{isOpen: true}
	case isEnd && p.isOpen: // of something inside it, or of what holds it
		p.isOpen = !slices.Contains(cutting, name) && !slices.Contains(partsOfBlocks, name)
	case isEnd:
		p.isCut = p.isCut && !slices.Contains(cutting, name) && !slices.Contains(partsOfBlocks, name)
	case name == "hr":
		*p = paragraph{isCut: p.isOpen || p.isCut}
	case slices.Contains(cutting, name):
		if p.isOpen || p.isCut {
			*p = paragraph{isCut: true, blocks: 1}
		}
	case slices.Contains(partsOfBlocks, name):
		*p = paragraph{}
	case p.isCut && (name == "" || slices.Contains(opening, name)):
		*p = paragraph{isOpen: true}
		return "<p>", false
	}
	return "", isGone
}

// opening are the elements that begin a paragraph: those kept inside one, and those dropped with all they
// hold, a <p> too. Of any other, as <o:p>, only the text is kept, and that begins it.
var opening = strings.Fields(`a b br code del em i img mark s small strike strong sub sup u
	frame frameset iframe noembed noframes nostyle object script style svg title`)

// partsOfBlocks begin a part of what holds the paragraph.
var partsOfBlocks = []string{"li", "summary", "td", "th", "tr", entry}
