package agui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/docfields"
)

const documentsOwner = "44444444-4444-4444-8444-444444444444"

// fakeDocumentsStore records what each route asked of the store, under which identity. Another
// identity's document is not in its library: any id in missing answers ErrNotFound.
type fakeDocumentsStore struct {
	identity  string
	calls     []string
	query     docfields.ListQuery
	exclude   []string
	ids       []string
	diff      docfields.Diff
	shown     []docfields.ValueRef
	changed   bool
	labels    []docfields.Label
	ruleErr   error
	lookErr   error
	lookLeft  time.Duration
	lookGone  error
	label     docfields.Label
	field     docfields.CustomField
	selection []string
	missing   []string
	state     docfields.FillState
	stateErr  error
	counted   bool
}

func (f *fakeDocumentsStore) note(identity, call string, ids ...string) error {
	f.identity = identity
	f.calls = append(f.calls, call)
	for _, id := range ids {
		if slices.Contains(f.missing, id) {
			return fmt.Errorf("%s: %w", call, docfields.ErrNotFound)
		}
	}
	return nil
}

// List answers as the store does: the rows unless only the total was asked, the total unless
// none was, and the facets only by default.
func (f *fakeDocumentsStore) List(_ context.Context, id string, q docfields.ListQuery) (docfields.ListResult, error) {
	f.query = q
	result := docfields.ListResult{Rows: []docfields.DocumentRow{{ID: "d1", Values: []docfields.Value{}}}, Total: 1}
	switch q.Counts {
	case docfields.CountFacets:
		result.Facets = docfields.Facets{"type": {"t1": 1}}
	case docfields.CountOnly:
		result.Rows = []docfields.DocumentRow{}
	case docfields.CountNone:
		result.Total = 0
	}
	return result, f.note(id, "list")
}

func (f *fakeDocumentsStore) Select(_ context.Context, id string, q docfields.ListQuery, exclude []string) ([]string, error) {
	f.query, f.exclude = q, exclude
	return f.selection, f.note(id, "select")
}

func (f *fakeDocumentsStore) Document(_ context.Context, id, documentID string) (docfields.DocumentDetail, error) {
	return docfields.DocumentDetail{ID: documentID, SourceKey: "docs/" + documentID + ".pdf"},
		f.note(id, "document", documentID)
}

func (f *fakeDocumentsStore) DocumentFile(ctx context.Context, id, documentID string) (docfields.DocumentRow, error) {
	doc, err := f.Document(ctx, id, documentID)
	return doc.DocumentRow, err
}

// Neighbors answers the document's place in the fake's list: d1 first, then d2.
func (f *fakeDocumentsStore) Neighbors(_ context.Context, id, documentID string, q docfields.ListQuery) (docfields.Neighbors, error) {
	f.query, f.ids = q, []string{documentID}
	err := f.note(id, "neighbors", documentID)
	switch documentID {
	case "d1":
		first := 0
		return docfields.Neighbors{Position: &first, Next: "d2"}, err
	case "d2":
		second := 1
		return docfields.Neighbors{Position: &second, Previous: "d1"}, err
	}
	return docfields.Neighbors{}, err
}

func (f *fakeDocumentsStore) Similar(_ context.Context, id, documentID string) (docfields.Similar, error) {
	return docfields.Similar{Documents: []docfields.DocumentRef{{ID: "d2", FileName: "b.pdf"}}, Legs: "dense"},
		f.note(id, "similar", documentID)
}

func (f *fakeDocumentsStore) ApplyToDocuments(_ context.Context, id string, ids []string, d docfields.Diff) error {
	f.ids, f.diff = ids, d
	return f.note(id, "apply", ids...)
}

func (f *fakeDocumentsStore) ReviewDocument(_ context.Context, id, documentID string, shown []docfields.ValueRef) (bool, error) {
	f.ids, f.shown = []string{documentID}, shown
	return !f.changed, f.note(id, "review", documentID)
}

func (f *fakeDocumentsStore) LookAgain(ctx context.Context, id string, changed docfields.Change) error {
	deadline, _ := ctx.Deadline()
	f.lookLeft, f.lookGone = time.Until(deadline), ctx.Err()
	return errors.Join(f.note(id, "look again: "+string(changed)), f.lookErr)
}

func (f *fakeDocumentsStore) FieldsChangedAt(_ context.Context, id string) (string, error) {
	return "2026-12-28T10:00:00Z", f.note(id, "fields changed at", id)
}

