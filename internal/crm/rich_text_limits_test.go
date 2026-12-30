package crm

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// A long text is kept, and one that asks for minutes or for all the memory is refused before it does.
func TestLongRichText(t *testing.T) {
	t.Parallel()
	const size, most = 1 << 15, 200_000
	leftOpen := `<b><i><u><s><em><strong><small><strike><code><a href="/a">`
	var indented strings.Builder
	for depth := range 300 {
		indented.WriteString(strings.Repeat("  ", depth) + "- a\n")
	}
	kept := map[string]string{
		"plain":                        strings.Repeat("Parola di una nota. ", most/20-1),
		"paragraphs":                   strings.Repeat("**a** [b](https://a.example)\n\n", size/30),
		"bullets":                      strings.Repeat("- a\n", size/4),
		"boxes":                        strings.Repeat("- [ ] chiamare Mario Prova\n", 1000),
		"quotes":                       strings.Repeat(strings.Repeat(">", 90)+"a\n", size/92),
		"code":                         strings.Repeat("`a` ", size/8),
		"angles":                       strings.Repeat("<", 40_000),
		"tags in Markdown":             "a" + strings.Repeat("<a ", size/3),
		"entities":                     strings.Repeat("&#", size/2),
		"a table":                      strings.Repeat("| cella | altra | terza |\n", 5) + strings.Repeat("|--", 3) + "|\n" + strings.Repeat("| uno | due | tre |\n", 3000),
		"one line of a table":          strings.Repeat("|", 20_000) + "\n" + strings.Repeat("|-", 20_000),
		"names of links":               strings.Repeat("[a]: b\n", 4000),
		"blanks":                       strings.Repeat(" ", size),
		"as much HTML as there can be": strings.Repeat("<p>Parlato con <b>Mario</b> del quadro nuovo.</p>\n", most/60),
		"HTML":                         strings.Repeat("<p>a <b>b</b></p>", size/17),
		"a table of HTML":              "<table>" + strings.Repeat("<tr><td>a<td>b", 5000),
		"entries without an end":       "<dl>" + strings.Repeat("<dt>a<dd>b", 10_000),
		"links never closed":           "<p>" + strings.Repeat("<a href=x>", 3000),
		"links closed crosswise":       strings.Repeat(`<p><a href="/x"><b>t</a></b></p>`, 1000),
		"links left to the end":        strings.Repeat(`<p><a href="/x">t</p>`, 1000),
		"bold never closed":            strings.Repeat("<p><b>a", 1000),
		"a thousand unknown tags":      strings.Repeat("<font>", 1000) + "a",
		"closed in the wrong order":    strings.Repeat("<b><p><i></b>", 2000),
		"divs in divs":                 strings.Repeat("<div>a", 400) + strings.Repeat("<p>b</p><b>c</b>", size/16),
		"loose in tables":              strings.Repeat("<table>a", size/8),
		"checklists in checklists":     strings.Repeat(`<ul data-type="taskList"><li>`, 80) + strings.Repeat("<b>a</b>", size/8),
	}
	refused := map[string]string{
		"a wide table":               strings.Repeat("a|", 1000) + "\n" + strings.Repeat("-|", 1000) + "\n" + strings.Repeat("b\n", 50_000),
		"many tables":                strings.Repeat(strings.Repeat("a|", 150)+"\n"+strings.Repeat("-|", 150)+"\n"+strings.Repeat("|\n", 300)+"\n", 160),
		"a wide table in a quote":    "> " + strings.Repeat("a|", 1000) + "\n> " + strings.Repeat("-|", 1000) + "\n" + strings.Repeat("> b\n", 40_000),
		"left open":                  "<p>" + leftOpen + strings.Repeat("<p>a", 20_000),
		"left open, and by a cell":   "<p>" + leftOpen + "<table><tr><td></b></i></u></s></em></strong></small></strike></code></a></table>" + strings.Repeat("<p>a", 20_000),
		"left open around a cell":    inCells(20_000),
		"lists on every line":        strings.Repeat(strings.Repeat("- ", 90)+"a\n", 1000),
		"quoted lists on every line": strings.Repeat(strings.Repeat("> - ", 49)+"a\n", 900),
		"left open, by the thousand": strings.Repeat(leftOpen, 40) + strings.Repeat("<p>a", 5000),
		"a long address left open":   `<p><a href="/` + strings.Repeat("a", 15_000) + `">` + strings.Repeat("<p>a", 1000),
		"kinds of code left open":    `<p><code class="language-a"><code class="language-b"><code class="language-c"><code class="language-d">` + strings.Repeat("<p>a", 4000),
		"empty boxes":                `<ul data-type="taskList">` + strings.Repeat("<li>", 4500),
		"bytes that are no letter":   "|b|c\n-|-|-\n" + strings.Repeat("||\xeb\n\xeb\xeb\n", 2500),
		"angles without number":      strings.Repeat("<", mostTags+1),
		"angles in HTML":             "<p>" + strings.Repeat("<", mostTags),
		"a thousand tags":            strings.Repeat("<b>", 1000) + "a",
		"a thousand divs":            strings.Repeat("<div>", 1000) + "a",
		"a thousand lists":           strings.Repeat("<ul><li>", 1000) + "a",
		"lists in lists, by lines":   indented.String() + strings.Repeat("a\n", 50_000),
		"quotes in quotes":           strings.Repeat(">", size),
		"bullets in bullets":         strings.Repeat("+ ", size/2),
		"numbers in numbers":         strings.Repeat("1. ", size/3),
		"lines without number":       strings.Repeat("\n", mostLines+1) + "a",
		"entries without number":     strings.Repeat("+\n", mostMarks+1),
		"code without number":        strings.Repeat("`a`", mostTags/2+1),
		"brackets":                   strings.Repeat("[", size),
		"links in links":             strings.Repeat("[a](", size/4),
		"images in images":           strings.Repeat("![a](", size/5),
		"images by paragraphs":       strings.Repeat(strings.Repeat("![a](", 2000)+"\n\n", 13),
		"stars and lines":            strings.Repeat("*a_", size/3),
	}
	for name, given := range kept {
		started := time.Now()
		stored, err := storedRichText(given, true)
		t.Logf("%s: %d bytes in, %d stored, %v", name, len(given), len(stored), time.Since(started))
		if found := harm(stored, true); err != nil || found != "" {
			t.Errorf("%s: %s is kept, %v", name, found, err)
		}
		if again, err := storedRichText(stored, true); again != stored || err != nil {
			t.Errorf("%s: it changes when it is saved again, %v", name, err)
		}
	}
	for name, given := range refused {
		started := time.Now()
		stored, err := storedRichText(given, true)
		t.Logf("%s: %d bytes in, refused, %v", name, len(given), time.Since(started))
		if stored != "" || !errors.Is(err, errTangled) {
			t.Errorf("%s: %.60q is kept, %v", name, stored, err)
		}
	}
}

