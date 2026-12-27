//go:build db_integration

package crm_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm"
)

// makeUnique marks fields of the companies as holding a value of one record only.
func makeUnique(t *testing.T, pool *pgxpool.Pool, codes ...string) {
	t.Helper()
	done, err := pool.Exec(t.Context(), `UPDATE custom_fields SET settings = (settings::jsonb || '{"unique_per_entity_type":true}')::json
		WHERE entity_type = 'company' AND code = ANY ($1)`, codes)
	if err != nil || int(done.RowsAffected()) != len(codes) {
		t.Fatalf("%v: %v, %v", codes, done, err)
	}
}

// createCompany saves a company with one custom field, and answers the refusal.
func createCompany(t *testing.T, store *crm.Store, caller crm.Caller, name, code, sent string) error {
	t.Helper()
	company := kind(t, "company")
	_, err := store.Create(t.Context(), caller, byHand, company, write(t, company, `{"name":"`+name+`","custom_fields":{"`+code+`":`+sent+`}}`))
	return err
}

// A field marked unique is unique whatever it holds: a text but for its letters and the blanks at its edges, a
// number by its value. What says nothing belongs to nobody.
func TestEveryTypeOfFieldCanBeUnique(t *testing.T) {
	store, caller, pool, _ := writing(t)
	tests := []struct {
		code, first    string
		again, another []string
		said           string
	}{
		{"indirizzo", `"Via Unica 1"`, []string{`" VIA unica 1\n"`, `"\u00a0via unica 1\t"`}, []string{`"Via  Unica 1"`, `""`, `""`, `"  "`, `"  "`, `null`}, "Indirizzo: VIA unica 1 è già di"},
		{"dipendenti", `987654`, []string{`"987654"`, `987654.0`}, []string{`987655`, `-987654`, `null`, `null`}, "Dipendenti: 987654 è già di"},
		{"fatturato", `98765.5`, []string{`"98765.50"`, `9.87655e4`}, []string{`98765.51`, `1000000000000000`}, "Fatturato: 98765.5 è già di"},
		{"cliente_dal", `"2031-03-04"`, []string{`"2031-03-04T10:00:00Z"`}, []string{`"2031-03-05"`}, "Cliente dal: 2031-03-04 è già di"},
		{"ultima_visita", `"2031-03-04T10:00:00Z"`, []string{`"2031-03-04 11:00:00+01:00"`}, []string{`"2031-03-04"`}, "Ultima visita: 2031-03-04 10:00:00 è già di"},
		{"linkedin", `["https://www.linkedin.example/company/unica"]`, []string{`["https://www.LinkedIn.example/company/UNICA/"]`}, []string{`["https://www.linkedin.example/company/altra"]`}, "LinkedIn: https://www.linkedin.example/company/UNICA è già di"},
	}
	for _, test := range tests {
		makeUnique(t, pool, test.code)
	}
	for _, test := range tests {
		if err := createCompany(t, store, caller, "Prima", test.code, test.first); err != nil {
			t.Fatalf("%s %s: %v", test.code, test.first, err)
		}
		for i, sent := range test.again {
			err := createCompany(t, store, caller, "Seconda", test.code, sent)
			if err == nil || !strings.HasSuffix(err.Error(), "è già di Prima.") || i == 0 && !strings.HasPrefix(err.Error(), test.said) {
				t.Errorf("%s %s after %s: %v, want %q", test.code, sent, test.first, err, test.said)
			}
		}
		for _, sent := range test.another {
			if err := createCompany(t, store, caller, "Altra", test.code, sent); err != nil {
				t.Errorf("%s %s after %s: %v", test.code, sent, test.first, err)
			}
		}
	}
	// Zero has two forms, and is one value.
	if err := createCompany(t, store, caller, "Zero", "fatturato", `0`); err != nil && !strings.Contains(err.Error(), "è già di") {
		t.Error(err)
	}
	if err := createCompany(t, store, caller, "Zero", "fatturato", `-0.0`); err == nil {
		t.Error("minus zero is another amount than zero")
	}
}

// A choice is taken by its name: its id is for no person to read.
func TestAUniqueChoiceIsSaidByItsName(t *testing.T) {
	store, caller, pool, _ := writing(t)
	makeUnique(t, pool, "zona", "certificazioni", "icp")
	for code, sent := range map[string]string{"zona": `"Sud"`, "certificazioni": `["ISO 14001"]`, "icp": `true`} {
		_ = createCompany(t, store, caller, "Prima", code, sent) // one of the recorded companies may have it already
		err := createCompany(t, store, caller, "Seconda", code, sent)
		want := map[string]string{"zona": "Zona: Sud è già di ", "certificazioni": "Certificazioni: ISO 14001 è già di ", "icp": "ICP: Sì è già di "}[code]
		if err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: %v, want %q", code, err, want)
		}
	}
}

// Companies that bring one text at the same moment, in other letters and between other blanks, are one.
func TestCreatesOfOneUniqueTextAtOnce(t *testing.T) {
	store, caller, pool, _ := writing(t)
	makeUnique(t, pool, "indirizzo", "fatturato")
	for round := range 10 {
		saved := 0
		for _, err := range at(6, func(i int) error {
			text := fmt.Sprintf([]string{"Via Gara %d", " via gara %d ", "VIA GARA %d\u00a0"}[i%3], round)
			return createCompany(t, store, caller, "Gara", "indirizzo", `"`+text+`"`)
		}) {
			if err == nil {
				saved++
			} else if !strings.HasSuffix(err.Error(), "è già di Gara.") {
				t.Errorf("a call that lost is told %v", err)
			}
		}
		if saved != 1 {
			t.Errorf("round %d: %d companies with one text", round, saved)
		}
	}
	saved := 0
	for _, err := range at(6, func(i int) error {
		return createCompany(t, store, caller, "Importo", "fatturato", []string{`77123.5`, `"77123.50"`}[i%2])
	}) {
		if err == nil {
			saved++
		}
	}
	if saved != 1 {
		t.Errorf("%d companies with one amount", saved)
	}
}