func (f *fakeDocumentsStore) Labels(_ context.Context, id string, kind docfields.Kind) ([]docfields.Label, error) {
	if f.labels != nil {
		return slices.DeleteFunc(slices.Clone(f.labels), func(l docfields.Label) bool { return l.Kind != kind }), f.note(id, "labels "+string(kind))
	}
	return []docfields.Label{{ID: "l1", Kind: kind, Name: "Fattura"}}, f.note(id, "labels "+string(kind))
}

func (f *fakeDocumentsStore) SaveLabel(_ context.Context, id string, in docfields.Label) (docfields.Label, error) {
	f.label = in
	if in.ID == "" {
		in.ID = "l-new"
	}
	return in, f.note(id, "save label", in.ID)
}

func (f *fakeDocumentsStore) DeleteLabel(_ context.Context, id, labelID string) error {
	return f.note(id, "delete label "+labelID, labelID)
}

func (f *fakeDocumentsStore) RunRule(_ context.Context, id, labelID string) (docfields.PassResult, error) {
	return docfields.PassResult{Documents: 40, Suggested: 3}, errors.Join(f.note(id, "run "+labelID, labelID), f.ruleErr)
}

func (f *fakeDocumentsStore) CustomFields(_ context.Context, id string) ([]docfields.CustomField, error) {
	return []docfields.CustomField{{ID: "cf1", Name: "Stato", DataType: docfields.CustomText}}, f.note(id, "custom fields")
}

func (f *fakeDocumentsStore) SaveCustomField(_ context.Context, id string, in docfields.CustomField) (docfields.CustomField, error) {
	f.field = in
	if in.ID == "" {
		in.ID = "cf-new"
	}
	return in, f.note(id, "save custom field", in.ID)
}

func (f *fakeDocumentsStore) DeleteCustomField(_ context.Context, id, fieldID string) error {
	return f.note(id, "delete custom field "+fieldID, fieldID)
}

func documentsServer(store documentsStore) *Server {
	s := NewServer(nil, nil, ServerConfig{})
	if store != nil {
		s.SetDocumentFieldsStore(store)
	}
	return s
}

func documentsRequest(t *testing.T, s *Server, method, path, body string) (int, map[string]any) {
	t.Helper()
	rec := policyRequest(t, s, method, path, body, documentsOwner)
	return rec.Code, decodeBoard[map[string]any](t, rec)
}

func TestDocumentsRoutesAnswer503Unwired(t *testing.T) {
	s := documentsServer(nil)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/documents", ""},
		{http.MethodGet, "/api/documents/d1", ""},
		{http.MethodGet, "/api/documents/d1/neighbors", ""},
		{http.MethodPatch, "/api/documents/d1", `{}`},
		{http.MethodPost, "/api/documents/d1/review", ""},
		{http.MethodGet, "/api/documents/d1/notes", ""},
		{http.MethodPost, "/api/documents/d1/notes", `{"text":"x"}`},
		{http.MethodDelete, "/api/documents/d1/notes/n1", ""},
		{http.MethodPost, "/api/documents/bulk", `{}`},
		{http.MethodGet, "/api/documents/labels?kind=type", ""},
		{http.MethodPost, "/api/documents/labels", `{}`},
		{http.MethodPut, "/api/documents/labels/l1", `{}`},
		{http.MethodDelete, "/api/documents/labels/l1", ""},
		{http.MethodGet, "/api/documents/custom-fields", ""},
		{http.MethodPost, "/api/documents/custom-fields", `{}`},
		{http.MethodPut, "/api/documents/custom-fields/cf1", `{}`},
		{http.MethodDelete, "/api/documents/custom-fields/cf1", ""},
		{http.MethodGet, "/api/documents/trash", ""},
		{http.MethodPost, "/api/documents/d1/trash", ""},
		{http.MethodPut, "/api/documents/d1/title", `{"title":"x"}`},
		{http.MethodGet, "/api/documents/fill", ""},
		{http.MethodPost, "/api/documents/fill/before", ""},
		{http.MethodPost, "/api/documents/fill/company-line", ""},
	} {
		if code, body := documentsRequest(t, s, c.method, c.path, c.body); code != http.StatusServiceUnavailable || body["error"] != "documents_unavailable" {
			t.Errorf("%s %s = %d %v, want 503 documents_unavailable", c.method, c.path, code, body)
		}
	}
}