// W42: one limit, for what is sent and for what is stored, so that whatever is stored can be opened,
// changed and saved.
func TestTooLongRichText(t *testing.T) {
	t.Parallel()
	const most = 200_000
	inParagraph := most - len("<p></p>")
	for letter, last := range map[string]int{"a": inParagraph, "'": inParagraph / len("&#039;")} {
		stored, err := storedRichText(strings.Repeat(letter, last), false)
		if len(stored) > most || len(stored) < most-len("&#039;") || err != nil {
			t.Errorf("%d of %q: %d bytes, %v", last, letter, len(stored), err)
		}
		if again, err := storedRichText(stored, false); again != stored || err != nil {
			t.Errorf("%d of %q: it changes when it is saved again, %v", last, letter, err)
		}
		// An editor sends an apostrophe as itself, and here one letter is another.
		changed := "<p>b" + strings.ReplaceAll(stored, "&#039;", "'")[len("<p>a"):]
		if again, err := storedRichText(changed, false); len(again) < len(stored)-len("&#039;") || err != nil {
			t.Errorf("%d of %q: it cannot be changed and saved, %v", last, letter, err)
		}
		if stored, err := storedRichText(strings.Repeat(letter, last+1), false); stored != "" || !errors.Is(err, errTooLong) {
			t.Errorf("%d of %q: %d bytes are stored, %v", last+1, letter, len(stored), err)
		}
	}
	for name, given := range map[string]string{
		"Markdown":                   strings.Repeat(" ", most+1),
		"HTML":                       "<p>" + strings.Repeat("a", most-6) + "</p>",
		"HTML that would be shorter": "<p>a</p>" + strings.Repeat("<!-- -->", most/8),
	} {
		if stored, err := storedRichText(given, false); stored != "" || !errors.Is(err, errTooLong) {
			t.Errorf("%s: %.60q is kept, %v", name, stored, err)
		}
	}
}

