package crm

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extensionast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	markdowntext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// newMarkdown reads CommonMark and tables, as Relaticle does, and shows the HTML inside as text.
func newMarkdown(more ...goldmark.Extender) goldmark.Markdown {
	return goldmark.New(goldmark.WithExtensions(append(more, extension.Table)...),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(tagsAsText{}, 0))))
}

// The reader of Markdown takes a time that grows with the square of the marks in one paragraph: a
// megabyte of "*a_" is minutes. It stops at 5,000 of them in one, or as much work in several, and at
// more lines than anybody writes.
const (
	mostMarkdownWork = 5000 * 5000
	mostLines        = 100_000
)

var (
	emptyLine = regexp.MustCompile(`\n[ \t\r]*\n`)
	// Quotes and lists a hundred deep, on one line.
	tooDeep = regexp.MustCompile(`(?m)^(?:[ \t]*(?:>|(?:[-+*]|\d{1,9}[.)])[ \t])){100}`)
)

func isKnotted(markdown string) bool {
	work := 0
	for _, paragraph := range emptyLine.Split(markdown, -1) {
		marks := strings.Count(paragraph, "*") + strings.Count(paragraph, "_") + strings.Count(paragraph, "[")
		work += marks * marks
	}
	return work > mostMarkdownWork || strings.Count(markdown, "\n") > mostLines || tooDeep.MatchString(markdown)
}

// tagsAsText writes the HTML inside a Markdown text as it was typed. goldmark leaves it out.
type tagsAsText struct{}

func (tagsAsText) RegisterFuncs(register renderer.NodeRendererFuncRegisterer) {
	register.Register(ast.KindHTMLBlock, func(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if block := n.(*ast.HTMLBlock); entering {
			_, _ = w.Write(util.EscapeHTML(block.Lines().Value(source)))
			if block.HasClosure() {
				_, _ = w.Write(util.EscapeHTML(block.ClosureLine.Value(source)))
			}
		}
		return ast.WalkContinue, nil
	})
	register.Register(ast.KindRawHTML, func(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			_, _ = w.Write(util.EscapeHTML(n.(*ast.RawHTML).Segments.Value(source)))
		}
		return ast.WalkSkipChildren, nil
	})
}

// boxes makes a checklist of a bulleted list that has "[ ]" or "[x]" at the beginning of an entry.
type boxes struct{}

func (boxes) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(
		parser.WithInlineParsers(util.Prioritized(boxInBullets{extension.NewTaskCheckBoxParser()}, 0)),
		parser.WithASTTransformers(util.Prioritized(boxesToAttributes{}, 0)))
}

// boxInBullets reads a box where Relaticle does: not in a numbered list, and not in [x](address).
type boxInBullets struct{ parser.InlineParser }

var box = regexp.MustCompile(`^\[[ xX]\](?:\s|$)`)

func (b boxInBullets) Parse(parent ast.Node, block markdowntext.Reader, pc parser.Context) ast.Node {
	entry, ok := parent.Parent().(*ast.ListItem)
	line, _ := block.PeekLine()
	if !ok || entry.Parent().(*ast.List).IsOrdered() || !box.Match(line) {
		return nil
	}
	return b.InlineParser.Parse(parent, block, pc)
}

// boxesToAttributes writes the boxes as the attributes that arranged reads.
type boxesToAttributes struct{}

func (boxesToAttributes) Transform(document *ast.Document, _ markdowntext.Reader, _ parser.Context) {
	var found []*extensionast.TaskCheckBox
	_ = ast.Walk(document, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if box, ok := n.(*extensionast.TaskCheckBox); ok && entering {
			found = append(found, box)
		}
		return ast.WalkContinue, nil
	})
	for _, box := range found {
		block := box.Parent()
		entry := block.Parent()
		entry.SetAttributeString("data-type", []byte(checklistEntry))
		entry.SetAttributeString("data-checked", []byte(strconv.FormatBool(box.IsChecked)))
		entry.Parent().SetAttributeString("data-type", []byte(checklist))
		block.RemoveChild(block, box)
	}
}