// The library is the principal's own: no route takes an identity, and the filters arrive as the
// list's query parameters.
func TestDocumentsListReadsTheFilterAndThePrincipal(t *testing.T) {
	store := &fakeDocumentsStore{}
	code, body := documentsRequest(t, documentsServer(store), http.MethodGet,
		"/api/documents?type=t1&type=t2&tags=g1&tags_mode=all&date_from=2026-01-01&include_unreviewed=false"+
			"&note=fornitore&sort=-indexed_at&offset=50&limit=25&identity=someone-else", "")
	if code != http.StatusOK || body["total"] != float64(1) {
		t.Fatalf("list = %d %v", code, body)
	}
	q := store.query
	if store.identity != documentsOwner || !slices.Equal(q.Fields.Types, []string{"t1", "t2"}) || !slices.Equal(q.Fields.Tags, []string{"g1"}) ||
		!q.Fields.TagsAll || q.Fields.DateFrom != "2026-01-01" || q.Fields.IncludeUnreviewed || q.Note != "fornitore" ||
		q.Sort != "-indexed_at" || q.Offset != 50 || q.Limit != 25 {
		t.Fatalf("identity %s, query %+v", store.identity, q)
	}
	if code, _ := documentsRequest(t, documentsServer(&fakeDocumentsStore{}), http.MethodGet, "/api/documents?limit=many", ""); code != http.StatusBadRequest {
		t.Fatalf("a limit that is no number = %d, want 400", code)
	}
	unfiltered := &fakeDocumentsStore{}
	documentsRequest(t, documentsServer(unfiltered), http.MethodGet, "/api/documents", "")
	if !unfiltered.query.Fields.IncludeUnreviewed {
		t.Fatal("include_unreviewed did not default to true")
	}
}

// counts shapes the answer: a count the request did not ask for is absent, never a zero.
func TestDocumentsListAnswersWhatItsCountsAsk(t *testing.T) {
	for _, c := range []struct {
		counts string
		keys   []string
		rows   int
	}{
		{"", []string{"facets", "rows", "total"}, 1},
		{"&counts=facets", []string{"facets", "rows", "total"}, 1},
		{"&counts=total", []string{"rows", "total"}, 1},
		{"&counts=only", []string{"rows", "total"}, 0},
		{"&counts=none", []string{"rows"}, 1},
	} {
		store := &fakeDocumentsStore{}
		code, body := documentsRequest(t, documentsServer(store), http.MethodGet, "/api/documents?limit=5"+c.counts, "")
		rows, isList := body["rows"].([]any)
		if keys := slices.Sorted(maps.Keys(body)); code != http.StatusOK || !slices.Equal(keys, c.keys) || !isList || len(rows) != c.rows {
			t.Errorf("counts %q = %d %v, want the keys %v and %d rows", c.counts, code, body, c.keys, c.rows)
		}
		if _, counted := body["total"]; counted && body["total"] != float64(1) {
			t.Errorf("counts %q: total %v", c.counts, body["total"])
		}
	}
	store := &fakeDocumentsStore{}
	if code, body := documentsRequest(t, documentsServer(store), http.MethodGet, "/api/documents?counts=some", ""); code != http.StatusBadRequest || len(store.calls) != 0 {
		t.Fatalf("counts=some = %d %v, store asked %v", code, body, store.calls)
	}
	// A total of zero that was asked for is said: it is the filter admitting nothing.
	for mode, want := range map[docfields.CountMode]string{docfields.CountTotal: `{"rows":[],"total":0}`, docfields.CountOnly: `{"rows":[],"total":0}`, docfields.CountNone: `{"rows":[]}`} {
		raw, err := json.Marshal(documentsAnswer(mode, docfields.ListResult{Rows: []docfields.DocumentRow{}}))
		if err != nil || string(raw) != want {
			t.Errorf("%q answers %s, %v; want %s", mode, raw, err, want)
		}
	}
}

