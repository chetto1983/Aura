//go:build !web_integration

package web

import (
	"net/url"
	"strings"
	"testing"
)

const richHTML = `<!DOCTYPE html><html><head><title>The Real Title</title></head>
<body>
<nav>NAVLINK_FIXTURE_MARKER home about</nav>
<article>
<h1>The Real Title</h1>
<p>This is the genuine readable article body. It contains several sentences of real
prose so the readability heuristic keeps it as the main content rather than discarding
it as boilerplate. The quick brown fox jumps over the lazy dog repeatedly to pad length.</p>
<p>A second paragraph with a <a href="/relative/page">relative link</a> and an
<a href="https://other.example/abs">absolute link</a> and a duplicate
<a href="/relative/page">relative link again</a>.</p>
</article>
<footer>FOOTER_FIXTURE_MARKER copyright 2026</footer>
</body></html>`

func TestExtractMarkdown_BodyWithItsLinks(t *testing.T) {
	pageURL, _ := url.Parse("https://src.example/article")
	title, md, warning, err := ExtractMarkdown([]byte(richHTML), pageURL)
	if err != nil {
		t.Fatalf("ExtractMarkdown: %v", err)
	}
	if warning != "" {
		t.Errorf("rich article should have no warning, got %q", warning)
	}
	if title != "The Real Title" {
		t.Errorf("title = %q, want article title only", title)
	}
	if !strings.Contains(md, "genuine readable article body") {
		t.Errorf("markdown missing article body: %q", md)
	}
	if strings.Contains(md, "FOOTER_FIXTURE_MARKER") || strings.Contains(md, "NAVLINK_FIXTURE_MARKER") {
		t.Errorf("markdown leaked nav/footer boilerplate: %q", md)
	}
	for _, link := range []string{"[relative link](https://src.example/relative/page)", "[absolute link](https://other.example/abs)"} {
		if !strings.Contains(md, link) {
			t.Errorf("%s missing: %q", link, md)
		}
	}
}

// TestExtractMarkdown_DescribesPictures: on a shop's page the pictures' addresses were more than half of
// what the model read (lab VM, 2026-12-30).
func TestExtractMarkdown_DescribesPictures(t *testing.T) {
	pageURL, _ := url.Parse("https://shop.example/p")
	page := strings.Replace(richHTML, "<p>A second", `<p><img src="/big.jpg?v=1" alt="Mini PC
 (8C/16T) [front]" title="Mini PC (8C/16T)"><img src="data:image/png;base64,AAAA"><a href="/buy"><img src="/buy.png" alt="Buy"></a></p><p>A second`, 1)
	_, md, _, err := ExtractMarkdown([]byte(page), pageURL)
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"big.jpg", "data:image", "buy.png", "!["} {
		if strings.Contains(md, gone) {
			t.Errorf("%q still in %q", gone, md)
		}
	}
	for _, want := range []string{"(image: Mini PC (8C/16T)", "(image: Buy)", "https://shop.example/buy", "genuine readable article body"} {
		if !strings.Contains(md, want) {
			t.Errorf("%q missing in %q", want, md)
		}
	}
}

// citeHTML mimics a Wikipedia-style article: a "From Wikipedia" banner, body prose
// with inline <sup> citation anchors (which convert to [\[n\]](#cite_note-n)), a
// fragment-only intra-page anchor, and a References <ol> tail — the exact noise the
// Gate-3 cleanup strips.
const citeHTML = `<!DOCTYPE html><html><head><title>Knowledge Graph</title></head>
<body>
<article>
<p>From Wikipedia, the free encyclopedia</p>
<h1>Knowledge Graph</h1>
<p>A knowledge graph is a structured representation of facts about real-world
entities, relationships, and semantic descriptions used widely in search and AI.
This paragraph is intentionally long enough that the readability heuristic keeps it
as the main article content rather than discarding it as boilerplate text.<sup><a href="#cite_note-1">[1]</a></sup>
It links to an <a href="https://other.example/abs">external source</a> and to a
<a href="#section-history">jump anchor</a> within the page.<sup><a href="#cite_note-2">[2]</a></sup></p>
<h2>References</h2>
<ol>
<li id="cite_note-1">REFERENCE_LIST_MARKER first citation, journal of graphs.</li>
<li id="cite_note-2">REFERENCE_LIST_MARKER second citation, proceedings of nowhere.</li>
</ol>
</article>
</body></html>`

