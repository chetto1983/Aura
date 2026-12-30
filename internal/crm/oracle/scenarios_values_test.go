//go:build crm_oracle

package oracle

import (
	"encoding/json"
	"strings"
)

// createValues creates a record for each way of writing a value of each type of field.
func (s *scenarios) createValues() {
	s.createTexts()
	s.createNumbersAndDates()
	s.createChoices()
	s.createEmailsAndPhones()
	s.createLinksAndDomains()
	s.createRichTexts()
}

func (s *scenarios) createTexts() {
	s.kept("create-text", "company", "settore", "Àèìòù 🚀", "  ai bordi  ", "", "   ", nil, "riga\nriga", "<b>x</b> & \"y\"", "0", 12, true, strings.Repeat("à", 1000))
	s.refused("create-text-refused", "company", "settore", l{"a"}, m{"a": "b"})
	s.kept("create-long-text", "company", "indirizzo", "Via Uno 1\n\n00100 Roma\n", "\r\nriga\r\n", nil, "", 12)
	s.refused("create-long-text-refused", "company", "indirizzo", l{})
	s.kept("create-colour", "company", "colore", "#0a80ea", "#FFF", nil, "")
	s.refused("create-colour-refused", "company", "colore", "rosso", "0A80EA", "#12345", 12)
	s.kept("create-toggle", "company", "fornitore", true, false, nil, 1, 0, "1", "0", "")
	s.refused("create-toggle-refused", "company", "fornitore", "true", "sì", 2, l{true})
	s.kept("create-checkbox", "company", "contratto_firmato", true, false, nil, "1", "")
	s.refused("create-checkbox-refused", "company", "contratto_firmato", "sì", "on")
}

func (s *scenarios) createNumbersAndDates() {
	s.kept("create-number", "company", "dipendenti", 0, -5, 42, "42", " 42 ", 9007199254740993, nil, "", json.Number("10.0"))
	s.refused("create-number-refused", "company", "dipendenti", 1.5, "1,5", "1.500", "dodici", true, l{1}, 9223372036854775807, json.Number("9223372036854775808"), 1e20, "0x10", "1e3")
	s.kept("create-currency", "company", "fatturato", 0, -1.5, 0.1, "1234.56", 1e15, 123456789012.34, json.Number("10.50"), nil, "")
	s.refused("create-currency-refused", "company", "fatturato", 10.005, 10.999, "12,50", "1.234,56", "€ 10", "tanto", true, l{1}, 1e300)
	s.kept("create-date", "company", "cliente_dal", "2028-02-29", "2026-12-01T10:00:00Z", "2026-12-01T23:30:00-05:00", "2026-12-01T00:30:00+01:00", "2026-12-01 10:00", "0001-01-01", "9999-12-31", nil, "", "2026-12-1",
		// Taken, though not as an Italian means them: 12 January, and a count of seconds.
		"01/12/2026", "20261201", 20261201)
	s.refused("create-date-refused", "company", "cliente_dal", "2026-02-31", "2027-02-29", "31/12/2026", "domani", "2026-13-01", true, "2026")
	s.kept("create-date-time", "company", "ultima_visita", "2026-12-01T10:30", "2026-12-01 10:30:45", "2026-12-01T10:30:00Z", "2026-07-01T10:30:00+02:00",
		"2026-12-01T00:30:00+01:00", "2026-12-01T10:30:15.987654Z", "2026-12-01T24:00:00Z", "01/12/2026 10:30", nil, "")
	s.refused("create-date-time-refused", "company", "ultima_visita", "2026-02-31T10:00:00Z", "2026-12-01T25:00:00Z", "10:30", "31/12/2026 10:30", "ieri", 1764585000, true)

	// A day alone is midnight where the person lives; a time without an offset is UTC for everybody.
	s.begin("create-task-due-in-three-time-zones")
	for _, by := range []person{anna, carla, dario} {
		for _, due := range []string{"2027-01-15", "2027-07-15", "2027-01-15T09:00", "2027-01-15T09:00:00+01:00"} {
			s.one(by, nil, "task", "due_date", due)
		}
	}
}

