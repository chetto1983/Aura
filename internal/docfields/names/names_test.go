package names

import (
	"slices"
	"strings"
	"testing"
)

func TestSame(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"LEGNAMI VALDORSA SRL", "Legnami Valdorsa S.r.l.", true},
		{"Legnami Valdorsa", "Legnami Valdorsa S. r. l.", true},
		{"Legnami Valdorsa,S.R.L.", "legnami  valdorsa", true},
		{"Impianti Sorgente S.p.A.", "IMPIANTI SORGENTE SPA", true},
		{"Fratelli Bò s.n.c.", "FRATELLI BO' SNC", true},
		{"Fratelli Bo\u0300 S.a.s.", "Fratelli Bò", true},
		{"Rossi Impianti S.r.l.s.", "ROSSI IMPIANTI SRLS", true},
		{"Rossi Impianti S. r. l. s.", "Rossi Impianti S.R.L.S", true},
		{"Rossi Impianti s.r.l. s.", "Rossi Impianti S.r.l.", true},
		{"Rossi Impianti S.a.p.a.", "ROSSI IMPIANTI SAPA", true},
		{"Caffè dell'Orto", "CAFFE\u2019 DELL\u2019ORTO", true},
		{"Legnami Valdorsa S.r.l.", "Legnami Valdorsa Nord S.r.l.", false},
		{"S.r.l.", "S.p.A.", false},
		{"", "", false},
		{"Acme Ltd", "Acme", false},
	} {
		if Same(c.a, c.b) != c.same || Same(c.b, c.a) != c.same {
			t.Errorf("Same(%q, %q) is not %v", c.a, c.b, c.same)
		}
	}
}

func TestCoreKeepsWhatOnlyLooksLikeAForm(t *testing.T) {
	for name, want := range map[string]string{
		"Sasso Spaccato": "sasso spaccato", "Èspa": "espa", "Rossi S.r.l. e Bianchi S.p.A.": "rossi e bianchi",
		"Studio 3S.r.l": "studio 3s r l", "Rossi S.r.l.": "rossi",
		"Rossi S.r.l. servizi": "rossi servizi", "Rossi S.r.l.servizi": "rossi servizi", "Rossi SRLSA": "rossi srlsa",
	} {
		if got := strings.Join(Core(name), " "); got != want {
			t.Errorf("Core(%q) = %q, want %q", name, got, want)
		}
	}
	if end := EndOfForm("Rossi S.r.l. - Uffici"); end != len("Rossi S.r.l.") {
		t.Errorf("the form ends at %d", end)
	}
	if end := EndOfForm("Rossi S.r.l.s. - Uffici"); end != len("Rossi S.r.l.s.") {
		t.Errorf("the form of a simplified firm ends at %d", end)
	}
	if end := EndOfForm("Rossi"); end != -1 {
		t.Errorf("a name with no form ends at %d", end)
	}
}

func TestIndex(t *testing.T) {
	text := Words("Spett.le Impianti Sorgente, Castelmarzio")
	if at := Index(text, Words("IMPIANTI sorgente")); at != 2 {
		t.Errorf("at %d", at)
	}
	if Index(text, nil) != -1 || Index(text, Words("sorgente impianti")) != -1 || Index(nil, text) != -1 {
		t.Error("found what is not there")
	}
}

func TestWholeSplitsWhereNoLetterTouches(t *testing.T) {
	w := NewWhole(`brentasole`)
	want := []string{"a ", ", èBrentasole BRENTASOLE1 ", ""}
	if got := w.Split("a Brentasole, èBrentasole BRENTASOLE1 brentasole"); !slices.Equal(got, want) {
		t.Errorf("split = %q", got)
	}
}

func TestBounded(t *testing.T) {
	for name, want := range map[string]string{
		" Vetreria\n\tLagomarino\u00a0 S.n.c. ": "Vetreria Lagomarino S.n.c.",
		"Ros\u00adsi \x00\x1b[31m\u202eS.r.l.":  "Rossi [31mS.r.l.",
		strings.Repeat("è", MaxRunes):           strings.Repeat("è", MaxRunes),
	} {
		if got, ok := Bounded(name); !ok || got != want {
			t.Errorf("Bounded(%q) = %q, %v", name, got, ok)
		}
	}
	for _, name := range []string{"", " \n", "- .", "12345", "7/2026", "\u202e", strings.Repeat("è", MaxRunes+1)} {
		if got, ok := Bounded(name); ok {
			t.Errorf("Bounded(%q) = %q, and it is no name", name, got)
		}
	}
}

// A correspondent was filled as "Ditta: Serramenti Aldighieri S.r.l." (lab VM, 2026-12-30).
func TestWithoutLabel(t *testing.T) {
	for name, want := range map[string]string{
		"Ditta: Serramenti Aldighieri S.r.l.": "Serramenti Aldighieri S.r.l.",
		"CLIENTE : Rossi":                     "Rossi",
		"Fornitore:Rossi":                     "Rossi",
		"Destinatario:\u00a0Rossi":            "Rossi",
		"Mittente: Ottavio Lanzarini":         "Ottavio Lanzarini",
		"Customer: Smith Ltd":                 "Smith Ltd",
		"Supplier: Smith":                     "Smith",
		"Messrs. Smith & Sons":                "Smith & Sons",
		"Spett.le Rossi S.r.l.":               "Rossi S.r.l.",
		"Spett. le Rossi":                     "Rossi",
		"SPETTABILE Rossi":                    "Rossi",
		"Spett. Rossi":                        "Rossi",
		"Spett.li: Rossi":                     "Rossi",
		"Spett.le Ditta: Rossi":               "Rossi",
		"Cliente: Spett.le Rossi":             "Rossi",
		// A word of the name, and not a label of it.
		"Ditta Rossi Mario":         "Ditta Rossi Mario",
		"Spettacoli Rossi S.r.l.":   "Spettacoli Rossi S.r.l.",
		"Clienti: Rossi":            "Clienti: Rossi",
		"Studio Rossi: consulenza":  "Studio Rossi: consulenza",
		"Firmani S.r.l.":            "Firmani S.r.l.",
		"Fromagerie Dupont: Milano": "Fromagerie Dupont: Milano",
		"Ditta:":                    "Ditta:",
		"":                          "",
	} {
		if got := WithoutLabel(name); got != want {
			t.Errorf("WithoutLabel(%q) = %q, want %q", name, got, want)
		}
	}
}
