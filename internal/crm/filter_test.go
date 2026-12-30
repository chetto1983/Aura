package crm

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// inRome is what a filter on a kind of record is read against, with a field of every type called by
// its type, and two options where they are chosen.
func inRome(t testing.TB, entity string) FieldSet {
	t.Helper()
	zone, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	e, ok := EntityOf(entity)
	if !ok {
		t.Fatalf("no kind %q", entity)
	}
	set := FieldSet{
		entity: &e, zone: zone, now: time.Date(2026, 12, 27, 18, 18, 4, 0, time.UTC),
		caller: Caller{UserID: strings.Repeat("c", 26), WorkspaceID: strings.Repeat("d", 26)},
	}
	for i, kind := range slices.Sorted(maps.Keys(fieldKinds)) {
		f := field{ID: fmt.Sprintf("01%024d", i), Code: kind, Name: kind, Type: kind}
		if fieldKinds[kind].choice {
			f.Options = []option{{ID: strings.Repeat("a", 26), Name: "Nord"}, {ID: strings.Repeat("b", 26), Name: "Sud"}}
		}
		set.custom = append(set.custom, f)
	}
	return set
}

// filterOf reads a filter as the server does, its numbers as they are written.
func filterOf(t testing.TB, text string) map[string]any {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var filter map[string]any
	if err := decoder.Decode(&filter); err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return filter
}

// refused is the text of the InputError a filter must give.
func refused(t *testing.T, entity, text string) string {
	t.Helper()
	_, err := ParseFilter(filterOf(t, text), inRome(t, entity))
	refusal, ok := errors.AsType[*InputError](err)
	if !ok {
		t.Errorf("%s %.200s: %v, want an InputError", entity, text, err)
		return ""
	}
	return refusal.Text
}

// An option can be stored with blanks around its name, which nobody sees.
func TestAnOptionIsChosenByItsNameWithoutBlanks(t *testing.T) {
	t.Parallel()
	set := inRome(t, "company")
	for i, f := range set.custom {
		if f.Type == "select" {
			set.custom[i].Options = []option{{ID: strings.Repeat("a", 26), Name: "Nord "}, {ID: strings.Repeat("b", 26), Name: " Sud"}}
		}
	}
	for _, name := range []string{"Nord", "nord ", "Sud", " SUD "} {
		for _, asked := range []string{`{"$eq":"` + name + `"}`, `{"$in":["` + name + `"]}`} {
			if _, err := ParseFilter(filterOf(t, `{"custom_fields":{"select":`+asked+`}}`), set); err != nil {
				t.Errorf("%s: %v", asked, err)
			}
		}
	}
}

