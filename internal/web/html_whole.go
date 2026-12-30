package web

import (
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// readability keeps the one block that looks like an article, and drops the rest. On a front page, or a
// company's site made of boxes, the rest is the page: of 29 pages measured on 2026-12-30, nine kept under half
// of their text, down to 168 characters of 7,655, and none of the nine was an article. Where a page does not say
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
	return slices.ContainsFunc(n.Attr, func(a html.Attribute) bool {
		return a.Key == "hidden" || a.Key == "aria-hidden" && a.Val == "true" ||
			a.Key == "style" && strings.Contains(strings.ReplaceAll(strings.ToLower(a.Val), " ", ""), "display:none")
	})
}

// absoluteLinks does for the whole page what readability does for its block.
func absoluteLinks(n *html.Node, base *url.URL) {
	if n.Type == html.ElementNode && n.Data == "a" {
		for i, a := range n.Attr {
			if ref, err := url.Parse(strings.TrimSpace(a.Val)); a.Key == "href" && err == nil {
				n.Attr[i].Val = base.ResolveReference(ref).String()
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		absoluteLinks(c, base)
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
