package docfields

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestSavedViewValidation(t *testing.T) {
	base := SavedView{Name: "Invoices", Version: 1, Query: "q=Cedar&note=paid&search_mode=content&type=invoice&tags_mode=all&inbox=true&limit=25", Display: "cards"}
	for name, change := range map[string]func(*SavedView){
		"empty name": func(v *SavedView) { v.Name = " " },
		"long name":  func(v *SavedView) { v.Name = strings.Repeat("é", 81) },
		"version":    func(v *SavedView) { v.Version = 2 },
		"display":    func(v *SavedView) { v.Display = "hidden" },
		"oversize":   func(v *SavedView) { v.Query = "q=" + strings.Repeat("a", 16384) },
		"identity":   func(v *SavedView) { v.Query = "identity_id=other" },
		"scope":      func(v *SavedView) { v.Query = "scope=all" },
		"unknown":    func(v *SavedView) { v.Query = "surprise=1" },
		"mode":       func(v *SavedView) { v.Query = "search_mode=agent" },
		"boolean":    func(v *SavedView) { v.Query = "inbox=maybe" },
		"sort":       func(v *SavedView) { v.Query = "sort=secret" },
		"date":       func(v *SavedView) { v.Query = "date_from=tomorrow" },
		"custom": func(v *SavedView) {
			v.Query = "custom=" + url.QueryEscape(`[{"field":"type","operator":"eq","value":"x"}]`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			v := base
			change(&v)
			_, err := New(nil).SaveView(context.Background(), "owner", v)
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("error = %v", err)
			}
		})
	}
	if err := validateView(&base); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceFilterValidation(t *testing.T) {
	for _, q := range []ListQuery{
		{SearchMode: "other"}, {Custom: []CustomFilter{{Field: "custom:x", Operator: "range", Value: "1"}}},
		{Custom: []CustomFilter{{Field: "custom:", Operator: "eq", Value: "1"}}},
		{Custom: []CustomFilter{{Field: "custom:x", Operator: "unassigned", Value: "1"}}},
	} {
		if _, err := libraryPredicates(q, map[string]any{}, false); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: %v", q, err)
		}
	}
}