func TestUnknownConditionIsRefused(t *testing.T) {
	t.Parallel()
	const natives = "Ammessi: name, created_at, updated_at, creation_source, creator, accountOwner, people, opportunities, custom_fields, $and, $or, $not."
	twentyOne := `{"$or":[` + strings.TrimSuffix(strings.Repeat(`{"name":{"$eq":"a"}},`, 21), ",") + `]}`
	for _, test := range []struct{ entity, filter, part, accepted string }{
		// A name that is not there, at any depth.
		{"company", `{"fatturati":{"$eq":1}}`, "filter.fatturati:", natives},
		{"company", `{"$and":[{"name":{"$eq":"a"}},{"$not":{"fatturati":{"$eq":1}}}]}`, "filter.$and.1.$not.fatturati:", natives},
		{"company", `{"$nor":[{"name":{"$eq":"a"}}]}`, "filter.$nor:", natives},
		{"company", `{"toggle":{"$eq":true}}`, "filter.toggle:", "dentro custom_fields"},
		{"company", `{"stale_days":{"$gte":30}}`, "filter.stale_days:", natives},
		{"company", `{"notes":{"$is_empty":true}}`, "filter.notes:", natives},
		{"note", `{"name":{"$eq":"a"}}`, "filter.name:", "title, created_at"},
		{"company", `{"custom_fields":{"fatturati":{"$eq":1}}}`, "filter.custom_fields.fatturati:", "checkbox, checkbox-list, currency"},
		{"company", `{"custom_fields":{"rich-editor":{"$contains":"a"}}}`, "filter.custom_fields.rich-editor:", "search"},
		{"company", `{"custom_fields":[]}`, "filter.custom_fields:", "oggetto"},
		{"company", `{"custom_fields":null}`, "filter.custom_fields:", "oggetto"},
		// An operator the field does not take.
		{"company", `{"name":{"$gt":"a"}}`, "filter.name.$gt:", "$eq, $contains, $starts_with, $ends_with, $is_empty"},
		{"company", `{"name":{"$eq":"a","eq":"b"}}`, "filter.name.eq:", "$eq, $contains"},
		{"company", `{"custom_fields":{"email":{"$eq":"a@b.c"}}}`, "filter.custom_fields.email.$eq:", "$has_any, $has_none"},
		{"company", `{"custom_fields":{"phone":{"domain":{"$in":["a.b"]}}}}`, "filter.custom_fields.phone.domain:", "$has_any, $has_none"},
		{"company", `{"custom_fields":{"email":{"domain":{"$eq":"a.b"}}}}`, "filter.custom_fields.email.domain.$eq:", "$in, $not_in"},
		{"company", `{"custom_fields":{"email":{"domain":{}}}}`, "filter.custom_fields.email.domain:", "$in"},
		// Nothing asked where something must be.
		{"company", `{"name":{}}`, "filter.name:", "$eq"},
		{"company", `{"name":"Acme"}`, "filter.name:", "$eq"},
		{"company", `{"name":null}`, "filter.name:", "$eq"},
		{"company", `{"$and":[]}`, "filter.$and:", "elenco"},
		{"company", `{"$or":{"name":{"$eq":"a"}}}`, "filter.$or:", "elenco"},
		{"company", `{"$or":["a"]}`, "filter.$or.0:", "oggetto"},
		{"company", `{"$or":[{"name":{"$eq":"a"}},{}]}`, "filter.$or.1:", "almeno una condizione"},
		{"company", `{"$not":{"custom_fields":{}}}`, "filter.$not:", "almeno una condizione"},
		{"company", `{"$not":[{"name":{"$eq":"a"}}]}`, "filter.$not:", "oggetto"},
		// A related record's fields.
		{"people", `{"company":{"name":{"$contains":"a"}}}`, "filter.company.name:", "$in, $not_in, $is_empty"},
		{"people", `{"company":{"$in":["` + strings.Repeat("a", 26) + `"],"custom_fields":{"zona":{"$eq":"a"}}}}`, "filter.company.custom_fields:", "$in, $not_in, $is_empty"},
		{"company", `{"creator":{"name":{"$contains":"Anna"}}}`, "filter.creator.name:", "$in, $not_in, $is_empty"},
		// Too many conditions, too deep.
		{"company", twentyOne, "filter", "al massimo 20 condizioni"},
		{"company", `{"$and":[{"$or":[{"$not":{"$and":[{"name":{"$eq":"a"}}]}}]}]}`, "filter.$and.0.$or.0.$not.$and:", "3 livelli"},
	} {
		said := refused(t, test.entity, test.filter)
		if !strings.HasPrefix(said, test.part) || !strings.Contains(said, test.accepted) {
			t.Errorf("%s\nsaid %q\nwant %q… and %q", test.filter, said, test.part, test.accepted)
		}
	}
}