// The neighbours are the principal's, of the document the path names, in the list the query names
// as it names the list itself. The answer is the store's: a position of 0 is said, and a document
// the list does not hold is {}.
func TestDocumentsNeighborsReadTheListsQuery(t *testing.T) {
	store := &fakeDocumentsStore{}
	s := documentsServer(store)
	for path, want := range map[string]string{
		"/api/documents/d1/neighbors?inbox=true&file_type=all&sort=file_name&offset=25&limit=25&identity=someone-else": `{"position":0,"next":"d2"}`,
		"/api/documents/d2/neighbors?q=fattura":          `{"position":1,"previous":"d1"}`,
		"/api/documents/gone/neighbors?sort=-indexed_at": `{}`,
	} {
		rec := policyRequest(t, s, http.MethodGet, path, "", documentsOwner)
		if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != want {
			t.Errorf("%s = %d %s, want %s", path, rec.Code, got, want)
		}
	}
	documentsRequest(t, s, http.MethodGet, "/api/documents/d1/neighbors?inbox=true&file_type=all&sort=file_name&offset=25&limit=25", "")
	if q := store.query; store.identity != documentsOwner || !slices.Equal(store.ids, []string{"d1"}) || !q.Inbox || q.FileType != "all" ||
		q.Sort != "file_name" || q.Offset != 25 || q.Limit != 25 || !q.Fields.IncludeUnreviewed {
		t.Fatalf("identity %s, ids %v, query %+v", store.identity, store.ids, q)
	}
	for _, bad := range []string{"sort=size", "limit=many", "counts=some", "file_type=movies"} {
		refused := &fakeDocumentsStore{}
		if code, _ := documentsRequest(t, documentsServer(refused), http.MethodGet, "/api/documents/d1/neighbors?"+bad, ""); code != http.StatusBadRequest || len(refused.calls) != 0 {
			t.Errorf("%s = %d, store asked %v; want 400 and no call", bad, code, refused.calls)
		}
	}
	failing := &fakeDocumentsStore{missing: []string{"d1"}}
	if code, _ := documentsRequest(t, documentsServer(failing), http.MethodGet, "/api/documents/d1/neighbors", ""); code != http.StatusNotFound {
		t.Errorf("a store error = %d, want its kind's status", code)
	}
}

func TestDocumentsPatchAppliesTheDiffToThatDocument(t *testing.T) {
	store := &fakeDocumentsStore{}
	code, _ := documentsRequest(t, documentsServer(store), http.MethodPatch, "/api/documents/d1",
		`{"set":[{"field":"type","value_key":"t1"}],"remove":[{"field":"tag","value_key":"g1"}]}`)
	if code != http.StatusOK || !slices.Equal(store.ids, []string{"d1"}) || len(store.diff.Set) != 1 ||
		store.diff.Set[0].ValueKey != "t1" || store.diff.Remove[0].ValueKey != "g1" || !store.diff.OwnPage {
		t.Fatalf("patch = %d, ids %v, diff %+v", code, store.ids, store.diff)
	}
	if code, _ := documentsRequest(t, documentsServer(store), http.MethodPatch, "/api/documents/d1", `{"set":[],"owner":"x"}`); code != http.StatusBadRequest {
		t.Fatalf("an unknown field = %d, want 400", code)
	}
	if code, _ := documentsRequest(t, documentsServer(store), http.MethodPost, "/api/documents/d1/review", `{"shown":[]}`); code != http.StatusOK || store.calls[len(store.calls)-1] != "review" {
		t.Fatalf("review = %d, calls %v", code, store.calls)
	}
}

func TestDocumentsSimilarAnswersTheRankedNamesForThePrincipal(t *testing.T) {
	store := &fakeDocumentsStore{}
	code, body := documentsRequest(t, documentsServer(store), http.MethodGet, "/api/documents/d1/similar", "")
	documents, _ := body["documents"].([]any)
	if code != http.StatusOK || body["legs"] != "dense" || len(documents) != 1 {
		t.Fatalf("similar = %d %v", code, body)
	}
	if first, _ := documents[0].(map[string]any); first["id"] != "d2" || first["file_name"] != "b.pdf" {
		t.Fatalf("similar documents = %v", documents)
	}
	if store.identity != documentsOwner || store.calls[len(store.calls)-1] != "similar" {
		t.Fatalf("store asked as %q: %v", store.identity, store.calls)
	}
}

// Another identity's document is not found, never forbidden: the answer must not tell the two
// apart.
func TestDocumentsAnotherIdentitysDocumentIs404(t *testing.T) {
	store := &fakeDocumentsStore{missing: []string{"theirs"}}
	s := documentsServer(store)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/documents/theirs", ""},
		{http.MethodPatch, "/api/documents/theirs", `{"set":[{"field":"tag","value_key":"g"}]}`},
		{http.MethodPost, "/api/documents/theirs/review", `{"shown":[]}`},
		{http.MethodGet, "/api/documents/theirs/similar", ""},
		{http.MethodPost, "/api/documents/bulk", `{"selection":{"ids":["mine","theirs"]},"diff":{"set":[{"field":"tag","value_key":"g"}]}}`},
	} {
		if code, body := documentsRequest(t, s, c.method, c.path, c.body); code != http.StatusNotFound || body["error"] != "not_found" {
			t.Errorf("%s %s = %d %v, want 404 not_found", c.method, c.path, code, body)
		}
	}
}

