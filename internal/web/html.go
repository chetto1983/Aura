package web

import (
	"bytes"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	readability "codeberg.org/readeck/go-readability/v2"
	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"golang.org/x/net/html"
)

// lowContentRunes is the PRD threshold below which readable text is flagged
// low_content (D-22) — a warning, NOT an error.
const lowContentRunes = 250

// citationAnchorRe matches a STRUCTURAL markdown link whose target is an intra-page
// citation fragment (#cite_note-* / #cite_ref-*), e.g. `[\[1\]](#cite_note-1)`. These
// are wiki citation superscripts that convert to noise; the link form is structural
// (not natural-language prose), so a regex over it is safe.
var citationAnchorRe = regexp.MustCompile(`\[(?:[^\[\]\\]|\\.)*\]\(#cite_(?:note|ref)[^)]*\)`)

// headingRe matches a markdown heading; its groups are the hashes and the text.
var headingRe = regexp.MustCompile(`(?m)^(#{1,6})[ \t]+(.*)$`)

// referencesTitles are the section words, lower case, whose section is the citations bulk and is dropped.
var referencesTitles = []string{"references", "notes", "citations", "bibliography"}

// converterCommentRe matches the `<!--THE END-->` HTML-comment artifact the
// markdown converter emits around list boundaries; it is noise, never content.
var converterCommentRe = regexp.MustCompile(`(?m)^\s*<!--THE END-->\s*$`)

// wikiBoilerplateRe matches the leading "From Wikipedia, the free encyclopedia"
// banner line readability leaves at the top of a wiki article.
var wikiBoilerplateRe = regexp.MustCompile(`(?im)^\s*From Wikipedia, the free encyclopedia\s*$`)

// ExtractMarkdown turns already-fetched, size-gated HTML bytes into clean markdown
// with its links in it, absolute. It NEVER fetches — readability.FromReader runs on
// the bytes the hardened transport already pulled, so the SSRF gate is never
// bypassed (the self-fetching readability entry point is forbidden, T-07-22).
// pageURL anchors relative link resolution (D-19). title is art.Title() only (no
// byline/excerpt/site/time, D-18). Readable text shorter than lowContentRunes
// returns markdown with warning=WarningLowContent and a nil error (D-22), unless the
// page is a JavaScript shell with nothing to read: that is javascript_required.
func ExtractMarkdown(body []byte, pageURL *url.URL) (title, markdown, warning string, err error) {
	title, markdown, warning, err = extractReadable(body, pageURL)
	if err == nil && warning == WarningLowContent && isJavaScriptShell(body) {
		return "", "", "", errJavaScriptRequired()
	}
	return title, markdown, warning, err
}

func extractReadable(body []byte, pageURL *url.URL) (title, markdown, warning string, err error) {
	art, perr := readability.FromReader(bytes.NewReader(body), pageURL)
	if perr != nil {
		return "", "", "", &WebError{Code: CodeExtractionFailed, Message: "could not extract readable content"}
	}
	title = art.Title()

	content := art.Node
	if doc, pErr := html.Parse(bytes.NewReader(body)); pErr == nil {
		if whole := wholeUnlessKept(doc, art.Node); whole != nil {
			absoluteLinks(whole, pageURL)
			content = whole
		}
	}
	if content == nil {
		return title, "", WarningLowContent, nil
	}

	dropReflists(content)
	describeImages(content)
	md, cErr := convertNode(content)
	if cErr != nil {
		return "", "", "", &WebError{Code: CodeExtractionFailed, Message: "could not render readable content"}
	}
	md = cleanMarkdown(md)

	// Re-evaluate low_content AFTER cleanup so a page that becomes thin once the
	// citation/references noise is stripped is correctly flagged (D-22).
	if utf8.RuneCountInString(strings.TrimSpace(md)) < lowContentRunes {
		warning = WarningLowContent
	}
	return title, md, warning, nil
}

// cleanMarkdown post-processes the converted markdown to match a cleaner web_fetch
// payload (Gate-3 2026-06-02): it strips inline #cite_note/#cite_ref citation anchors,
// the leading "From Wikipedia" boilerplate, and drops the references/notes section.
// All patterns are STRUCTURAL markdown forms, never natural-language prose.
func cleanMarkdown(md string) string {
	md = wikiBoilerplateRe.ReplaceAllString(md, "")
	md = citationAnchorRe.ReplaceAllString(md, "")
	md = withoutReferences(md)
	md = converterCommentRe.ReplaceAllString(md, "")
	return strings.TrimSpace(md)
}

// withoutReferences drops each references section, up to the next heading of its
// level or above: a page can go on after its "Notes".
func withoutReferences(md string) string {
	var kept strings.Builder
	from, dropped := 0, 0 // dropped is the level of the section being left out, 0 for none
	for _, h := range headingRe.FindAllStringSubmatchIndex(md, -1) {
		level := h[3] - h[2]
		if dropped > 0 && level > dropped {
			continue
		}
		if slices.Contains(referencesTitles, strings.ToLower(strings.TrimSpace(md[h[4]:h[5]]))) {
			if dropped == 0 {
				kept.WriteString(md[from:h[0]])
			}
			dropped = level
		} else if dropped > 0 {
			from, dropped = h[0], 0
		}
	}
	if dropped == 0 {
		kept.WriteString(md[from:])
	}
	return kept.String()
}

// dropReflists removes a wiki's list of citations, known by its items' cite_note ids: readability can drop
// the heading above it. Until 2026-12-30 it was known in the markdown by its padded numbers (01.), which the
// converter gives to every list of ten items or more, and a page was cut at its first long list.
func dropReflists(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode && c.Data == "ol" && isReflist(c) {
			n.RemoveChild(c)
		} else {
			dropReflists(c)
		}
		c = next
	}
}

func isReflist(list *html.Node) bool {
	for c := list.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "li" {
			return strings.HasPrefix(attr(c, "id"), "cite_note")
		}
	}
	return false
}

// convertNode renders the readability node tree to markdown. ConvertNode consumes
// the *html.Node directly; on the rare chance it chokes, fall back to a RenderHTML
// round-trip through ConvertString (A2 fallback).
func convertNode(node *html.Node) (string, error) {
	if b, err := htmltomarkdown.ConvertNode(node); err == nil {
		return string(b), nil
	}
	var buf bytes.Buffer
	if rErr := html.Render(&buf, node); rErr != nil {
		return "", rErr
	}
	return htmltomarkdown.ConvertString(buf.String())
}

// describeImages puts each picture's description in its place. Its address is dropped: a model cannot see a
// picture by it, and on a shop's page the addresses were more than half of the text it read (lab VM,
// 2026-12-30: 12,766 of 19,774 characters).
func describeImages(n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		describeImages(c)
	}
	if n.Type != html.ElementNode || n.Data != "img" {
		return
	}
	alt := ""
	for _, a := range n.Attr {
		if a.Key == "alt" {
			alt = strings.Join(strings.Fields(a.Val), " ")
		}
	}
	n.Type, n.Data, n.DataAtom, n.Attr = html.TextNode, "", 0, nil
	if alt != "" {
		n.Data = "(image: " + alt + ")"
	}
}
