package crm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

// oneOfEach is a field of every type, its label its type.
func oneOfEach() []field {
	var fields []field
	for kind := range fieldKinds {
		f := field{ID: "f-" + kind, Code: kind, Name: kind, Type: kind}
		if fieldKinds[kind].choice || kind == tagsType {
			f.Options = []option{{ID: "01mawjs1v6avtarhjrf8hwg6nq", Name: "Nord"}, {ID: "01mawjs1w6whj6p59sda718kq8", Name: "Sud"}}
		}
		if kind == "email" {
			f.Several, f.Most = true, 2
		}
		fields = append(fields, f)
	}
	return append(fields, field{ID: "f-secret", Code: "secret", Name: "Segreto", Type: "text", Encrypted: true},
		field{ID: "f-unknown", Code: "unknown", Name: "Mai visto", Type: "file-upload"})
}

// refusal is what is said of one custom field, empty when it is taken.
func refusal(t *testing.T, code, sent string) string {
	t.Helper()
	e, _ := EntityOf("company")
	w, err := ParseWrite(e, map[string]json.RawMessage{"custom_fields": json.RawMessage(`{"` + code + `":` + sent + `}`)})
	if err != nil {
		t.Fatal(err)
	}
	w.values(e, oneOfEach(), holding{}, &w.wrong)
	if err := w.wrong.err(); err != nil {
		return err.Error()
	}
	return ""
}