func TestWrongOperandIsRefused(t *testing.T) {
	t.Parallel()
	id := strings.Repeat("a", 26)
	list := func(entry string, n int) string {
		return "[" + strings.TrimSuffix(strings.Repeat(entry+",", n), ",") + "]"
	}
	for _, test := range []struct{ entity, field, operator, operand, accepted string }{
		{"company", "name", "$contains", `""`, "testo"},
		{"company", "name", "$contains", `["a"]`, "testo"},
		{"company", "name", "$contains", `"  "`, "testo"},
		{"company", "name", "$eq", `null`, "$is_empty"},
		{"company", "name", "$eq", `12`, "testo"},
		{"company", "name", "$eq", `"a\u0000b"`, "testo"},
		{"company", "name", "$eq", `"` + strings.Repeat("😀", 1001) + `"`, "1000"},
		{"company", "name", "$contains", `"` + strings.Repeat("😀", 256) + `"`, "255"},
		{"company", "custom_fields.email", "$ends_with", `"` + strings.Repeat("a", 256) + `"`, "255"},
		{"company", "name", "$is_empty", `"true"`, "true o false"},
		{"company", "name", "$is_empty", `1`, "true o false"},
		{"company", "created_at", "$gte", `"ieri"`, "YYYY-MM-DD"},
		{"company", "created_at", "$gte", `"2026-02-30"`, "YYYY-MM-DD"},
		{"company", "created_at", "$gte", `"2026-01-15 10:30:00"`, "YYYY-MM-DD"},
		{"company", "created_at", "$gte", `"2026-01-15T25:30:00Z"`, "YYYY-MM-DD"},
		{"company", "created_at", "$gte", `1767225600`, "YYYY-MM-DD"},
		{"company", "creation_source", "$eq", `"telefono"`, "web, sample, import"},
		{"company", "creation_source", "$in", `["api","telefono"]`, "web, sample, import"},
		{"company", "creation_source", "$in", `[]`, "elenco"},
		{"company", "creation_source", "$eq", `["api"]`, "web, sample, import"},
		{"company", "creator", "$in", `"` + id + `"`, "elenco"},
		{"company", "creator", "$in", `[]`, "elenco"},
		{"company", "creator", "$in", `["Anna"]`, "who-ami-tool"},
		{"company", "creator", "$in", list(`"`+id+`"`, 101), "100"},
		{"people", "company", "$in", `["Àgorà"]`, "id"},
		{"people", "company", "$in", `[["` + id + `"]]`, "id"},
		{"opportunity", "stale_days", "$gte", `0`, "1 a 3650"},
		{"opportunity", "stale_days", "$gte", `3651`, "1 a 3650"},
		{"opportunity", "stale_days", "$gte", `"30"`, "1 a 3650"},
		{"opportunity", "stale_days", "$gte", `1.5`, "1 a 3650"},
		{"opportunity", "stale_days", "$lte", `30`, "$gte"},
		{"task", "assigned_to_me", "$eq", `false`, "true"},
		{"task", "assigned_to_me", "$eq", `"true"`, "true"},
		{"company", "custom_fields.number", "$gte", `1.5`, "intero"},
		{"company", "custom_fields.number", "$gte", `"dieci"`, "intero"},
		{"company", "custom_fields.number", "$gte", `""`, "intero"},
		{"company", "custom_fields.number", "$gte", `true`, "intero"},
		{"company", "custom_fields.number", "$gte", `9223372036854775808`, "intero"},
		{"company", "custom_fields.number", "$gte", `1e999999999`, "intero"},
		{"company", "custom_fields.number", "$gte", `"0x10"`, "intero"},
		{"company", "custom_fields.currency", "$gte", `"1.500,00"`, "numero"},
		{"company", "custom_fields.currency", "$gte", `1e999`, "numero"},
		{"company", "custom_fields.currency", "$gte", `"NaN"`, "numero"},
		{"company", "custom_fields.currency", "$gte", `"inf"`, "numero"},
		{"company", "custom_fields.toggle", "$eq", `"forse"`, "true o false"},
		{"company", "custom_fields.toggle", "$eq", `1`, "true o false"},
		{"company", "custom_fields.date", "$gte", `"03/11/2026"`, "YYYY-MM-DD"},
		{"company", "custom_fields.select", "$eq", `"Est"`, "Nord, Sud"},
		{"company", "custom_fields.select", "$in", `"Nord"`, "elenco"},
		{"company", "custom_fields.multi-select", "$has_any", `["Nord","Est"]`, "Nord, Sud"},
		{"company", "custom_fields.tags-input", "$has_any", `[1]`, "testo"},
		{"company", "custom_fields.email", "$has_any", list(`"a@b.c"`, 101), "100"},
		{"company", "custom_fields.phone", "$has_any", `["12"]`, "+41 44 668 18 00"},
		{"company", "custom_fields.phone", "$has_any", `["+39 chiama"]`, "+41 44 668 18 00"},
		{"company", "custom_fields.phone", "$has_any", `["+39"]`, "+41 44 668 18 00"},
		{"company", "custom_fields.phone", "$has_any", `["+34 (0)91 123 45 678"]`, "+41 44 668 18 00"},
		{"company", "custom_fields.phone", "$has_none", `["+1 (0)202 555 01999"]`, "+41 44 668 18 00"},
		{"company", "custom_fields.tags-input", "$has_none", `["  "]`, "testo"},
		{"company", "custom_fields.link", "$has_none", `["https://"]`, "acme.com"},
		{"company", "custom_fields.domain", "$has_none", `["acme.com, altra.com"]`, "acme.com"},
		{"company", "custom_fields.domain", "$has_any", `["https://"]`, "acme.com"},
		{"company", "custom_fields.link.domain", "$in", `["https://acme.com/a"]`, "acme.com"},
		{"company", "custom_fields.email.domain", "$not_in", `["a@acme.com"]`, "acme.com"},
	} {
		text := `{"` + test.operator + `":` + test.operand + `}`
		for _, name := range slices.Backward(strings.Split(test.field, ".")) {
			text = `{"` + name + `":` + text + `}`
		}
		said := refused(t, test.entity, text)
		if part := "filter." + test.field; !strings.HasPrefix(said, part) || !strings.Contains(said, test.accepted) {
			t.Errorf("%.200s\nsaid %.900q\nwant %q… and %q", text, said, part, test.accepted)
		}
	}
}

