package crm

import (
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// A small text can ask for a great deal of work or of memory: these are read before it is done.
const (
	// mostSent is for a text as a person writes it. One already stored is taken back as long as it is.
	mostSent   = 1 << 20
	mostStored = 2 << 20
	// A text is stored in ten times its size at most, unless it is small: "-" is a list of one
	// entry, and the entry of a checklist takes a hundred characters whatever is in it.
	mostGrowth   = 10
	alwaysStored = 100_000
	mostTags     = 100_000
	mostLines    = 100_000
	// mostNodes is what a text may be read into, about 50 MB.
	mostNodes = 400_000
	// mostCells are those of all the tables of a text: goldmark gives every row the cells of the first.
	mostCells = 50_000
	// goldmark takes a time that grows with the square of the marks in one paragraph: a megabyte of
	// "*a_" is minutes. It stops at 5,000 of them in one, or as much work in several.
	mostMarkdownWork = 5000 * 5000
)

var (
	emptyLine = regexp.MustCompile(`\n[ \t\r]*\n`)
	// Quotes and lists a hundred deep, on one line.
	tooDeep = regexp.MustCompile(`(?m)^(?:[ \t]*(?:>|(?:[-+*]|\d{1,9}[.)])[ \t])){100}`)
)

func isKnotted(markdown string) bool {
	if strings.Count(markdown, "\n") > mostLines || strings.Count(markdown, "<")+strings.Count(markdown, "`") > mostTags {
		return true
	}
	work, cells := 0, 0
	for _, paragraph := range emptyLine.Split(markdown, -1) {
		marks := strings.Count(paragraph, "*") + strings.Count(paragraph, "_") + strings.Count(paragraph, "[")
		work += marks * marks
		cells += cellsIn(paragraph)
		if work > mostMarkdownWork || cells > mostCells {
			return true
		}
	}
	return tooDeep.MatchString(markdown)
}

// cellsIn is how many cells a paragraph has at most, if it is a table.
func cellsIn(paragraph string) int {
	lines, widest := 0, 0
	for line := range strings.Lines(paragraph) {
		lines++
		widest = max(widest, strings.Count(line, "|"))
	}
	return lines * widest
}

// carriedOn are the elements that a browser opens again in each block after the one they were left
// open in. This is what makes much out of little: ten of them left open are ten more in every
// paragraph that follows.
var carriedOn = []atom.Atom{atom.A, atom.B, atom.Code, atom.Em, atom.I, atom.S, atom.Small, atom.Strike, atom.Strong, atom.U}

// nodesIn is how many nodes the parser will make of a sanitised text, at most; it stops counting past
// mostNodes.
func nodesIn(sanitised string) int {
	nodes, carried := 0, 0
	var open []atom.Atom
	held, within := map[atom.Atom]int{}, map[atom.Atom]int{}
	read := html.NewTokenizer(strings.NewReader(sanitised))
	for kind := read.Next(); kind != html.ErrorToken && nodes <= mostNodes; kind = read.Next() {
		nodes += 1 + carried
		if kind != html.StartTagToken && kind != html.EndTagToken {
			continue
		}
		written, _ := read.TagName()
		name := atom.Lookup(written)
		isCarried := slices.Contains(carriedOn, name)
		switch {
		case kind == html.EndTagToken && within[name] == 0:
		case kind == html.EndTagToken && open[len(open)-1] == name:
			open = open[:len(open)-1]
			within[name]--
			if isCarried && held[name] > 0 {
				held[name]--
				carried--
			}
		case kind == html.EndTagToken:
			// Closed in the wrong order: the parser makes copies, and may carry on all of these.
			nodes += 32
			for closed := atom.Atom(0); closed != name; {
				closed = open[len(open)-1]
				open = open[:len(open)-1]
				within[closed]--
			}
		case name != atom.Br && name != atom.Hr && name != atom.Img:
			if name == atom.A && held[name] > 0 {
				nodes += 32 // it closes the one before, in whatever order
			}
			if name == atom.Tr || name == atom.Td || name == atom.Th {
				nodes += 2 // the body and the row it comes with
			}
			open = append(open, name)
			within[name]++
			// Of those alike the parser carries on three. Only these two have attributes, and differ.
			if isCarried && (held[name] < 3 || name == atom.A || name == atom.Code) {
				held[name]++
				carried++
			}
		}
	}
	return nodes
}

// limitedText is a text that refuses to grow past mostStored.
type limitedText struct{ written strings.Builder }

func (t *limitedText) Write(more []byte) (int, error) {
	if t.written.Len()+len(more) > mostStored {
		return 0, errTangled
	}
	return t.written.Write(more)
}

// hasGrown is an answer too large for what was sent.
func hasGrown(sent, stored string) bool {
	return len(stored) > alwaysStored && len(stored) > mostGrowth*len(sent)
}