// checkSize is that a text is stored in ten times its size at most, and that the count that protects
// the memory is never lower than what the parser makes.
func checkSize(t *testing.T, given string) {
	t.Helper()
	checkNodes(t, given)
	for _, checklists := range []bool{false, true} {
		stored, err := storedRichText(given, checklists)
		if err == nil && len(stored) > max(alwaysStored, mostGrowth*len(given)) || len(stored) > mostText {
			t.Errorf("%.300q: %d bytes in, %d stored", given, len(given), len(stored))
		}
	}
}

func TestRichTextSize(t *testing.T) {
	t.Parallel()
	for _, given := range hostileTexts {
		checkSize(t, given)
		checkSize(t, given+strings.Repeat("<p>a", 100))
		checkSize(t, strings.Repeat(given, 1+5000/len(given)))
	}
}

// FuzzRichTextSize looks for something small that becomes large when it is repeated, after a beginning.
func FuzzRichTextSize(f *testing.F) {
	for i := 0; i < len(hostileTexts); i += 10 { // TestRichTextSize has them all
		f.Add(hostileTexts[(i+1)%len(hostileTexts)], hostileTexts[i])
	}
	f.Add("<b><i><u><s>", "<p>a")
	f.Add("a|b|c\n-|-|-\n", "|\n")
	f.Fuzz(func(t *testing.T, beginning, repeated string) {
		checkSize(t, beginning+strings.Repeat(repeated, 20_000/(1+len(repeated))))
	})
}

// checkNodes is that the parser makes no more nodes of a text than were counted.
func checkNodes(t *testing.T, given string) {
	t.Helper()
	sanitised := taskText.policy.Sanitize(given)
	counted := nodesIn(sanitised)
	if counted > mostNodes {
		return // refused before it is read
	}
	nodes, err := html.ParseFragment(strings.NewReader(sanitised), element(atom.Body))
	if err != nil {
		return
	}
	made := 0
	for _, n := range nodes {
		made += 1 + len(slices.Collect(n.Descendants()))
	}
	if made > counted {
		t.Errorf("%.600q: %d nodes, and counted %d", given, made, counted)
	}
}

// inCells leaves formatting open outside a table, opens and closes the same inside its cells, and goes on
// after it: the parser takes up again what was left outside.
func inCells(paragraphs int) string {
	outside, inside := "", ""
	for name := range strings.FieldsSeq("b strong i em s strike u small") {
		outside += strings.Repeat("<"+name+">", 3)
		inside += strings.Repeat("<"+name+">", 3) + strings.Repeat("</"+name+">", 3)
	}
	return "<p>" + outside + "<table><tr><td>" + inside + "</table>" + strings.Repeat("<p>a", paragraphs)
}

func TestNodesAreNotMoreThanCounted(t *testing.T) {
	t.Parallel()
	for _, given := range []string{
		inCells(200), strings.Replace(inCells(200), "</table>", "</td></tr></table>", 1), strings.Replace(inCells(200), "<tr>", "", 1),
		// A cell inside a table that the parser takes for still open, and the other way.
		strings.Replace(inCells(200), "<tr><td>", "<tr><td><table></td>", 1), strings.Replace(inCells(200), "<tr><td>", "<tr><td><table></td><tr><td>", 1),
		strings.Replace(inCells(200), "</table>", "</tr>"+strings.Repeat("a<p>", 100)+"</table>", 1),
		strings.ReplaceAll(inCells(200), "<table><tr><td>", strings.Repeat("<table><tr><td>", 3)),
		// What is closed while the parser is still in a cell, though the cell looks closed, is not closed.
		"<p><b><i><s><u><em><table><tr><td><table></td></tr></table></em></u></s></i></b></table>" + strings.Repeat("<p>a", 200),
		"<p><b><i><s><u><em><table><tr><td><table></td></em></u></s></i></b></table></table>" + strings.Repeat("<p>a", 200),
		// The parser carries on three alike, and closing the fourth from the last closes none of them.
		"<i><i><i><i><li><i><i><i></li></i></i></i>" + strings.Repeat("<p>a", 200),
		"<td>" + inCells(200), "<p><b><table><tr><td></b></td></tr></table>" + inCells(200),
	} {
		checkNodes(t, given)
	}
}

var structure = strings.Fields(`<b> </b> <i> </i> <s> </s> <a_href=x> </a> <code> </code> <p> </p> <div> </div> <table> </table> <tr> </tr>
	<td> </td> <th> <ul> <li> </li> </ul> <h1> </h1> <pre> <br> a <b><b><b> </b></b></b> <i><i><i> </i></i></i> <table><tr><td> </td></tr></table>
	<b><i><s><u><em> </em></u></s></i></b> <b><i><s></s></i></b> <p>a <td></table> </td></table>
	<table></td></tr></table> </tr></table></em></u></s></i></b>`)

