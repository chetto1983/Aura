package web

import (
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// readability keeps the one block that looks like an article, and drops the rest. On a front page, or a
// company's site made of boxes, the rest is the page: of 29 pages measured on 2026-12-30, nine kept under half
// of their text, down to 45 characters of 5,913, and none of the nine was an article. Where a page does not say
// it is one, less than half is read as too little and the whole page is taken.
const wholePageUnder = 0.5

// notContent is what a page carries that a person does not read as its text.
var notContent = []string{"script", "style", "noscript", "template", "svg", "iframe", "nav", "head"}

// wholeUnlessKept returns the page without its notContent parts, or nil when kept, the block readability chose,
// already has most of its text or the page calls itself an article.
func wholeUnlessKept(doc, kept *html.Node) *html.Node {
	if saysArticle(doc) {
		return nil
	}
	prune(doc)
	if kept != nil && float64(runesOf(kept)) >= wholePageUnder*float64(runesOf(doc)) {
		return nil
	}
	return doc
}

func saysArticle(n *html.Node) bool {
	if n.Type == html.ElementNode && n.Data == "meta" && attr(n, "property") == "og:type" {
		return strings.EqualFold(strings.TrimSpace(attr(n, "content")), "article")
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if saysArticle(c) {
			return true
		}
	}
	return false
}

func prune(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.CommentNode || c.Type == html.ElementNode && (slices.Contains(notContent, c.Data) || hidden(c)) {
			n.RemoveChild(c)
		} else {
			prune(c)
		}
		c = next
	}
}

// hidden is text a person does not see: it is not the page's, and is where a page would talk to a model.
func hidden(n *html.Node) bool {
	if n.Data == "dialog" && !slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == "open" }) {
		return true
	}
	return slices.ContainsFunc(n.Attr, func(a html.Attribute) bool {
		switch a.Key {
		case "hidden":
			return true
		case "aria-hidden":
			return a.Val == "true"
		case "style":
			style := strings.ReplaceAll(strings.ToLower(a.Val), " ", "")
			return strings.Contains(style, "display:none") || strings.Contains(style, "visibility:hidden")
		case "class":
			return hiddenByClass(strings.Fields(a.Val))
		}
		return false
	})
}

// hiddenByClass knows the two common names, Bootstrap's d-none and Tailwind's hidden, unless another class shows
// the element again on a wider screen (d-lg-flex, md:block). One city's page has a d-none box of 50,000 characters.
func hiddenByClass(classes []string) bool {
	hides := func(c string) bool { return c == "d-none" || c == "hidden" }
	showsAgain := func(c string) bool { return c != "d-none" && strings.HasPrefix(c, "d-") || strings.Contains(c, ":") }
	return slices.ContainsFunc(classes, hides) && !slices.ContainsFunc(classes, showsAgain)
}

// absoluteLinks does for the whole page what readability does for its block: a link to a place in the page stays
// as it is, and a script's link is its text alone.
func absoluteLinks(n *html.Node, base *url.URL) {
	if n.Type == html.ElementNode && n.Data == "a" {
		resolveLink(n, base)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		absoluteLinks(c, base)
	}
}

func resolveLink(link *html.Node, base *url.URL) {
	href := strings.TrimSpace(attr(link, "href"))
	ref, err := url.Parse(href)
	if err != nil || href == "" || href[0] == '#' {
		return
	}
	if ref.Scheme == "javascript" {
		link.Data, link.DataAtom, link.Attr = "span", atom.Span, nil
		return
	}
	for i := range link.Attr {
		if link.Attr[i].Key == "href" {
			link.Attr[i].Val = base.ResolveReference(ref).String()
		}
	}
}

func runesOf(n *html.Node) int {
	count := 0
	if n.Type == html.TextNode {
		count = utf8.RuneCountInString(strings.Join(strings.Fields(n.Data), " "))
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		count += runesOf(c)
	}
	return count
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