func TestExtractMarkdown_StripsCitationNoise(t *testing.T) {
	pageURL, _ := url.Parse("https://en.wikipedia.org/wiki/Knowledge_graph")
	_, md, _, err := ExtractMarkdown([]byte(citeHTML), pageURL)
	if err != nil {
		t.Fatalf("ExtractMarkdown: %v", err)
	}
	if !strings.Contains(md, "structured representation of facts") {
		t.Errorf("article prose missing from cleaned markdown: %q", md)
	}
	if strings.Contains(md, "#cite_note") || strings.Contains(md, "#cite_ref") {
		t.Errorf("citation anchors not stripped: %q", md)
	}
	if strings.Contains(md, "REFERENCE_LIST_MARKER") {
		t.Errorf("references tail not truncated: %q", md)
	}
	if strings.Contains(md, "From Wikipedia") {
		t.Errorf("Wikipedia boilerplate line not stripped: %q", md)
	}
	if !strings.Contains(md, "(https://other.example/abs)") {
		t.Errorf("absolute link missing after cleanup: %q", md)
	}
}

// A wiki's list of citations goes even when its heading was dropped, and a list of ten steps or more is not one:
// until 2026-12-30 everything after the first long list of any page was cut.
func TestExtractMarkdown_ALongListIsNotAReflist(t *testing.T) {
	pageURL, _ := url.Parse("https://ricette.example/pane")
	prose := "<p>" + strings.Repeat("Il pane si fa con farina, acqua, sale e pazienza, e il resto lo fa il tempo. ", 6) + "</p>"
	page := `<!DOCTYPE html><html><head><title>Pane</title></head><body><article><h1>Pane</h1>` + prose +
		`<ol>` + strings.Repeat(`<li>Impasta, copri e lascia riposare la pasta per un'ora buona. PASSOUNO</li>`, 12) + `</ol>
<h2>Notes</h2><p>NOTAUNO</p><h2>References</h2><p>NOTADUE</p><h2>Cottura</h2>` + prose + `<p>DOPOTUTTO</p>
<ol>` + strings.Repeat(`<li id="cite_note-1">CITAZIONEUNO una citazione, in una rivista.</li>`, 12) + `</ol></article></body></html>`
	_, md, _, err := ExtractMarkdown([]byte(page), pageURL)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(md, "PASSOUNO"); got != 12 {
		t.Errorf("%d steps of 12:\n%s", got, md)
	}
	if !strings.Contains(md, "## Cottura") || !strings.Contains(md, "DOPOTUTTO") {
		t.Errorf("the page was cut:\n%s", md)
	}
	if strings.Contains(md, "CITAZIONEUNO") || strings.Contains(md, "NOTAUNO") || strings.Contains(md, "NOTADUE") {
		t.Errorf("the citations stayed:\n%s", md)
	}
}

// Every "Notes" goes with what is under it. The page is read once: one search for each took minutes on the last case.
func TestWithoutReferences(t *testing.T) {
	for name, tc := range map[string]struct{ md, want string }{
		"its smaller headings go too": {"a\n## Notes\nx\n### 1\ny\n## Next\nb", "a\n## Next\nb"},
		"one after the other":         {"a\n### Notes\nx\n## References\ny\n### z\n# Next\nb", "a\n# Next\nb"},
		"the last section":            {"a\n## notes \nx", "a\n"},
		"only the word alone":         {"a\n## Notes on wood\nx", "a\n## Notes on wood\nx"},
		"no heading":                  {"a", "a"},
		"very many":                   {strings.Repeat("## Notes\nx\n## Next\n", 50_000), strings.Repeat("## Next\n", 50_000)},
	} {
		if got := withoutReferences(tc.md); got != tc.want {
			t.Errorf("%s: %.80q, want %.80q", name, got, tc.want)
		}
	}
}

// TestExtractMarkdown_LowContentAfterCleanup exercises the post-cleanup low_content
// re-evaluation: a page whose readable body is short once the references tail is
// truncated must be flagged low_content even though the raw page had a Node.
func TestExtractMarkdown_LowContentAfterCleanup(t *testing.T) {
	pageURL, _ := url.Parse("https://en.example/thin-after-strip")
	html := `<!DOCTYPE html><html><head><title>Thin</title></head><body><article>
<p>A short lead sentence about the topic.</p>
<h2>References</h2>
<ol>
<li>` + strings.Repeat("REFERENCE_BULK citation text that dominates the raw page length. ", 40) + `</li>
</ol>
</article></body></html>`
	_, md, warning, err := ExtractMarkdown([]byte(html), pageURL)
	if err != nil {
		t.Fatalf("ExtractMarkdown: %v", err)
	}
	if strings.Contains(md, "REFERENCE_BULK") {
		t.Errorf("references tail not truncated: %q", md)
	}
	if warning != "low_content" {
		t.Errorf("warning = %q, want low_content after cleanup shrank the body", warning)
	}
}

func TestExtractMarkdown_LowContent(t *testing.T) {
	pageURL, _ := url.Parse("https://src.example/thin")
	_, md, warning, err := ExtractMarkdown([]byte(`<html><body><p>tiny</p></body></html>`), pageURL)
	if err != nil {
		t.Fatalf("low content must not be an error: %v", err)
	}
	if warning != "low_content" {
		t.Errorf("warning = %q, want low_content", warning)
	}
	_ = md // markdown may be short/empty but the call succeeds (D-22)
}
