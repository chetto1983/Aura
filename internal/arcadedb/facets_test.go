package arcadedb

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"strings"
	"testing"
)

const (
	typeFacet = `"df_type":{"type":"terms","source":"index","otherCount":0,"missing":4,` +
		`"buckets":[{"value":"lbl-a","count":2},{"value":"lbl-b","count":1}]}`
	tagsFacet = `"df_tags":{"type":"terms","source":"index","otherCount":0,"missing":6,"buckets":[{"value":"lbl-t","count":1}]}`
	exactMeta = `"meta":{"exact":true,"patched":0,"lagMs":0}`
)

func TestQueryTermFacetsSaysWhenTheCountsAreIncomplete(t *testing.T) {
	facets := func(members ...string) string { return `,"facets":{` + strings.Join(members, ",") + `}` }
	tagsWith := func(old, changed string) string { return strings.Replace(tagsFacet, old, changed, 1) }
	scanned := strings.NewReplacer(`"source":"index"`, `"source":"scan"`)
	for _, tc := range []struct {
		name, facets string
		complete     bool
		reason       string
	}{
		{name: "counted from the index", facets: facets(exactMeta, typeFacet, tagsFacet), complete: true},
		{name: "counted by the server's scan", facets: facets(exactMeta, scanned.Replace(typeFacet), scanned.Replace(tagsFacet)), complete: true},
		{name: "a facet is unavailable", reason: "fallback scans capped",
			facets: facets(exactMeta, typeFacet, `"df_tags":{"type":"terms","source":"unavailable","reason":"fallback scans capped"}`)},
		{name: "the counts are not exact", facets: facets(`"meta":{"exact":false,"patched":9,"lagMs":40}`, typeFacet, tagsFacet)},
		{name: "values left out", facets: facets(exactMeta, typeFacet, tagsWith(`"otherCount":0`, `"otherCount":3`))},
		{name: "a facet is absent", facets: facets(exactMeta, typeFacet)},
		{name: "no facets member", facets: ""},
		{name: "no meta", facets: facets(typeFacet, tagsFacet)},
		{name: "values left out not said", facets: facets(exactMeta, typeFacet, tagsWith(`"otherCount":0,`, ``))},
		{name: "matches with no value not said", facets: facets(exactMeta, typeFacet, tagsWith(`"missing":6,`, ``))},
		{name: "a bucket of no value", facets: facets(exactMeta, typeFacet, tagsWith(`"lbl-t"`, `null`))},
		{name: "no buckets", reason: "no counts", facets: facets(exactMeta, typeFacet, tagsWith(`,"buckets":[{"value":"lbl-t","count":1}]`, ``))},
		{name: "a value in two buckets", reason: "counted twice",
			facets: facets(exactMeta, typeFacet, tagsWith(`"buckets":[`, `"buckets":[{"value":"lbl-t","count":2},`))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := fakeServer(t, http.StatusOK, `{"result":[{"source_key":"a"},{"source_key":"b"}]`+tc.facets+`}`, nil)
			rows, got, err := mustClient(t, srv.URL).QueryTermFacets(context.Background(), "SELECT FROM x", nil, "df_type", "df_tags")
			if err != nil {
				t.Fatal(err)
			}
			if (got.Incomplete == "") != tc.complete || !strings.Contains(got.Incomplete, tc.reason) {
				t.Fatalf("Incomplete = %q, want complete %v, naming %q", got.Incomplete, tc.complete, tc.reason)
			}
			if !tc.complete {
				return
			}
			if len(rows) != 2 || rows[0]["source_key"] != "a" || rows[1]["source_key"] != "b" {
				t.Errorf("rows = %v", rows)
			}
			if f := got.ByProperty["df_type"]; !maps.Equal(f.Counts, map[string]int{"lbl-a": 2, "lbl-b": 1}) || f.Missing != 4 {
				t.Errorf("df_type = %+v", f)
			}
			if f := got.ByProperty["df_tags"]; !maps.Equal(f.Counts, map[string]int{"lbl-t": 1}) || f.Missing != 6 {
				t.Errorf("df_tags = %+v", f)
			}
		})
	}
}

func TestQueryTermFacetsReturnsTheServersRefusal(t *testing.T) {
	srv := fakeServer(t, http.StatusBadRequest, `{"error":"Cannot execute command","detail":"TOP too large"}`, nil)
	_, _, err := mustClient(t, srv.URL).QueryTermFacets(context.Background(), "SELECT FROM x", nil, "df_type")
	var refusal *ServerError
	if !errors.As(err, &refusal) || refusal.Status != http.StatusBadRequest {
		t.Fatalf("err = %v, want the server's 400", err)
	}
}
