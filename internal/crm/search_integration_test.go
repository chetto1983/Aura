//go:build db_integration

package crm_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/crm"
)

// found are the results of a search as type and title.
func found(t *testing.T, store *crm.Store, caller crm.Caller, query string) []string {
	t.Helper()
	answered, err := store.Search(t.Context(), caller, query, 20)
	if err != nil {
		t.Fatalf("%q: %v", query, err)
	}
	if answered.Count != len(answered.Results) {
		t.Errorf("%q: a count of %d for %d results", query, answered.Count, len(answered.Results))
	}
	hits := make([]string, 0, len(answered.Results))
	for _, hit := range answered.Results {
		hits = append(hits, hit.Type+" "+hit.Title)
	}
	return hits
}

func TestSearchTakesTextLiterally(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := recorded(t)
	// What holds a text, by Postgres' own strpos: in the name, or in a value people search, read
	// without its tags and escapes.
	holds := func(text string) []string {
		t.Helper()
		rows, err := pool.Query(t.Context(), `
			SELECT kind || ' ' || name FROM (
				SELECT 'company' AS kind, 'company' AS morph, 1 AS rank, id, name, workspace_id, deleted_at FROM companies
				UNION ALL SELECT 'person', 'people', 2, id, name, workspace_id, deleted_at FROM people
				UNION ALL SELECT 'opportunity', 'opportunity', 3, id, name, workspace_id, deleted_at FROM opportunities
				UNION ALL SELECT 'task', 'task', 4, id, title, workspace_id, deleted_at FROM tasks
				UNION ALL SELECT 'note', 'note', 5, id, title, workspace_id, deleted_at FROM notes) r
			WHERE deleted_at IS NULL AND (strpos(lower(name), lower($1)) > 0 OR EXISTS (
				SELECT 1 FROM custom_field_values v JOIN custom_fields f ON f.id = v.custom_field_id AND f.active
				WHERE v.entity_id = r.id AND v.entity_type = r.morph AND (
					f.type IN ('text', 'textarea', 'color-picker') AND strpos(lower(v.text_value), lower($1)) > 0
					OR f.type = 'rich-editor' AND strpos(lower(replace(replace(regexp_replace(v.text_value, '<[^>]*>', '', 'g'), '&#039;', ''''), '&amp;', '&')), lower($1)) > 0
					OR f.type IN ('email', 'phone', 'link', 'domain') AND strpos(lower(array_to_string(ARRAY(SELECT json_array_elements_text(v.json_value)), chr(10))), lower($1)) > 0)))
			ORDER BY rank, name, id`, text)
		if err != nil {
			t.Fatal(err)
		}
		hits, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return hits
	}
	for text, least := range map[string]int{
		"%": 5, "_": 5, `\`: 4, `100%_ok\`: 4, "D'Amico": 5, `%_`: 1, `\%`: 0, "%%": 0, "__": 0, `\\`: 0,
		"Forlì": 1, "FORLÌ": 1, "Parlato con D'Amico": 1, "parlato con ada di": 1, "&#039;": 0, "&": 1,
		strings.Repeat("😀", 255): 0, "'; DROP TABLE notes; --": 0, "(a+)+$": 0, "$1": 0,
	} {
		hits, want := found(t, store, caller, text), holds(text)
		if !slices.Equal(hits, want) {
			t.Errorf("%.40q finds %q\nwant %q", text, hits, want)
		}
		if len(hits) < least || least == 0 && len(hits) != 0 {
			t.Errorf("%.40q finds %d records, want %d", text, len(hits), least)
		}
	}
	// One block of a text does not run into the next.
	if hits := found(t, store, caller, "RiunioneParlato"); len(hits) != 0 {
		t.Errorf("two blocks read as one word: %q", hits)
	}
	for text, want := range map[string]string{
		"": "obbligatorio", " \t\n ": "obbligatorio", strings.Repeat("😀", 256): "255 caratteri", "a\x00b": "caratteri",
	} {
		_, err := store.Search(t.Context(), caller, text, 0)
		if said := refusal(t, err); !strings.Contains(said, want) {
			t.Errorf("%.40q: %q, want %q in it", text, said, want)
		}
	}
	for _, limit := range []int{-1, 21} {
		_, err := store.Search(t.Context(), caller, "a", limit)
		refusal(t, err)
	}
}

func TestPhoneFoundHoweverWritten(t *testing.T) {
	t.Parallel()
	store, caller, _, _ := recorded(t)
	for _, written := range []string{"+39 02 123456", "02123456", "02-123456", "(02) 123.456", "+3902123456"} {
		if hits := found(t, store, caller, written); !slices.Contains(hits, "person Ada Esempio") || len(hits) != 2 {
			t.Errorf("%q finds %q, want Ada Esempio and the company", written, hits)
		}
	}
	// In a filter the number needs its country code, and is then found however written.
	for _, written := range []string{"+39 02 123456", "+39 02-123.456", "+39 (02) 123456", "+3902123456"} {
		page, err := store.List(t.Context(), caller, kind(t, "people"), crm.ListQuery{Filter: map[string]any{
			"custom_fields": map[string]any{"phone_number": map[string]any{"$has_any": []any{written}}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 1 || page.Items[0].Attributes["name"] != "Ada Esempio" {
			t.Errorf("%q finds %d people", written, page.Total)
		}
	}
	// Another number, and too few digits to look for one when they are apart.
	for _, other := range []string{"1200", "02123457", "0 2 1 2 3 4", "02-123", "-1"} {
		if hits := found(t, store, caller, other); len(hits) != 0 {
			t.Errorf("%q finds %q", other, hits)
		}
	}
}

// A phone's extension is not part of its number.
func TestAnExtensionIsNotTheNumber(t *testing.T) {
	t.Parallel()
	store, caller, _, _ := recorded(t)
	if hits := found(t, store, caller, "202-555-0101"); !slices.Equal(hits, []string{"person Bruna Prova"}) {
		t.Errorf("the number finds %q", hits)
	}
	if hits := found(t, store, caller, "0101-12"); len(hits) != 0 {
		t.Errorf("the number's end and the extension together find %q", hits)
	}
}
