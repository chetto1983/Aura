package crm

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var (
	errUnstorable = errors.New("contiene un carattere che non si può scrivere")
	errTooLong    = errors.New("è troppo lungo: al massimo 200 KB, dividilo in più parti")
	errTangled    = errors.New("ha una formattazione troppo complicata: scrivilo in modo più semplice")
	errNothing    = errors.New("è fatto solo di elementi che qui non si conservano, e non resterebbe niente: scrivilo come testo")
)

// beginsWithTag tells HTML from Markdown. "< 5 pezzi" and "<https://acme.com>" begin with no tag, and
// <o:p> of Word is one.
var beginsWithTag = regexp.MustCompile(`(?i)^\s*<(?:/?[a-z][a-z0-9_-]*(?::[a-z][a-z0-9_-]*)?[\s/>]|!--|!doctype\b|\?xml\b)`)

// mostReadings is how many times a text is read before it is given up. Two are enough for nearly
// every text, and the fuzz test met none that needs four.
const mostReadings = 10

// storedRichText writes a note or a description as it is kept: HTML when the text begins with a
// tag, Markdown otherwise, and of either only what cannot harm who opens it. checklists is for the
// field of a task, the one that keeps them. A text of which nothing would be left is refused.
func storedRichText(sent string, checklists bool) (string, error) {
	size := len(sent) // a byte that is no letter becomes three
	sent = strings.TrimLeft(strings.ToValidUTF8(sent, "\uFFFD"), "\uFEFF")
	isHTML, most := beginsWithTag.MatchString(sent), nodesFor(size)
	switch {
	case !storable(sent):
		return "", errUnstorable
	case size > mostText:
		return "", errTooLong
	case !isHTML && isKnotted(sent, most):
		return "", errTangled
	}
	kept := noteText
	if checklists {
		kept = taskText
	}
	kept.most = most
	stored, err := kept.read(sent, isHTML)
	isEmpty := strings.Trim(sent, blanks) == ""
	switch {
	case errors.Is(err, errTooLong) && mostGrowth*size < mostText:
		return "", errTangled // what is long is not what the person wrote
	case err != nil:
		return "", err
	case len(stored) > max(alwaysStored, mostGrowth*size):
		return "", errTangled
	case !isEmpty && !shows(stored) && (stored == "" || shows(sent)):
		return "", errNothing
	}
	return stored, nil
}

// richText is what a field of formatted text takes.
type richText struct {
	policy   *bluemonday.Policy
	markdown goldmark.Markdown
	// most is how many nodes a text may be read into.
	most int
}

func (k richText) read(sent string, isHTML bool) (string, error) {
	if isHTML {
		return k.settled(asPasted(sent))
	}
	var written strings.Builder
	if err := k.markdown.Convert([]byte(sent), &written); err != nil {
		return "", errTangled
	}
	stored, err := k.settled(written.String())
	if err != nil || shows(stored) || strings.Trim(sent, blanks) == "" {
		return stored, err
	}
	// To Markdown "-" is a list with nothing in it, and "#" a title: to who wrote them they are text.
	return k.settled("<p>" + html.EscapeString(sent) + "</p>")
}

// settled reads the text until nothing changes. So a text that is opened and saved stays the same,
// and the sanitiser has the last word on what the rest of this code writes.
func (k richText) settled(text string) (string, error) {
	for range mostReadings {
		if strings.Count(text, "<") > mostTags {
			return "", errTangled
		}
		sanitised := k.policy.Sanitize(text)
		// What is stored may be smaller than what was sent, and has to pass again by itself (W42).
		if nodesIn(sanitised) > min(k.most, nodesFor(len(text))) {
			return "", errTangled
		}
		read, err := arranged(sanitised)
		if err != nil {
			return "", err
		}
		if read == text {
			return text, nil
		}
		text = read
	}
	return "", errTangled
}

// shows is whether there is anything to see in a text.
func shows(text string) bool {
	read := html.NewTokenizer(strings.NewReader(text))
	for kind := read.Next(); kind != html.ErrorToken; kind = read.Next() {
		switch kind {
		case html.TextToken:
			if strings.Trim(string(read.Text()), blanks) != "" {
				return true
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			if name, _ := read.TagName(); slices.Contains(shown, atom.Lookup(name)) {
				return true
			}
		}
	}
	return false
}

var shown = []atom.Atom{atom.Img, atom.Hr, atom.Input, atom.Svg, atom.Iframe, atom.Object, atom.Embed, atom.Video, atom.Audio}

var (
	noteText = richText{policy: keptHTML(), markdown: newMarkdown()}
	taskText = richText{policy: withChecklists(keptHTML()), markdown: newMarkdown(boxes{})}
)

// keptHTML are the elements and the attributes Relaticle keeps, with the names arranged changes.
// style is not among them (W10).
func keptHTML() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "h1", "h2", "h3", "h4", "h5", "h6", "strong", "b", "em", "i", "s", "strike", "del", "u", "mark",
		"sub", "sup", "small", "ul", "ol", "li", "blockquote", "pre", "code", "hr", "table", "tr", "th", "td", "a", "img", "details", "summary", "div")
	// A link or an image without its address is left to arranged: the sanitiser would take the
	// closing tag of the next link for that of the one it dropped.
	p.AllowNoAttrs().OnElements("a", "img")
	p.SkipElementsContent("svg")
	p.AllowElementsContent("noscript")

	number := regexp.MustCompile(`^\d{1,5}$`)
	p.AllowAttrs("href").OnElements("a")
	p.AllowAttrs("target").Matching(regexp.MustCompile(`^_blank$`)).OnElements("a")
	p.AllowAttrs("rel").Matching(bluemonday.SpaceSeparatedTokens).OnElements("a")
	p.AllowAttrs("src", "alt", "title").OnElements("img")
	// The file of the CRM that a picture is (rich_text_files.go).
	p.AllowAttrs("data-id").Matching(regexp.MustCompile(`^[\w-]{1,64}$`)).OnElements("img")
	p.AllowAttrs("width", "height").Matching(number).OnElements("img")
	p.AllowAttrs("loading").Matching(regexp.MustCompile(`^(?:lazy|eager)$`)).OnElements("img")
	p.AllowAttrs("start").Matching(regexp.MustCompile(`^-?\d{1,9}$`)).OnElements("ol")
	p.AllowAttrs("colspan", "rowspan").Matching(number).OnElements("td", "th")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^language-[\w+#.-]+$`)).OnElements("code")

	p.RequireParseableURLs(true)
	p.AllowRelativeURLs(true)
	p.AllowURLSchemes("http", "https", "mailto", "tel", "ftp")
	p.AllowURLSchemeWithCustomPolicy("data", isPicture)
	return p
}

func withChecklists(p *bluemonday.Policy) *bluemonday.Policy {
	p.AllowAttrs("data-type").Matching(regexp.MustCompile(`^` + checklist + `$`)).OnElements("ul")
	p.AllowAttrs("data-type").Matching(regexp.MustCompile(`^` + checklistEntry + `$`)).OnElements("li")
	p.AllowAttrs("data-checked").Matching(regexp.MustCompile(`^(?:true|false)$`)).OnElements("li")
	return p
}

var picture = regexp.MustCompile(`^image/(?:png|jpeg|gif|webp);base64,[A-Za-z0-9+/]+={0,2}$`)

// isPicture is the image written inside its address. The sanitiser's own AllowDataURIImages takes
// svg too, which can hold a script.
func isPicture(address *url.URL) bool {
	return address.RawQuery == "" && address.Fragment == "" && picture.MatchString(address.Opaque)
}