// "Select all in the filter", then Apply after the result changed: the store's count at apply
// time differs from the one the operator confirmed, so nothing is written and the new count comes
// back (Review Focus 2).
func TestDocumentsBulkRefusesAChangedCount(t *testing.T) {
	store := &fakeDocumentsStore{selection: []string{"d1", "d2", "d3", "d4"}}
	s := documentsServer(store)
	bulk := `{"selection":{"filter":{"type":["t1"],"include_unreviewed":false},"exclude":["d9"],"expected_count":%d},` +
		`"diff":{"set":[{"field":"tag","value_key":"g1"}]}}`
	code, body := documentsRequest(t, s, http.MethodPost, "/api/documents/bulk", fmt.Sprintf(bulk, 3))
	if code != http.StatusConflict || body["error"] != "count_changed" || body["count"] != float64(4) || slices.Contains(store.calls, "apply") {
		t.Fatalf("stale bulk = %d %v, calls %v", code, body, store.calls)
	}
	if !slices.Equal(store.query.Fields.Types, []string{"t1"}) || store.query.Fields.IncludeUnreviewed || !slices.Equal(store.exclude, []string{"d9"}) {
		t.Fatalf("selection query %+v, exclude %v", store.query, store.exclude)
	}
	code, body = documentsRequest(t, s, http.MethodPost, "/api/documents/bulk", fmt.Sprintf(bulk, 4))
	if code != http.StatusOK || body["applied"] != float64(4) || !slices.Equal(store.ids, store.selection) {
		t.Fatalf("bulk = %d %v, applied to %v", code, body, store.ids)
	}
	for _, raw := range []string{
		`{"selection":{"ids":["d1"],"filter":{}},"diff":{}}`,
		`{"selection":{},"diff":{}}`,
		`{"selection":{"filter":{}},"diff":{}}`,
	} {
		if code, _ := documentsRequest(t, s, http.MethodPost, "/api/documents/bulk", raw); code != http.StatusBadRequest {
			t.Errorf("bulk %s = %d, want 400", raw, code)
		}
	}
}

func TestDocumentsLabelsAndCustomFields(t *testing.T) {
	store := &fakeDocumentsStore{}
	s := documentsServer(store)
	if code, _ := documentsRequest(t, s, http.MethodGet, "/api/documents/labels?kind=counterparty", ""); code != http.StatusOK ||
		store.calls[0] != "labels counterparty" {
		t.Fatalf("list labels = %d, calls %v", code, store.calls)
	}
	code, body := documentsRequest(t, s, http.MethodPost, "/api/documents/labels",
		`{"kind":"type","name":"Fattura","match_algorithm":"any","match_pattern":"fattura","case_insensitive":true}`)
	if code != http.StatusOK || store.label.Pattern != "fattura" || body["suggested"] != float64(3) || !slices.Contains(store.calls, "run l-new") {
		t.Fatalf("save label with a rule = %d %v, calls %v", code, body, store.calls)
	}
	if code, _ := documentsRequest(t, s, http.MethodPut, "/api/documents/labels/l7", `{"id":"l3","kind":"tag","name":"x"}`); code != http.StatusOK || store.label.ID != "l7" {
		t.Fatalf("update label = %d, saved %+v", code, store.label)
	}
	before := len(store.calls)
	documentsRequest(t, s, http.MethodPut, "/api/documents/labels/l8", `{"kind":"tag","name":"senza regola"}`)
	if slices.ContainsFunc(store.calls[before:], func(call string) bool { return strings.HasPrefix(call, "run") }) {
		t.Fatalf("a label without a rule ran one: %v", store.calls[before:])
	}
	if code, _ := documentsRequest(t, s, http.MethodDelete, "/api/documents/labels/l7", ""); code != http.StatusOK {
		t.Fatalf("delete label = %d", code)
	}
	if code, _ := documentsRequest(t, s, http.MethodPost, "/api/documents/custom-fields", `{"name":"Stato","data_type":"select","options":["pagata"]}`); code != http.StatusOK ||
		store.field.Name != "Stato" || store.field.Options[0] != "pagata" {
		t.Fatalf("save custom field = %d, saved %+v", code, store.field)
	}
	if code, _ := documentsRequest(t, s, http.MethodPut, "/api/documents/custom-fields/cf9", `{"name":"Numero","data_type":"text"}`); code != http.StatusOK || store.field.ID != "cf9" {
		t.Fatalf("update custom field = %d, saved %+v", code, store.field)
	}
	if code, _ := documentsRequest(t, s, http.MethodDelete, "/api/documents/custom-fields/cf9", ""); code != http.StatusOK {
		t.Fatalf("delete custom field = %d", code)
	}
	if code, body := documentsRequest(t, s, http.MethodGet, "/api/documents/custom-fields", ""); code != http.StatusOK || body["fields"] == nil {
		t.Fatalf("list custom fields = %d %v", code, body)
	}
}

