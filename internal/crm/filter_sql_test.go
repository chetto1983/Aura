package crm

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// sqlWord is one word of the SQL a filter writes; what is between quotes is one.
var sqlWord = regexp.MustCompile(`'[^']*'|\$[0-9]+|[A-Za-z_][A-Za-z_0-9]*|[0-9]+|\S`)

// fixedSQL is every word and quoted text a filter may write beside $n: Postgres' own, the tables
// with their columns, and the texts the code holds.
var fixedSQL = strings.Fields(`
	true false AND OR NOT EXISTS SELECT FROM WHERE IS NULL ANY ILIKE ESCAPE CASE WHEN THEN ELSE END
	bigint boolean char date double precision text timestamp 0 1 26
	json_array_elements_text json_array_length json_typeof lower btrim rtrim regexp_replace substring unnest
	r t l v e x value id workspace_id deleted_at creator_id account_owner_id company_id contact_id
	created_at updated_at creation_source name title
	companies people opportunities users task_user task_id user_id
	taskables taskable_type taskable_id noteables note_id noteable_type noteable_id
	activity_log subject_type subject_id
	custom_field_values tenant_id entity_type entity_id custom_field_id
	string_value text_value boolean_value integer_value float_value date_value datetime_value json_value
	'company' 'people' 'opportunity' 'array' '[]' '' '\'
	'^[a-z][a-z0-9+.-]*://' '/' '^(?:[^/?#@]*@)?(?:www\.)?([^/?#:]+)' '@([^@]+)$'
	( ) [ ] , . : = < >`)

func onlyFixedWords(t *testing.T, sql string, args []any) {
	t.Helper()
	for _, word := range sqlWord.FindAllString(sql, -1) {
		number, isParameter := strings.CutPrefix(word, "$")
		if n, err := strconv.Atoi(number); isParameter && err == nil && n >= 1 && n <= len(args) {
			continue
		}
		if isParameter || !slices.Contains(fixedSQL, word) {
			t.Fatalf("the SQL holds %q, with %d values: %s", word, len(args), sql)
		}
	}
}

// tryEverywhere puts name and value in every place of a filter, on custom fields whose code, id and
// options are those too. It answers how many filters were accepted.
func tryEverywhere(t *testing.T, name, value string) int {
	t.Helper()
	accepted := 0
	check := func(set FieldSet, filter map[string]any) {
		read, err := ParseFilter(map[string]any{
			"$and": []any{map[string]any{"$or": []any{filter}}, map[string]any{"$not": filter}},
		}, set)
		if err != nil {
			if _, ok := errors.AsType[*InputError](err); !ok {
				t.Fatalf("%v: %v is not an InputError", filter, err)
			}
			return
		}
		accepted++
		args := []any{"there before"}
		onlyFixedWords(t, read.SQL(&args), args)
	}
	operators := []string{name, "$eq", "$contains", "$starts_with", "$is_empty", "$gte", "$lt", "$in", "$not_in", "$has_any", "$has_none"}
	operands := []any{value, []any{value}, true, json.Number("7"), "2026-12-27", "2026-12-27T10:00:00Z",
		[]any{strings.Repeat("a", 26)}, "api", []any{"+39 02 123456"}, []any{"acme.com"}}
	for _, operator := range operators {
		for _, operand := range operands {
			asked := map[string]any{operator: operand}
			for _, e := range Entities() {
				set := inRome(t, e.Type)
				set.caller = Caller{UserID: value, WorkspaceID: name}
				for _, native := range []string{name, e.name, "created_at", "creation_source", "creator", "assignees", "company", "companies", "assigned_to_me", "stale_days"} {
					check(set, map[string]any{native: asked})
				}
			}
			set := inRome(t, "company")
			for _, f := range set.custom {
				f.Code, f.ID = name, name
				if len(f.Options) > 0 {
					f.Options = []option{{ID: value, Name: name}, {ID: name, Name: value}}
				}
				set.custom = []field{f}
				check(set, map[string]any{"custom_fields": map[string]any{name: asked}})
				check(set, map[string]any{"custom_fields": map[string]any{name: map[string]any{"domain": asked}}})
			}
		}
	}
	return accepted
}

var hostile = []string{
	"x' OR '1'='1", `\' OR 1=1 --`, "$1", "'; DROP TABLE companies; --", `%_\`, "%s%d%[1]s", `a"b`, "(a+)+$",
	"è😀", "NULL", "pg_sleep(10)", "/*", "$$", "filter",
}

func TestFilterNeverWritesAValueIntoSQL(t *testing.T) {
	t.Parallel()
	for i, value := range hostile {
		if accepted := tryEverywhere(t, hostile[(i+1)%len(hostile)], value); accepted < 100 {
			t.Errorf("%q: %d filters accepted, too few to prove anything", value, accepted)
		}
	}
}

func FuzzFilterNeverWritesAValueIntoSQL(f *testing.F) {
	// The test above tries the rest of them; each try is thousands of filters.
	f.Add(hostile[0], hostile[1])
	f.Fuzz(func(t *testing.T, name, value string) { tryEverywhere(t, name, value) })
}
