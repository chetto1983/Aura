package crm

import (
	"context"
	"regexp"
	"strings"
)

// A small text can ask for a great deal of work or of memory: these are read before it is done.
const (
	// mostText is for what is sent and for what is stored, so that whatever is stored can be opened,
	// changed and saved (W42). A list answers 25 records with their whole texts, and answers them twice, as
	// text and as JSON: a page of the longest is some 20 MB, and with longer ones nobody would open it (W55).
	mostText = 200_000
	// A text is stored in ten times its size at most, unless it is small: "-" is a list of one
	// entry, and the entry of a checklist takes a hundred characters whatever is in it.
	mostGrowth   = 10
	alwaysStored = 100_000
	mostTags     = 100_000
	mostLines    = 100_000
	// mostNodes is what a text may be read into, about 50 MB.
	mostNodes = 400_000
	// mostCells are those of all the tables of a text: goldmark gives every row the cells of the first.
	// A small text has fewer, for nodesIn counts five for a cell at least.
	mostCells = 50_000
	mostMarks = 50_000
	// goldmark takes a time that grows with the square of the marks in one paragraph: a megabyte of
	// "*a_" is minutes. It stops at 5,000 of them in one, or as much work in several.
	mostMarkdownWork = 5000 * 5000
)

var emptyLine = regexp.MustCompile(`\n[ \t\r]*\n`)

// isKnotted tells whether a Markdown text asks for too much before it is read, or would be more than most
// nodes for its tables alone.
func isKnotted(markdown string, most int) bool {
	if strings.Count(markdown, "\n") > mostLines || strings.Count(markdown, "<")+strings.Count(markdown, "`") > mostTags {
		return true
	}
	work, cells := 0, 0
	for _, paragraph := range emptyLine.Split(markdown, -1) {
		marks := strings.Count(paragraph, "*") + strings.Count(paragraph, "_") + strings.Count(paragraph, "[")
		work += marks * marks
		cells += cellsIn(paragraph)
		if work > mostMarkdownWork || cells > min(mostCells, most/5) {
			return true
		}
	}
	return areTooMany(markdown)
}

// areTooMany says it of the marks that begin a quote or the entry of a list: a hundred on one line, or
// more than mostMarks in all. Each is a block for goldmark, and one more for each line below it.
func areTooMany(markdown string) bool {
	marks := 0
	for line := range strings.Lines(markdown) {
		ofLine := 0
		for mark := blockMark.FindString(line); mark != ""; mark = blockMark.FindString(line) {
			line = line[len(mark):]
			if ofLine++; ofLine == 100 {
				return true
			}
		}
		marks += ofLine
	}
	return marks > mostMarks
}

// blockMark begins a quote or the entry of a list.
var blockMark = regexp.MustCompile(`^[ \t]*(?:>|(?:[-+*]|\d{1,9}[.)])(?:[ \t]|\r?\n|$))`)

// cellsIn is how many cells a paragraph has at most, if it is a table.
func cellsIn(paragraph string) int {
	lines, widest := 0, 0
	for line := range strings.Lines(paragraph) {
		lines++
		widest = max(widest, strings.Count(line, "|"))
	}
	return lines * widest
}

// largeText is the size past which a text waits for the one before it (W44, W50): so the most memory taken
// is that of one, whatever is sent together, and what does not wait is too small to add up.
const largeText = 8 << 10

// nodesFor is how many nodes a text of that size may be read into. A small one has what the densest that
// people write needs, a table of one letter in each cell: four for each byte.
func nodesFor(size int) int {
	if size <= largeText {
		return 4 * largeText
	}
	return mostNodes
}

var largeTexts = make(chan struct{}, 1)

// readRichText is storedRichText, one large text at a time. It is not for inside a transaction, which
// would hold its connection while it waits.
func readRichText(ctx context.Context, sent string, checklists bool) (string, error) {
	if len(sent) > largeText {
		select {
		case largeTexts <- struct{}{}:
			defer func() { <-largeTexts }()
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return storedRichText(sent, checklists)
}

// limitedText is a text that refuses to grow past mostText.
type limitedText struct{ written strings.Builder }

func (t *limitedText) Write(more []byte) (int, error) {
	if t.written.Len()+len(more) > mostText {
		return 0, errTooLong
	}
	return t.written.Write(more)
}