// A refusal repeats what was sent, but not a megabyte of it.
func TestRefusalIsShort(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("è", 100_000)
	for _, text := range []string{
		`{"` + long + `":{"$eq":1}}`, `{"name":{"` + long + `":1}}`, `{"custom_fields":{"` + long + `":{"$eq":1}}}`,
		`{"custom_fields":{"select":{"$eq":"` + long + `"}}}`, `{"creation_source":{"$eq":"` + long + `"}}`,
		`{"creator":{"$in":["` + long + `"]}}`, `{"creator":{"` + long + `":1}}`,
	} {
		if said := refused(t, "company", text); len(said) > 1000 || !utf8.ValidString(said) {
			t.Errorf("%.60s…: a refusal of %d bytes", text, len(said))
		}
	}
}

// Every operator the schema names is accepted, and no other: the schema is what the agent reads.
func TestTheSchemaNamesWhatIsAccepted(t *testing.T) {
	t.Parallel()
	operands := []string{`true`, `"testo"`, `42`, `"2026-12-27"`, `["01j8z4y6t5q2m9n3b7k1w0x8vd"]`, `["a@b.example"]`,
		`["+39 02 123456"]`, `"api"`, `["Nord"]`, `"Nord"`, `["api"]`, `{"$in":["acme.com"]}`}
	operators := []string{"$eq", "$contains", "$starts_with", "$ends_with", "$is_empty", "$gt", "$gte", "$lt", "$lte",
		"$in", "$not_in", "$has_any", "$has_none", "domain", "$like"}
	for _, e := range Entities() {
		set := inRome(t, e.Type)
		// takes is what the schema says each field takes, by the filter that asks it.
		takes := map[string][]string{}
		for _, pair := range filterable(e, set.custom) {
			switch value := pair.Value.(type) {
			case filterField:
				takes[`{"`+pair.Name+`":%s}`] = value.Operators
			case Object:
				for _, custom := range value {
					of := filterTypes[custom.Name]
					takes[`{"custom_fields":{"`+custom.Name+`":%s}}`] = slices.AppendSeq(slices.Clone(of.Operators), maps.Keys(of.SubFields))
				}
			}
		}
		if len(takes) < 20 {
			t.Fatalf("%s: the schema names %d fields", e.Type, len(takes))
		}
		for asked, says := range takes {
			for _, operator := range operators {
				got := slices.ContainsFunc(operands, func(operand string) bool {
					_, err := ParseFilter(filterOf(t, fmt.Sprintf(asked, `{"`+operator+`":`+operand+`}`)), set)
					return err == nil
				})
				if want := slices.Contains(says, operator); got != want {
					t.Errorf("%s: %s with %s: accepted %t, the schema says %t", e.Type, asked, operator, got, want)
				}
			}
		}
	}
}

