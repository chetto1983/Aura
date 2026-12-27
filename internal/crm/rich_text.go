package crm

import (
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
)

var (
	errUnstorable = errors.New("contiene un carattere che non si può scrivere")
	errTangled    = errors.New("ha una formattazione troppo complicata: scrivilo in modo più semplice")
)

// beginsWithTag tells HTML from Markdown. "< 5 pezzi" and "<https://acme.com>" begin with no tag.
var beginsWithTag = regexp.MustCompile(`(?i)^\s*<(?:/?[a-z][a-z0-9-]*[\s/>]|!--|!doctype\b|\?xml\b)`)

const (
	// mostTags keeps the answer to a megabyte of them under a second.
	mostTags = 100_000
	// mostReadings is how many times a text is read before it is given up. Two are enough for nearly
	// every text, and the fuzz test met none that needs four.
	mostReadings = 10
)

// storedRichText writes a note or a description as it is kept: HTML when the text begins with a
// tag, Markdown otherwise, and of either only what cannot harm who opens it. checklists is for the
// field of a task, the one that keeps them.
//
// It reads its own answer until nothing changes. So a text that is opened and saved stays the same,
// and the sanitiser has the last word on what the rest of this code writes.
func storedRichText(text string, checklists bool) (string, error) {
	if !storable(text) {
		return "", errUnstorable
	}
	kept := noteText
	if checklists {
		kept = taskText
	}
	text = strings.ToValidUTF8(text, "\uFFFD")
	if !beginsWithTag.MatchString(text) {
		if isKnotted(text) {
			return "", errTangled
		}
		var written strings.Builder
		if err := kept.markdown.Convert([]byte(text), &written); err != nil {
			return "", errTangled
		}
		text = written.String()
	}
	if strings.Count(text, "<") > mostTags {
		return "", errTangled
	}
	for range mostReadings {
		read, err := arranged(kept.policy.Sanitize(text))
		if err != nil {
			return "", errTangled
		}
		if read == text {
			return text, nil
		}
		text = read
	}
	return "", errTangled
}

// richText is what a field of formatted text takes.
type richText struct {
	policy   *bluemonday.Policy
	markdown goldmark.Markdown
}

var (
	noteText = richText{keptHTML(), newMarkdown()}
	taskText = richText{withChecklists(keptHTML()), newMarkdown(boxes{})}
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
	p.AllowElementsContent("noscript", "title")

	number := regexp.MustCompile(`^\d{1,5}$`)
	p.AllowAttrs("href").OnElements("a")
	p.AllowAttrs("target").Matching(regexp.MustCompile(`^_blank$`)).OnElements("a")
	p.AllowAttrs("rel").Matching(bluemonday.SpaceSeparatedTokens).OnElements("a")
	p.AllowAttrs("src", "alt", "title").OnElements("img")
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