func (s *scenarios) createChoices() {
	north := s.option("company", "zona", "Nord")
	s.kept("create-choice", "company", "zona", "Nord", north, "nord", "NORD", " Nord ", nil, "")
	s.refused("create-choice-refused", "company", "zona", "Ovest", l{"Nord"}, 1, true, s.option("company", "pagamento", "Carta"), nobody, strings.ToUpper(north))
	s.kept("create-radio", "company", "pagamento", "Bonifico", "bonifico", s.option("company", "pagamento", "Carta"), nil)
	s.refused("create-radio-refused", "company", "pagamento", "Assegno")
	s.kept("create-toggle-buttons", "company", "dimensione", "Piccola", "piccola", nil)
	s.refused("create-toggle-buttons-refused", "company", "dimensione", "Enorme", l{"Piccola", "Media"})
	s.kept("create-choices", "company", "interessi", l{"Luci", "Quadri"}, l{"luci", s.option("company", "interessi", "Cavi")}, l{"Luci", "Luci"}, l{}, nil, "")
	s.refused("create-choices-refused", "company", "interessi", "Luci", l{"Luci", "Tubi"}, l{nil}, l{""}, l{l{"Luci"}}, l{1})
	s.kept("create-checkbox-list", "company", "certificazioni", l{"ISO 14001", "iso 9001"}, l{}, nil, m{"a": "ISO 9001"})
	s.refused("create-checkbox-list-refused", "company", "certificazioni", l{"ISO 1"})
	s.kept("create-stage", "opportunity", "stage", "Prospezione", "chiusa vinta", s.option("opportunity", "stage", "Negoziazione/Revisione"), nil)
	// The stage deleted under "Trattativa 26": its name, and the id the deal still holds.
	s.refused("create-stage-refused", "opportunity", "stage", "Prospecting", lostStage, s.lostStage())
	s.kept("create-status", "task", "status", "Completata", "da fare", nil)
	s.kept("create-tags", "company", "etichette", l{"vip"}, l{"VIP"}, l{"mai vista"}, l{"Prima", "Seconda"}, l{"doppia", "doppia"}, l{"doppia lettera", "Doppia Lettera"},
		l{" ai bordi "}, l{}, nil, l{"a, b"}, l{strings.Repeat("t", 255)}, l{""}, l{"  "}, l{nil}, l{12}, m{"a": "vip"})
	s.refused("create-tags-refused", "company", "etichette", "da sola", l{l{"vip"}}, l{strings.Repeat("t", 256)}, l{"nuova", strings.Repeat("t", 256)}, 12)
}

func (s *scenarios) createEmailsAndPhones() {
	s.kept("create-emails", "people", "emails", l{"nuova@esempio.example"}, l{"Nuova.Maiuscola@Esempio.example"}, l{}, nil, "", l{""}, l{"nome+filtro@esempio.example"},
		l{"a1@esempio.example", "a2@esempio.example", "a3@esempio.example", "a4@esempio.example", "a5@esempio.example"},
		l{"dell'aquila@esempio.example"}, l{"perché@esempio.example"}, l{"chi@perché.example"}, m{"a": "a@esempio.example"}, l{"senzapunto@localhost"})
	s.refused("create-emails-refused", "people", "emails", l{"non un indirizzo"}, l{"a@"}, l{"@b.example"}, l{"a b@esempio.example"}, l{"Mario <mario@esempio.example>"}, l{" blanks@esempio.example "}, l{nil}, l{12}, 12,
		"da-sola@esempio.example", l{"b1@esempio.example", "b2@esempio.example", "b3@esempio.example", "b4@esempio.example", "b5@esempio.example", "b6@esempio.example"},
		l{"valida@esempio.example", "non valida"}, l{strings.Repeat("l", 250) + "@esempio.example"})
	s.begin("create-emails-twice-in-one-list")
	s.one(anna, nil, "people", "emails", l{"doppia@esempio.example", "doppia@esempio.example"})
	s.one(anna, nil, "people", "emails", l{"tripla@esempio.example", "Tripla@Esempio.example"})
	// Ada has Ada.Esempio@Agora.example, the deleted "Persona Cancellata" persona25@esempio.example.
	s.begin("create-emails-of-somebody-else")
	s.not(anna, agent, "people", "emails", l{"Ada.Esempio@Agora.example"})
	s.one(anna, agent, "people", "emails", l{"ada.esempio@agora.example"})
	s.not(anna, nil, "people", "emails", l{"altra@esempio.example", "ada@posta.example"})
	s.one(anna, nil, "people", "emails", l{"persona25@esempio.example"})
	// A field whose addresses need not be of one record alone.
	s.begin("create-emails-that-may-be-shared")
	s.one(bruno, nil, "company", "email_amministrazione", l{"amministrazione@damico.example"})
	s.not(bruno, nil, "company", "email_amministrazione", l{"uno@esempio.example", "due@esempio.example"})

	s.kept("create-phones", "people", "phone_number", l{"+390276543210"}, l{"+39 02 7654321"}, l{"+39 (0)2 7654321"}, l{"+39 335 0000000"},
		l{"+44 (0)20 7946 0123"}, l{"+44 20 7946 0123"}, l{"+44 020 7946 0123"}, l{"+49 (0)30 123457"}, l{"+33 (0)1 23 45 67 88"}, l{"+41 (0)44 668 18 01"}, l{"+1 202-555-0123 ext. 12"},
		l{" +39 02 7654321 "}, l{"+44\u00a020\u00a07946\u00a00123"}, l{"+39-02-765.43.21"}, l{"tel:+390276543210"}, l{}, nil, "", l{""})
	s.refused("create-phones-refused", "people", "phone_number", l{"+39 (0)335 0000000"}, l{"0039 02 7654321"}, l{"02 7654321"}, l{"335 0000000"}, l{"+39 2 7654321"}, l{"+39"}, l{"+39 1"}, l{"+999 12345678"},
		l{"chiamare dopo"}, l{nil}, l{390276543210}, "+39 02 7654321", l{"+34 (0)91 123 45 67"}, l{"+39 02 7654321", "+39 02 7654322"}, l{"+39 02 76543210987654321"}, l{"+44 20 7946 012"}, l{"+1 202-555-012"})
}