// leftOpen are the tags that open more than they close.
var leftOpen = strings.Fields(`<b> <i> <s> <u> <em> <strong> <small> <strike> <code> <a_href=x> <i><i><i> <b><i><s><u><em> <p> <li> </li> <h1> </h1> </p> </i> </b>`)

// tagged is one of the tags for each letter.
func tagged(letters []byte, of []string) string {
	var tags strings.Builder
	for _, letter := range letters[:min(len(letters), 100)] {
		tags.WriteString(strings.ReplaceAll(of[int(letter)%len(of)], "_", " "))
	}
	return tags.String()
}

// nodesOf is a text of tags in no order, with what is left open before a cell, what happens inside it, and
// what comes again and again after it, where all that is still open is taken up each time.
func nodesOf(before, inside, after []byte) string {
	cell := ""
	if len(inside) > 0 {
		cell = "<table><tr><td>" + tagged(inside, structure) + "</table>"
	}
	return "<p>" + tagged(before, leftOpen) + cell + strings.Repeat(tagged(after, structure), 60)
}

func FuzzRichTextNodes(f *testing.F) {
	f.Add([]byte{11, 10}, []byte{36}, []byte{37})
	f.Add([]byte("kaaaccc"), []byte("tw\x00\x01"), []byte{10, 30})
	f.Add([]byte{1, 1, 1, 1, 13, 10, 14, 18, 18, 18}, []byte{}, []byte{37})
	f.Fuzz(func(t *testing.T, before, inside, after []byte) {
		checkNodes(t, nodesOf(before, inside, after))
	})
}

// W50: a text that does not wait is read into what the densest one people write needs, and no more.
func TestSmallRichText(t *testing.T) {
	t.Parallel()
	const size, tenOpen = 8 << 10, "<b><i><u><s><em><strong><small><strike><code><a href=x>"
	fill := func(head, line string) string { return head + strings.Repeat(line, (size-len(head))/len(line)) }
	for name, given := range map[string]string{
		"a table of letters":  fill("a|b|c\n-|-|-\n", "a|b|c\n"),
		"a table half empty":  fill("|a|b|c|d|e|f|\n|-|-|-|-|-|-|\n", "|a||||||\n"),
		"entries of a letter": fill("", "- a\n"),
		"quotes":              fill("", "> a\n\n"),
		"code":                fill("", "`a` "),
		"three left open":     fill("<p><b><i><u>", "<p>Una riga di una nota."),
	} {
		if stored, err := storedRichText(given, true); stored == "" || err != nil {
			t.Errorf("%s is refused: %v", name, err)
		}
	}
	for name, given := range map[string]string{
		"a table of nothing":       fill("|a|b|c|d|e|f|\n|-|-|-|-|-|-|\n", "||||||\n"),
		"rows shorter than twelve": fill(strings.Repeat("a|", 12)+"\n"+strings.Repeat("-|", 12)+"\n", "b\n"),
		// It loses a class, and what is left is small.
		"ten open, small when stored": `<p class="` + strings.Repeat("x", 700) + `">` + tenOpen + strings.Repeat("a<br>", 1590) + "</a></code></strike></small></strong></em></s></u></i></b></p>",
		"ten left open":               fill("<p>"+tenOpen, "<p>a"),
	} {
		if stored, err := storedRichText(given, true); stored != "" || !errors.Is(err, errTangled) {
			t.Errorf("%s: %.60q is kept, %v", name, stored, err)
		}
	}
}

func TestLargeRichTextsOneAtATime(t *testing.T) {
	const most = 8 << 10 // of a text that does not wait
	large := strings.Repeat("a", most+1)
	largeTexts <- struct{}{} // somebody's is being read
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if stored, err := readRichText(ctx, large, false); stored != "" || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%d bytes, %v", len(stored), err)
	}
	if stored, err := readRichText(ctx, large[1:], false); len(stored) != most+len("<p></p>") || err != nil {
		t.Errorf("a short one waits: %d bytes, %v", len(stored), err)
	}
	<-largeTexts
	for range 2 { // each leaves the turn to the next, refused or not
		if _, err := readRichText(t.Context(), large, false); err != nil {
			t.Error(err)
		}
		if _, err := readRichText(t.Context(), strings.Repeat("[", most+1), false); !errors.Is(err, errTangled) {
			t.Error(err)
		}
	}
}