func TestDocumentsStoreErrorsAnswerByKind(t *testing.T) {
	for _, c := range []struct {
		err  error
		code int
		name string
	}{
		{docfields.ErrNotFound, http.StatusNotFound, "not_found"},
		{fmt.Errorf("wrapped: %w", docfields.ErrInvalid), http.StatusBadRequest, "invalid"},
		{fmt.Errorf("%w: %w", docfields.ErrInvalid, docfields.ErrNameTaken), http.StatusBadRequest, "name_taken"},
		{errors.New("arcadedb down"), http.StatusInternalServerError, "internal"},
	} {
		rec := httptest.NewRecorder()
		writeDocumentsError(rec, c.err)
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), `"error":"`+c.name+`"`) {
			t.Errorf("%v = %d %s", c.err, rec.Code, rec.Body.String())
		}
	}
}

// Exclude, "Non assegnata" and the search box ride the same filter, in the list's query and in a
// bulk selection's body alike.
func TestDocumentsFilterCarriesExclusionsAndSearch(t *testing.T) {
	store := &fakeDocumentsStore{}
	s := documentsServer(store)
	documentsRequest(t, s, http.MethodGet, "/api/documents?type_not=t9&counterparty_not=c9&tags_not=g9&unassigned=tags&unassigned=type&q=fattura", "")
	q := store.query
	if !slices.Equal(q.Exclude.Types, []string{"t9"}) || !slices.Equal(q.Exclude.Counterparties, []string{"c9"}) ||
		!slices.Equal(q.Exclude.Tags, []string{"g9"}) || !slices.Equal(q.Unassigned, []string{"tags", "type"}) || q.Search != "fattura" {
		t.Fatalf("query = %+v", q)
	}
	store.selection = []string{"d1"}
	documentsRequest(t, s, http.MethodPost, "/api/documents/bulk",
		`{"selection":{"filter":{"tags_not":["g9"],"unassigned":["type"],"q":"nota"},"expected_count":1},"diff":{}}`)
	if q := store.query; !slices.Equal(q.Exclude.Tags, []string{"g9"}) || !slices.Equal(q.Unassigned, []string{"type"}) || q.Search != "nota" {
		t.Fatalf("bulk query = %+v", q)
	}
}

// filledStore is the fake whose documents Aura has read, or not.
type filledStore struct{ *fakeDocumentsStore }

func (f filledStore) List(context.Context, string, docfields.ListQuery) (docfields.ListResult, error) {
	return docfields.ListResult{Rows: []docfields.DocumentRow{{ID: "d1", Fill: "filled"}, {ID: "d2"}}}, nil
}

func (f filledStore) Document(context.Context, string, string) (docfields.DocumentDetail, error) {
	return docfields.DocumentDetail{ID: "d1", Fill: "skipped"}, nil
}

func TestDocumentsSayWhetherAuraHasReadThem(t *testing.T) {
	server := documentsServer(filledStore{&fakeDocumentsStore{}})
	read := func(path string) string {
		t.Helper()
		rec := policyRequest(t, server, http.MethodGet, path, "", documentsOwner)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %d: %s", path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	if body := read("/api/documents?counts=none"); strings.Count(body, `"fill"`) != 1 || !strings.Contains(body, `"fill":"filled"`) {
		t.Fatalf("list: %s", body)
	}
	if body := read("/api/documents/d1"); !strings.Contains(body, `"fill":"skipped"`) {
		t.Fatalf("detail: %s", body)
	}
}