func TestRefusalsNameTheField(t *testing.T) {
	t.Parallel()
	long := func(letter string, n int) string { return strings.Repeat(letter, n) }
	for _, test := range []struct{ code, sent, want string }{
		{"text", `["a"]`, "text: deve essere un testo."},
		{"text", `"a\u0000b"`, "text: contiene un carattere che non si può salvare."},
		{"textarea", `{"a":1}`, "textarea: deve essere un testo."},
		{"rich-editor", `["a"]`, "rich-editor: deve essere un testo."},
		{"rich-editor", `"a\u0000b"`, "rich-editor: contiene un carattere che non si può salvare."},
		{"color-picker", `"#12345"`, "color-picker: deve essere un colore, come #0A80EA."},
		{"number", `"1.500"`, "number: deve essere un numero intero, senza separatori, come 1500."},
		{"number", `1.5`, "number: deve essere un numero intero"},
		{"number", `9223372036854775808`, "number: deve essere un numero intero"},
		{"number", `"9223372036854775808"`, "number: deve essere un numero intero"},
		{"number", `1e1000000000`, "number: deve essere un numero intero"},
		{"currency", `"1.500"`, "currency: deve essere un importo con il punto e due decimali al massimo, come 1234.50."},
		{"currency", `10.005`, "currency: deve essere un importo"},
		{"currency", `1000000000000001`, "currency: deve essere un importo"},
		{"currency", `1e1000000000`, "currency: deve essere un importo"},
		{"currency", `"NaN"`, "currency: deve essere un importo"},
		{"date", `"2026-02-31"`, "date: deve essere un giorno che esiste, come 2026-12-31."},
		{"date", `"01/12/2026"`, "date: deve essere un giorno che esiste"},
		{"date", `"0000-01-01"`, "date: deve essere un giorno che esiste"},
		{"date-time", `"2026-12-01T24:00:01"`, "date-time: deve essere un giorno, come 2026-12-31, o un momento, come 2026-12-31T10:30:00+01:00."}, //nolint:misspell // Italian.
		{"date-time", `"9999-12-31T23:30:00-01:00"`, "date-time: deve essere un giorno"},
		{"toggle", `"sì"`, "toggle: deve essere true o false."},
		{"checkbox", `{}`, "checkbox: deve essere true o false."},
		{"select", `"Ovest"`, `select: "Ovest" non è tra le scelte: Nord, Sud.`},
		{"select", `["Nord"]`, "select: prende una scelta sola: il suo nome o il suo id."},
		{"select", `"01zzzzzzzzzzzzzzzzzzzzzzzz"`, "select: la scelta indicata non esiste. Ammesse: Nord, Sud."},
		{"radio", `" "`, `radio: "" non è tra le scelte: Nord, Sud.`},
		{"toggle-buttons", `true`, "toggle-buttons: prende una scelta sola"},
		{"multi-select", `"Nord"`, `multi-select: deve essere un elenco, come ["uno", "due"].`},
		{"multi-select", `[null]`, "multi-select: deve essere un elenco di soli testi."},
		{"checkbox-list", `["Nord","Ovest"]`, `checkbox-list: "Ovest" non è tra le scelte: Nord, Sud.`},
		{"tags-input", `[12]`, "tags-input: deve essere un elenco di soli testi."},
		{"tags-input", `["` + long("à", 256) + `"]`, "tags-input: un'etichetta non può superare 255 caratteri."},
		{"tags-input", `["a\u0000"]`, "tags-input: contiene un carattere che non si può salvare."},
		{"email", `["Anna <anna@x.example>"]`, `email: "Anna <anna@x.example>" non è un indirizzo email, come anna@acme.com.`},
		{"email", `["` + long("l", 245) + `@x.example"]`, "email: "},
		{"email", `["a@x.example","b@x.example","c@x.example"]`, "email: prende al massimo 2 valori, non 3."},
		{"phone", `["12345678"]`, `phone: "12345678" non è un numero di telefono valido: scrivilo come 02 1234567, o con il prefisso se è estero, come +41 44 668 18 00.`},
		{"phone", `["+390276543210","+390276543211","+390276543212","+390276543213","+390276543214","+390276543215"]`, "phone: prende al massimo 5 valori, non 6."},
		{"link", `["a.example","b.example","c.example","d.example","e.example","f.example"]`, "link: prende al massimo 5 valori, non 6."},
		{"link", `["https://acme.example:8443"]`, `link: "https://acme.example:8443" non è un indirizzo web, come https://acme.com/chi-siamo.`},
		{"link", `["javascript:alert(1)//a.example"]`, "link: "},
		{"link", `["https://a.example/` + long("a", 2031) + `"]`, "link: "},
		{"domain", `["a.example","b.example"]`, "domain: prende al massimo 1 valore, non 2."},
		{"domain", `["10.0.0.1"]`, `domain: "10.0.0.1" non è un dominio, come acme.com.`},
		{"domain", `["a.example\nb"]`, "domain: "},
		{"secret", `"x"`, "Segreto: è cifrato e da qui non si può scrivere."},
		{"secret", `null`, "Segreto: è cifrato e da qui non si può scrivere."},
		{"unknown", `"x"`, "Mai visto: è di un tipo che da qui non si può scrivere."},
		{"fax", `null`, "custom_fields: fax non esiste qui. Campi: "},
	} {
		if said := refusal(t, test.code, test.sent); !strings.HasPrefix(said, test.want) || strings.Contains(said, "01zz") {
			t.Errorf("%s %.60s: %q, want %q", test.code, test.sent, said, test.want)
		}
	}
	for _, test := range [][2]string{
		{"tags-input", `["` + long("à", 255) + `"]`}, {"email", `["` + long("l", 244) + `@x.example"]`},
		{"link", `["https://a.example/` + long("a", 2030) + `"]`}, {"currency", `1000000000000000`}, {"number", `-9223372036854775808`},
		{"date", `"9999-12-31"`}, {"email", `["a@x.example","","b@x.example"]`}, {"email", `["a@x.example","A@X.example","b@x.example"]`}, {"text", `null`}, {"select", `""`},
	} {
		if said := refusal(t, test[0], test[1]); said != "" {
			t.Errorf("%s %.60s is refused: %s", test[0], test[1], said)
		}
	}
}

