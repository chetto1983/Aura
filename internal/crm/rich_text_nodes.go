package crm

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// carriedOn are the elements that a browser opens again in each block after the one they were left
// open in. This is what makes much out of little: ten of them left open are ten more in every
// paragraph that follows.
var carriedOn = [...]atom.Atom{atom.A, atom.B, atom.Code, atom.Em, atom.I, atom.S, atom.Small, atom.Strike, atom.Strong, atom.U}

// carried counts each of them, those left open beside those that are.
type carried [len(carriedOn)]int

func (c *carried) atLeast(other carried) {
	for i := range c {
		c[i] = max(c[i], other[i])
	}
}

// sum is how many the parser opens again. Of those alike it carries on one link, and three of the others
// but code, whose class makes each another.
func (c *carried) sum() int {
	total := 0
	for i, count := range c {
		switch carriedOn[i] {
		case atom.A:
			total += min(count, 1)
		case atom.Code:
			total += count
		default:
			total += min(count, 3)
		}
	}
	return total
}

func (c *carried) opened(name atom.Atom) {
	if i := slices.Index(carriedOn[:], name); i >= 0 {
		c[i]++
	}
}

func (c *carried) closed(name atom.Atom) {
	if i := slices.Index(carriedOn[:], name); i >= 0 {
		c[i] = max(c[i]-1, 0)
	}
}

// nodeCount follows a text tag by tag, as the parser will, and never counts less than it makes. Where
// a tag is not where it belongs it does not know what the parser does, and supposes the worst.
type nodeCount struct {
	nodes  int
	open   []atom.Atom
	within map[atom.Atom]int
	held   carried
	// outside is what was held outside the cells that are open. The parser puts it aside in a cell, and
	// takes it up again after it, whatever was closed inside. cells are the outside of each cell's own.
	outside carried
	cells   []carried
	// isAstray is that a tag was not in its place: from then on no cell is known to be over.
	isAstray bool
}

// nodesIn is how many nodes the parser will make of a sanitised text, at most; it stops counting past
// mostNodes.
func nodesIn(sanitised string) int {
	count := nodeCount{within: map[atom.Atom]int{}}
	read := html.NewTokenizer(strings.NewReader(sanitised))
	for kind := read.Next(); kind != html.ErrorToken && count.nodes <= mostNodes; kind = read.Next() {
		count.nodes += 1 + count.held.sum()
		if kind != html.StartTagToken && kind != html.EndTagToken {
			continue
		}
		written, _ := read.TagName()
		if name := atom.Lookup(written); kind == html.EndTagToken {
			count.end(name)
		} else if name != atom.Br && name != atom.Hr && name != atom.Img {
			count.start(name)
		}
		// Any of these may end a cell.
		if name := atom.Lookup(written); isOfTable(name) {
			count.held.atLeast(count.outside)
		}
	}
	return count.nodes
}

func isOfTable(name atom.Atom) bool {
	return name == atom.Table || name == atom.Tr || isCell(name)
}

func isCell(name atom.Atom) bool { return name == atom.Td || name == atom.Th }

func (c *nodeCount) start(name atom.Atom) {
	parent := atom.Atom(0)
	if len(c.open) > 0 {
		parent = c.open[len(c.open)-1]
	}
	switch {
	case isCell(name):
		c.isAstray = c.isAstray || parent != atom.Tr
		c.nodes += 2 // the body and the row it may come with
		c.cells = append(c.cells, c.outside)
		c.outside.atLeast(c.held)
	case name == atom.Tr:
		c.isAstray = c.isAstray || parent != atom.Table
		c.nodes++
	default:
		c.isAstray = c.isAstray || parent == atom.Table || parent == atom.Tr
	}
	// A link closes the one before it.
	switch {
	case name != atom.A || c.held[slices.Index(carriedOn[:], name)] == 0:
	case parent == atom.A && !c.isAstray:
		c.leave()
	default:
		c.nodes += copies
	}
	c.held.opened(name)
	c.open = append(c.open, name)
	c.within[name]++
}

// copies are the most that the parser makes when an element is closed in the wrong order.
const copies = 32

func (c *nodeCount) end(name atom.Atom) {
	if c.within[name] == 0 {
		c.isAstray = true
		return
	}
	if c.open[len(c.open)-1] != name {
		c.isAstray = true
		c.nodes += copies
		// What is closed with it may be carried on, and so is still held.
		for closed := atom.Atom(0); closed != name; {
			closed = c.leave()
		}
		return
	}
	c.leave()
	c.held.closed(name)
}

func (c *nodeCount) leave() atom.Atom {
	name := c.open[len(c.open)-1]
	c.open = c.open[:len(c.open)-1]
	c.within[name]--
	if isCell(name) {
		c.held.atLeast(c.outside)
		if last := len(c.cells) - 1; !c.isAstray {
			c.outside = c.cells[last]
			c.cells = c.cells[:last]
		}
	}
	return name
}