// An example the schema gives is one that works.
func TestTheSchemasExamplesAreAccepted(t *testing.T) {
	t.Parallel()
	tried := 0
	for _, e := range Entities() {
		set := inRome(t, e.Type)
		accepted := func(filter map[string]any) {
			t.Helper()
			tried++
			text, err := json.Marshal(filter)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ParseFilter(filterOf(t, string(text)), set); err != nil {
				t.Errorf("%s: the schema's example %s: %v", e.Type, text, err)
			}
		}
		for _, native := range nativeFilters(e) {
			accepted(map[string]any{native.name: native.says.Example})
		}
		for _, f := range set.custom {
			of := filterTypes[f.Type]
			for _, inside := range of.SubFields {
				accepted(map[string]any{"custom_fields": map[string]any{f.Code: inside.Example}})
			}
			example := of.Example
			if example == nil {
				example = filterableCustom(f).Example
			}
			if len(of.Operators) > 0 {
				accepted(map[string]any{"custom_fields": map[string]any{f.Code: example}})
			}
		}
	}
	if tried < 100 {
		t.Errorf("%d examples tried", tried)
	}
}

// The day of a person begins at their midnight, or at the first moment there is where the clock
// skips it.
func TestDayBeginsWhereThePersonIs(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ zone, day, begins, ends string }{
		{"UTC", "2026-12-27", "2026-12-27T00:00:00Z", "2026-12-28T00:00:00Z"},
		{"Europe/Rome", "2026-12-27", "2026-12-26T23:00:00Z", "2026-12-27T23:00:00Z"},
		{"Europe/Rome", "2026-03-29", "2026-03-28T23:00:00Z", "2026-03-29T22:00:00Z"},
		{"Pacific/Kiritimati", "2026-12-31", "2026-12-30T10:00:00Z", "2026-12-31T10:00:00Z"},
		// Midnight does not exist: the clock goes from 23:59 to 01:00.
		{"Asia/Beirut", "2026-03-29", "2026-03-28T22:00:00Z", "2026-03-29T21:00:00Z"},
		{"America/Havana", "2026-03-08", "2026-03-08T05:00:00Z", "2026-03-09T04:00:00Z"},
		// Midnight comes twice: the day begins at the first.
		{"Atlantic/Azores", "2026-10-25", "2026-10-25T00:00:00Z", "2026-10-26T01:00:00Z"},
	} {
		zone, err := time.LoadLocation(test.zone)
		if err != nil {
			t.Fatal(err)
		}
		day, err := time.Parse(time.DateOnly, test.day)
		if err != nil {
			t.Fatal(err)
		}
		begins, ends := dayIn(zone, day)
		if got := begins.Format(time.RFC3339); got != test.begins {
			t.Errorf("%s in %s begins at %s, want %s", test.day, test.zone, got, test.begins)
		}
		if got := ends.Format(time.RFC3339); got != test.ends {
			t.Errorf("%s in %s ends at %s, want %s", test.day, test.zone, got, test.ends)
		}
	}
}

func TestAZoneThatMeansNothingIsTheInstallations(t *testing.T) {
	t.Parallel()
	store := New(nil, Options{Timezone: "Europe/Rome"})
	for zone, want := range map[string]string{"Pacific/Kiritimati": "Pacific/Kiritimati", "Mars/Olympus": "Europe/Rome"} {
		if got, err := store.zone(Caller{Timezone: zone}); err != nil || got.String() != want {
			t.Errorf("%s: %v, %v, want %s", zone, got, err, want)
		}
	}
	if zone, err := New(nil, Options{Timezone: "Mars/Olympus"}).zone(Caller{Timezone: "Mars/Olympus"}); err == nil {
		t.Errorf("no zone at all is taken as %v", zone)
	}
}
