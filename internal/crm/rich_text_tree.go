package crm

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The data-type of a checklist and of its entries, as Relaticle's editor writes them.
const (
	checklist      = "taskList"
	checklistEntry = "taskItem"
)

// blanks are what HTML takes for one, a hard blank not among them.
const blanks = " \t\n\r\f"

var renamed = map[atom.Atom]atom.Atom{atom.B: atom.Strong, atom.I: atom.Em, atom.Del: atom.S, atom.Strike: atom.S}

var blocks = []atom.Atom{
	atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Ul, atom.Ol, atom.Li, atom.Blockquote, atom.Pre, atom.Hr,
	atom.Table, atom.Tbody, atom.Tr, atom.Td, atom.Th, atom.Details, atom.Summary,
}

// asRelaticle rewrites what the renderer spells otherwise: <br/>, and the characters as PHP writes
// them, which a search reads (readable, in search.go). It touches nothing else, because every other
// > and & of a text is written &gt; and &amp;.
var asRelaticle = strings.NewReplacer("/>", ">", "&#34;", "&quot;", "&#39;", "&#039;", "&#13;", "\n")

// arranged puts sanitised HTML in Relaticle's form: every tag closed and in its place, one name for
// bold, italic and strike, no blanks between blocks, the boxes of a checklist. The sanitiser reads
// tag by tag and does none of it.
func arranged(sanitised string) (string, error) {
	nodes, err := html.ParseFragment(strings.NewReader(sanitised), element(atom.Body))
	if err != nil {
		return "", err
	}
	root := &html.Node{Type: html.DocumentNode}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	arrange(root, false)
	// A text that began loose would be taken for Markdown when it is saved again.
	if first := root.FirstChild; first != nil && first.Type == html.TextNode {
		intoParagraph(first)
	}
	var written strings.Builder
	if err := html.Render(&written, root); err != nil {
		return "", err
	}
	return asRelaticle.Replace(written.String()), nil
}

// arrange goes through the elements below parent. In a pre every blank counts.
func arrange(parent *html.Node, inPre bool) {
	var next *html.Node
	for n := parent.FirstChild; n != nil; n = next {
		next = n.NextSibling
		if n.Type == html.TextNode {
			if !inPre {
				trim(n)
			}
			continue
		}
		if name, ok := renamed[n.DataAtom]; ok {
			n.DataAtom, n.Data = name, name.String()
		}
		arrange(n, inPre || n.DataAtom == atom.Pre)
		switch n.DataAtom {
		case atom.Img:
			if attribute(n, "src") == "" {
				parent.RemoveChild(n)
			}
		case atom.A:
			// The sanitiser lets an address data: through for the images, and cannot tell a link.
			if address := attribute(n, "href"); address == "" || strings.HasPrefix(address, "data:") {
				for n.FirstChild != nil {
					moveBefore(n.FirstChild, n)
				}
				parent.RemoveChild(n)
			}
		case atom.Li:
			if attribute(parent, "data-type") == checklist {
				intoEntry(n)
			} else {
				n.Attr = nil
			}
		}
	}
}

// trim takes away the blanks of a text beside a block, which nobody sees, and those after a break.
func trim(n *html.Node) {
	inBlock := n.Parent.Type == html.DocumentNode || isBlock(n.Parent)
	previous, next := n.PrevSibling, n.NextSibling
	if strings.Trim(n.Data, blanks) == "" && inBlock && (previous == nil || next == nil) {
		n.Data = ""
	}
	if previous != nil && (isBlock(previous) || previous.DataAtom == atom.Br) {
		n.Data = strings.TrimLeft(n.Data, blanks)
	}
	if next != nil && isBlock(next) {
		n.Data = strings.TrimRight(n.Data, blanks)
	}
	if n.Data == "" {
		n.Parent.RemoveChild(n)
	}
}

// intoEntry writes an entry of a checklist as Relaticle's editor does: its box, then its paragraphs.
func intoEntry(entry *html.Node) {
	box := element(atom.Input, html.Attribute{Key: "type", Val: "checkbox"})
	checked := "false"
	if attribute(entry, "data-checked") == "true" {
		checked = "true"
		box.Attr = append(box.Attr, html.Attribute{Key: "checked", Val: "checked"})
	}
	entry.Attr = []html.Attribute{{Key: "data-checked", Val: checked}, {Key: "data-type", Val: checklistEntry}}

	written := element(atom.Div)
	for n := entry.FirstChild; n != nil; n = entry.FirstChild {
		entry.RemoveChild(n)
		written.AppendChild(n)
	}
	for n := written.FirstChild; n != nil; n = n.NextSibling {
		if !hasBlock(n) {
			n = intoParagraph(n)
		}
	}
	if written.FirstChild == nil {
		written.AppendChild(element(atom.P))
	}
	label := element(atom.Label)
	label.AppendChild(box)
	label.AppendChild(element(atom.Span))
	entry.AppendChild(label)
	entry.AppendChild(written)
}

// intoParagraph puts n and what follows it, up to the next block, in a paragraph.
func intoParagraph(n *html.Node) *html.Node {
	paragraph := element(atom.P)
	n.Parent.InsertBefore(paragraph, n)
	for n := paragraph.NextSibling; n != nil && !hasBlock(n); n = paragraph.NextSibling {
		n.Parent.RemoveChild(n)
		paragraph.AppendChild(n)
	}
	return paragraph
}

func moveBefore(n, place *html.Node) {
	n.Parent.RemoveChild(n)
	place.Parent.InsertBefore(n, place)
}

func element(name atom.Atom, attributes ...html.Attribute) *html.Node {
	return &html.Node{Type: html.ElementNode, DataAtom: name, Data: name.String(), Attr: attributes}
}

func attribute(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

func isBlock(n *html.Node) bool { return slices.Contains(blocks, n.DataAtom) }

// hasBlock is a block, or an element with one somewhere inside.
func hasBlock(n *html.Node) bool {
	if isBlock(n) {
		return true
	}
	for child := range n.ChildNodes() {
		if hasBlock(child) {
			return true
		}
	}
	return false
}