func (s *scenarios) createLinksAndDomains() {
	s.kept("create-links", "company", "sito", l{"https://prova.example"}, l{"prova.example"}, l{"http://Prova.Example/Pagina?A=1#B"}, l{"Prova.Example/Pagina"}, l{"https://prova.example/"}, l{"https://prova.example/a//"},
		l{"www.prova.example"}, l{"https://prova.example/a_b%20c"}, l{"https://prova.example/Città"}, l{}, nil, "", l{""})
	s.refused("create-links-refused", "company", "sito", l{"javascript:alert(1)"}, l{"ftp://prova.example"}, l{"mailto:a@prova.example"}, l{"non un sito"}, l{"prova"}, l{nil}, l{12}, l{" https://prova.example "},
		l{"https://prova.example:8443/a"}, l{"https://utente@prova.example/a"}, l{"https://perché.example/a"}, l{"http://10.0.0.1/a"}, "https://prova.example",
		l{"https://uno.example", "https://due.example"}, l{"https://prova.example/" + strings.Repeat("a", 2027)})
	s.kept("create-domains", "company", "domains", l{"nuovo.example"}, l{"www.conwww.example"}, l{"MAIUSCOLO.example"}, l{"https://www.Indirizzo.example/chi-siamo?a=1"}, l{"percorso.example/a/b"},
		l{"sotto.dominio.example"}, l{}, nil, "", l{""}, l{"d1.example", "d2.example", "d3.example", "d4.example", "d5.example"})
	s.refused("create-domains-refused", "company", "domains", l{"localhost"}, l{"non un dominio"}, l{"-a.example"}, l{"10.0.0.1"}, l{nil}, l{12}, l{" blanks.example "}, l{"porta.example:8080"},
		l{"mario@posta-prova.example"}, l{"punto.example."}, l{"perché.example"}, "da-solo.example",
		l{"e1.example", "e2.example", "e3.example", "e4.example", "e5.example", "e6.example"})
	s.begin("create-domains-twice-in-one-list")
	s.one(anna, nil, "company", "domains", l{"doppio.example", "https://www.doppio.example/a"})
	// D'Amico has damico.example, the deleted company cancellata.example.
	s.begin("create-domains-of-somebody-else")
	s.not(anna, agent, "company", "domains", l{"damico.example"})
	s.not(anna, agent, "company", "domains", l{"https://www.DAMICO.example/a"})
	s.not(anna, nil, "company", "domains", l{"libero.example", "damico.example"})
	s.one(anna, nil, "company", "domains", l{"sotto.damico.example"})
	s.one(anna, nil, "company", "domains", l{"cancellata.example"})
}

