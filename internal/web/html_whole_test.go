//go:build !web_integration

package web

import (
	"net/url"
	"strings"
	"testing"
)

// A front page: one text of its own, and boxes that are mostly links.
const frontPage = `<!DOCTYPE html><html><head><title>Bottega</title></head><body>
<nav><a href="/">MENUMARKER</a></nav>
<div class="intro"><h1>Bottega Verdi</h1><p>Facciamo mobili su misura per la casa, uno alla volta, con legno scelto da noi. Da tre generazioni, nello stesso paese, con le stesse mani.</p><p>Vieni a trovarci in bottega: ti facciamo vedere come nasce un tavolo, dal disegno alla consegna, e quanto costa davvero farlo bene.</p></div>
<ul class="links">BOXES</ul>
<div hidden>HIDDENMARKER</div><div aria-hidden="true">ARIAMARKER</div><p style="display: none">STYLEDMARKER</p>
<p style="visibility: hidden">UNSEENMARKER</p><dialog>DIALOGMARKER</dialog><div class="box d-none">BOOTMARKER</div><div class="hidden">WINDMARKER</div>
<div class="d-none d-lg-flex">Aperti il sabato</div><div class="hidden md:block">Chiusi di domenica</div>
<p><a href="javascript:void(0)">Scrivici</a> <a href="#dove">Dove siamo</a></p>
<img src="/banco.jpg" alt="il banco">
<footer><details><summary>Privacy</summary><p>Il titolare è Bottega Verdi SRL.</p></details></footer>
<script>SCRIPTMARKER</script><style>.STYLEMARKER{}</style></body></html>`

func TestExtractMarkdown_AFrontPageIsReadWhole(t *testing.T) {
	pageURL, _ := url.Parse("https://bottega.example/")
	page := strings.Replace(frontPage, "BOXES", strings.Repeat(`<li><a href="/tavoli">Tavoli allungabili in rovere e noce, pronti in trenta giorni</a></li>`, 40), 1)
	title, md, warning, err := ExtractMarkdown([]byte(page), pageURL)
	if err != nil || warning != "" || title != "Bottega" {
		t.Fatalf("title=%q warning=%q err=%v", title, warning, err)
	}
	for _, want := range []string{"Bottega Verdi", "[Tavoli allungabili in rovere e noce, pronti in trenta giorni](https://bottega.example/tavoli)",
		"Il titolare è Bottega Verdi SRL.", "(image: il banco)",
		"Aperti il sabato", "Chiusi di domenica", "Scrivici", "[Dove siamo](#dove)"} {
		if !strings.Contains(md, want) {
			t.Errorf("%q missing from:\n%s", want, md)
		}
	}
	for _, never := range []string{"MENUMARKER", "HIDDENMARKER", "ARIAMARKER", "STYLEDMARKER",
		"UNSEENMARKER", "DIALOGMARKER", "BOOTMARKER", "WINDMARKER", "javascript:", "SCRIPTMARKER", "STYLEMARKER"} {
		if strings.Contains(md, never) {
			t.Errorf("%s reached the model:\n%s", never, md)
		}
	}
}

// A newspaper's page is mostly other articles' titles: one that says it is an article stays the article alone.
func TestExtractMarkdown_AnArticleStaysAlone(t *testing.T) {
	pageURL, _ := url.Parse("https://news.example/a")
	article := `<article><h1>La notizia</h1><p>` + strings.Repeat("Il fatto è successo ieri sera, in centro, davanti a molte persone. ", 12) + `</p></article>`
	others := `<div class="related">` + strings.Repeat(`<div class="card"><h3>RELATEDMARKER</h3><p>Un altro titolo del giorno, con due righe di riassunto sotto.</p></div>`, 40) + `</div>`
	page := `<!DOCTYPE html><html><head><title>La notizia</title><meta property="og:type" content="article"></head><body>` + article + others + `</body></html>`
	_, md, _, err := ExtractMarkdown([]byte(page), pageURL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md, "davanti a molte persone") || strings.Contains(md, "RELATEDMARKER") {
		t.Errorf("want the article alone, got:\n%s", md)
	}
}