func TestCustomFilterQueryBoundary(t *testing.T) {
	for _, raw := range []string{`null`, `{}`, `[] []`, `[{"field":"custom:x","operator":"eq","value":3}]`, `[{"field":"custom:x","operator":"eq","value":"paid","scope":"other"}]`} {
		if _, err := ParseCustomFilters(raw); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	filters, err := ParseCustomFilters(`[{"field":"custom:x","operator":"eq","value":"paid"},{"field":"custom:y","operator":"unassigned"}]`)
	if err != nil || len(filters) != 2 || filters[0].Value != "paid" || filters[1].Operator != "unassigned" {
		t.Fatalf("filters=%+v %v", filters, err)
	}
}

// A scope is the files and the folders it names, one OR clause beside the other predicates, the
// same clause the search builds; past 200 entries it is refused before any query.
func TestListScopeJoinsKeysAndFolders(t *testing.T) {
	params := map[string]any{}
	predicates, err := libraryPredicates(ListQuery{FileType: "all", SourceKeys: []string{"altro/c.pdf"}, SourcePrefixes: []string{"archivio/"}}, params, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(predicates, "(source_key IN :source_keys OR source_key LIKE :source_prefix_0)") || params["source_prefix_0"] != "archivio/%" {
		t.Fatalf("predicates = %v, params = %v", predicates, params)
	}
	wide := ListQuery{SourcePrefixes: make([]string, 150), SourceKeys: make([]string, 51)}
	if _, err := libraryPredicates(wide, map[string]any{}, false); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a scope of 201 entries: %v", err)
	}
}

// Known ids narrow a listing by the id the search returns; past 200 they are refused before any query.
func TestListDocumentIDsNarrowTheListing(t *testing.T) {
	params := map[string]any{}
	predicates, err := libraryPredicates(ListQuery{FileType: "all", DocumentIDs: []string{"doc_a"}}, params, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(predicates, "search_document_id IN :document_ids") || !slices.Equal(params["document_ids"].([]string), []string{"doc_a"}) {
		t.Fatalf("predicates = %v, params = %v", predicates, params)
	}
	if _, err := libraryPredicates(ListQuery{DocumentIDs: make([]string, 201)}, map[string]any{}, false); !errors.Is(err, ErrInvalid) {
		t.Fatalf("201 ids: %v", err)
	}
}

func TestTheDuplicatesFilterIsAQueryAndASavedViewParameter(t *testing.T) {
	q, err := ParseListQuery(url.Values{"duplicates": {"true"}})
	if err != nil || !q.DuplicatesOnly {
		t.Fatalf("duplicates=true parsed as %+v, %v", q, err)
	}
	if _, err := ParseListQuery(url.Values{"duplicates": {"maybe"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicates=maybe: %v", err)
	}
	view := SavedView{Name: "Doppioni", Version: 1, Query: "duplicates=true&file_type=all", Display: "table"}
	if err := validateView(&view); err != nil {
		t.Fatalf("a saved view of the duplicates: %v", err)
	}
	params := map[string]any{}
	predicates, err := libraryPredicates(ListQuery{DuplicatesOnly: true}, params, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(predicates, func(p string) bool { return strings.Contains(p, "raw_sha256 IN") }) {
		t.Fatalf("predicates %v hold no duplicates filter", predicates)
	}
}

// counts says how much of a result a list counts: absent, empty and "facets" are the full count a
// page that does not know the parameter expects, and anything else is refused before any query.
func TestWorkspaceListQueryReadsCounts(t *testing.T) {
	for raw, want := range map[string]CountMode{"": CountFacets, "facets": CountFacets, "total": CountTotal, "only": CountOnly, "none": CountNone} {
		q, err := ParseListQuery(url.Values{"counts": {raw}})
		if err != nil || q.Counts != want {
			t.Errorf("counts=%q parsed as %q, %v; want %q", raw, q.Counts, err, want)
		}
	}
	if q, err := ParseListQuery(url.Values{}); err != nil || q.Counts != CountFacets {
		t.Errorf("no counts parsed as %q, %v", q.Counts, err)
	}
	for _, raw := range []string{"some", "FACETS", "none "} {
		if _, err := ParseListQuery(url.Values{"counts": {raw}}); !errors.Is(err, ErrInvalid) {
			t.Errorf("counts=%q: %v, want ErrInvalid", raw, err)
		}
	}
	if _, err := New(nil).List(context.Background(), "owner", ListQuery{Counts: "facets "}); !errors.Is(err, ErrInvalid) {
		t.Errorf("an unknown mode listed: %v", err)
	}
}

// Until a library is complete the file type and the inbox read today's form; once it is, they
// read the stored extension and review date, and "all" adds no file-type predicate in either.
func TestWorkspaceFileTypeAndInboxReadTheStoredForm(t *testing.T) {
	today, params := ListQuery{FileType: "documents", Inbox: true}, map[string]any{}
	predicates, err := libraryPredicates(today, params, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(predicates[0], "(file_name.toLowerCase() LIKE :file_extension_0 OR ") || params["file_extension_0"] != "%.pdf" ||
		!slices.Contains(predicates, "source_key NOT IN (SELECT source_key FROM DocumentFields WHERE reviewed_at IS NOT NULL)") {
		t.Fatalf("today's form = %v, params %v", predicates, params)
	}
	if strings.Contains(strings.Join(predicates, " "), "df_") {
		t.Fatalf("today's form reads a stored property: %v", predicates)
	}

	params = map[string]any{}
	predicates, err = libraryPredicates(today, params, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(predicates, []string{"df_ext IN :file_extensions", "df_reviewed_at IS NULL"}) ||
		!slices.Equal(params["file_extensions"].([]string), fileTypeExtensions("documents")) || len(params) != 1 {
		t.Fatalf("the stored form = %v, params %v", predicates, params)
	}

	for _, stored := range []bool{false, true} {
		params = map[string]any{}
		predicates, err = libraryPredicates(ListQuery{FileType: "all"}, params, stored)
		if err != nil || len(predicates) != 0 || len(params) != 0 {
			t.Fatalf("all, stored %v: %v, params %v, %v", stored, predicates, params, err)
		}
	}
}

// A list resolves the database before it reads the mark, and refuses a query before either: a
// Store with no resolver would panic.
func TestWorkspaceRefusalsNeedNoDatabase(t *testing.T) {
	for _, q := range []ListQuery{{FileType: "other"}, {Unassigned: []string{"colour"}}, {SearchMode: "agent"}} {
		if _, err := New(nil).List(context.Background(), "owner", q); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v, want ErrInvalid", q, err)
		}
		if _, err := New(nil).Select(context.Background(), "owner", q, nil); !errors.Is(err, ErrInvalid) {
			t.Errorf("select %+v: %v, want ErrInvalid", q, err)
		}
	}
}