func TestParseWriteReadsTheShape(t *testing.T) {
	t.Parallel()
	task, _ := EntityOf("task")
	for _, test := range []struct{ argument, sent, want string }{
		{"title", `null`, "Titolo: è obbligatorio."},
		{"title", `"\u00a0 "`, "Titolo: è obbligatorio."},
		{"title", `12`, "Titolo: deve essere un testo."},
		{"title", `"` + strings.Repeat("x", 256) + `"`, "Titolo: non può superare 255 caratteri."},
		{"title", `"a\u0000"`, "Titolo: contiene un carattere che non si può salvare."},
		{"title", `"  ` + strings.Repeat("🚀", 255) + `  "`, ""},
		{"company_ids", `null`, "Aziende: serve un elenco di id; [] per nessuno."},
		{"assignee_ids", `[""]`, "Assegnatari: serve un elenco di id; [] per nessuno."},
		{"people_ids", `[["a"]]`, "Persone: serve un elenco di id; [] per nessuno."},
		{"opportunity_ids", `[]`, ""},
		{"custom_fields", `null`, "custom_fields: deve essere un oggetto, il codice di ogni campo con il suo valore."},
		{"custom_fields", `["due_date"]`, "custom_fields: deve essere un oggetto"},
		{"custom_fields", `"due_date"`, "custom_fields: deve essere un oggetto"},
		{"custom_fields", `[]`, ""},
	} {
		w, err := ParseWrite(task, map[string]json.RawMessage{test.argument: json.RawMessage(test.sent)})
		if err != nil {
			t.Fatal(err)
		}
		said := ""
		if err := w.wrong.err(); err != nil {
			said = err.Error()
		}
		if said != test.want && (test.want == "" || !strings.HasPrefix(said, test.want)) {
			t.Errorf("%s %.40s: %q, want %q", test.argument, test.sent, said, test.want)
		}
	}
	if _, err := ParseWrite(task, map[string]json.RawMessage{"company_id": json.RawMessage(`"x"`)}); err == nil ||
		err.Error() != "company_id non è accettato qui. Accettati: title, company_ids, people_ids, opportunity_ids, assignee_ids, custom_fields." {
		t.Errorf("an argument of another kind of record: %v", err)
	}
	people, _ := EntityOf("people")
	w, _ := ParseWrite(people, map[string]json.RawMessage{"company_id": json.RawMessage(`12`)})
	if err := w.wrong.err(); err == nil || err.Error() != "Azienda: serve un solo id, scritto come testo." {
		t.Errorf("a number for a company: %v", err)
	}
}

// A phone and a link take five whatever their settings say, and the others what the settings say.
func TestLimitOfAField(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		field field
		want  int
	}{
		{field{Type: "email", Several: true, Most: 5}, 5},
		{field{Type: "email", Most: 5}, 1},
		{field{Type: "domain", Several: true}, 1},
		{field{Type: "phone"}, 5},
		{field{Type: "phone", Several: true, Most: 10}, 5},
		{field{Type: "link", Most: 1}, 5},
		{field{Type: "multi-select", Most: 1}, 0},
		{field{Type: tagsType, Most: 1}, 0},
	} {
		if got := test.field.limit(); got != test.want {
			t.Errorf("%+v holds %d, want %d", test.field, got, test.want)
		}
	}
}

// The schema says how many a list takes, where there is a most.
func TestTheSchemaSaysHowManyAListTakes(t *testing.T) {
	t.Parallel()
	e, _ := EntityOf("company")
	for _, test := range []struct {
		field field
		want  string
	}{
		{field{Type: "phone"}, "; at most 5"},
		{field{Type: "link"}, "; at most 5"},
		{field{Type: "email", Several: true, Most: 3}, "; at most 3"},
		{field{Type: "domain"}, "; at most 1"},
		{field{Type: tagsType, Most: 1}, ""},
		{field{Type: "multi-select", Most: 1}, ""},
		{field{Type: "text"}, ""},
	} {
		want := fieldKinds[test.field.Type].inputFormat + test.want
		if got := described(e, test.field).InputFormat; got != want {
			t.Errorf("%+v is said %q, want %q", test.field, got, want)
		}
	}
}

// What stands between the quotes of a tag stays as it is, or the text of an attribute would become others.
func TestRichTextIsAnsweredWithItsQuotes(t *testing.T) {
	t.Parallel()
	f := field{Type: richType}
	for stored, want := range map[string]string{
		`<p>&quot;ok&quot; D&#039;Amico &amp;quot;</p>`:            `<p>"ok" D'Amico &amp;quot;</p>`,
		`<a href="https://a.example/?q=&quot;x&quot;">&quot;a</a>`: `<a href="https://a.example/?q=&quot;x&quot;">"a</a>`,
		`<img src="x" title="a > b &quot; onerror=&quot;y">&quot;`: `<img src="x" title="a > b &quot; onerror=&quot;y">"`,
		"<p>a\u00a0b</p>": `<p>a&nbsp;b</p>`,
	} {
		got, err := f.value(sqlc.RecordValuesRow{TextValue: pgtype.Text{String: stored, Valid: true}})
		if err != nil || got != want {
			t.Errorf("%s is answered %v, want %s", stored, got, want)
		}
	}
}