func (s *scenarios) createRichTexts() {
	s.kept("create-note-from-html", "note", "body", hostileHTML,
		"<p>Prezzo &quot;netto&quot; &amp; D'Amico &lt;5 &euro; caff&egrave;&nbsp;</p>", `<p>"virgolette" e 'apostrofi'</p>`,
		"<p></p>", "<p>   </p>", "<p>Riga uno<br>riga due</p>", "<h1>Uno</h1><h2>Due</h2><h4>Quattro</h4>", `<p style="color:red" class="x" onclick="y()">stile</p>`,
		"<ul><li><p>uno</p><ul><li>dentro</li></ul></li><li>due</li></ul>", `<ol start="3"><li>tre</li></ol>`, "<blockquote>cit</blockquote><pre><code>a &lt; b</code></pre><hr>",
		`<table><tr><th>a</th></tr><tr><td colspan="2">1</td></tr></table>`, "<p><u>u</u><s>s</s><em>e</em><mark>m</mark><sub>1</sub><span>x</span></p>",
		`<p><a href="https://esempio.example" target="_blank" rel="x">a</a><a href="mailto:a@esempio.example">m</a><a href="tel:+39">t</a><a href="/dentro">d</a></p>`,
		`<img src="https://esempio.example/a.png" alt="foto"><iframe src="https://esempio.example"></iframe><video src="x"></video><svg><script>1</script></svg>`,
		"<p>non chiuso <b>grasso", "< 5 pezzi", "<!-- commento --><p>dopo</p>", "<div><p>dentro un div</p></div>testo sciolto", " <p>blanks prima</p>", "<p>uno</p>\n<p>due</p>\n", "<P>MAIUSCOLO</P>")
	// Each holds several names and attributes: what is not in the answer was dropped.
	s.kept("create-note-from-other-html", "note", "body",
		`<p><strong><em>a</em></strong> <u>b</u></p><pre><code class="language-go">x := 1</code></pre><h3>Tre</h3>`,
		`<b>b</b><i>i</i><del>d</del><ins>n</ins><small>p</small><sup>2</sup><q>q</q><abbr title="t">a</abbr><kbd>k</kbd><cite>c</cite><strike>k</strike><font color="red">f</font><tt>t</tt>`,
		`<section><article><header>h</header><main>m</main><footer>f</footer></article></section><figure><img src="https://a.example/b.png"><figcaption>c</figcaption></figure><details open><summary>s</summary>d</details>`,
		`<form action="/x"><input value="v"><button>b</button><select><option>o</option></select><textarea>t</textarea></form><style>p{}</style><noscript>n</noscript><template>t</template><title>i</title>`,
		`<p id="i" title="t" lang="it" dir="rtl" align="center" data-x="1" aria-label="l">attributi</p><div class="c">d</div>`,
		`<img src="http://a.example/a.png" width="10" height="20" title="t" srcset="b.png 2x" loading="lazy"><img src="data:image/png;base64,AAAA"><img alt="senza">`,
		`<a href="HTTP://A.example" title="t" download name="n">1</a><a href="ftp://a.example">2</a><a href="data:text/html,x">3</a><a href="//a.example">4</a><a href="#a">5</a><a href=" https://a.example ">6</a><a>7</a>`,
		`<table class="c" border="1"><caption>c</caption><colgroup><col width="1"></colgroup><thead><tr><th scope="col">a</th></tr></thead><tfoot><tr><td rowspan="2" align="right" width="5">b</td></tr></tfoot></table>`,
		`<ol type="a" reversed><li value="4">x</li></ol><dl><dt>t</dt><dd>d</dd></dl>`, "<p>&copy; &#8364; &#x1F680; &hellip; &sconosciuta; &</p>")
	s.kept("create-note-from-text", "note", "body", "## Titolo\n- uno\n- due\n\nCon **grassetto** e *corsivo*", "Riga uno\nRiga due", "Parlato con D'Amico: \"ok\" & <b>via</b>", "1. primo\n2. secondo\n   - dentro",
		"| a | b |\n|---|---|\n| 1 | 2 |", "[sito](https://esempio.example) e [male](javascript:alert(1)) https://nudo.example", "`codice` ~~via~~\n\n```\nblocco\n```\n\n---\n\n> cit",
		"&quot;già scritto&quot; &amp; 5 < 6", "- [ ] da fare\n- [x] fatto", "", "   ", nil, "0", 12, true, "😀 Àèì", "\\*non corsivo\\*", strings.Repeat("Parola àè 😀 ", 100))
	s.kept("create-note-from-other-text", "note", "body", "Riga con due blanks  \na capo\\\nancora", "![foto](https://a.example/b.png) <https://a.example> <a@b.example>", "Titolo\n===\n\n* a\n* b\n\n3. tre\n4. quattro",
		"___grassetto corsivo___ a_b_c __forte__", "uno\n\n\n\ndue\r\n\r\ntre", "    quattro spazi", "| a | b |\n|:--|--:|\n| **1** | x \\| y |", "- a\n\n- b\n\n  paragrafo",
		"[a](https://a.example \"titolo\") [b]: c", "Prezzo 5 * 3 * 2 e 100%", "#senza spazio\n# Con spazio #", "```go\nx := 1\n```", "Riga\n<div>html</div>")
	s.refused("create-note-refused", "note", "body", l{"a"}, m{"type": "doc"})
	s.kept("create-task-from-text", "task", "description", "- [ ] da fare\n- [x] fatto\n- senza", "1. [ ] numerata", "* [X] maiuscola\n\nPoi un testo",
		`<ul data-type="taskList"><li data-type="taskItem" data-checked="true"><p>fatto</p></li><li data-type="taskItem" data-checked="false"><p>no</p></li></ul>`,
		`<ul><li><input type="checkbox" checked> fatto</li></ul>`, hostileHTML)
}
