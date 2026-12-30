package agui

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/docfields/rules"
	"github.com/chetto1983/aura/internal/onboarding"
)

// looks is what the store was asked to look at again, for the owner, after what.
func (f *fakeDocumentsStore) looks() (changed []string, after string) {
	for i, call := range f.calls {
		if what, is := strings.CutPrefix(call, "look again: "); is {
			changed, after = append(changed, what), f.calls[i-1]
		}
	}
	return changed, after
}

// The review carries what the page showed, and the answer says whether the document is confirmed.
func TestTheReviewSaysWhatWasShown(t *testing.T) {
	for name, c := range map[string]struct {
		body    string
		changed bool
		code    int
		shown   []docfields.ValueRef
	}{
		"shown":                     {`{"shown":[{"field":"type","value_key":"new:Lettera"},{"field":"tag","value_key":"g"}]}`, false, http.StatusOK, []docfields.ValueRef{{Field: "type", ValueKey: "new:Lettera"}, {Field: "tag", ValueKey: "g"}}},
		"one changed since":         {`{"shown":[{"field":"type","value_key":"t"}]}`, true, http.StatusOK, []docfields.ValueRef{{Field: "type", ValueKey: "t"}}},
		"an empty page":             {`{"shown":[]}`, false, http.StatusOK, []docfields.ValueRef{}},
		"no body":                   {"", false, http.StatusBadRequest, nil},
		"a body that does not say":  {`{}`, false, http.StatusBadRequest, nil},
		"null":                      {`{"shown":null}`, false, http.StatusBadRequest, nil},
		"a field nobody knows here": {`{"shown":[],"all":true}`, false, http.StatusBadRequest, nil},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeDocumentsStore{changed: c.changed}
			code, body := documentsRequest(t, documentsServer(store), http.MethodPost, "/api/documents/d1/review", c.body)
			if code != c.code || !slices.Equal(store.shown, c.shown) || (store.shown == nil) != (c.shown == nil) {
				t.Fatalf("%d %v, shown %v", code, body, store.shown)
			}
			if code == http.StatusOK && body["confirmed"] != !c.changed || code != http.StatusOK && len(store.calls) != 0 {
				t.Fatalf("%v, calls %v", body, store.calls)
			}
		})
	}
}

// A type or a tag added, renamed or deleted, and a rule once it has run, make the waiting papers due again.
// A correspondent does not, nor a save that changes nothing.
func TestAChangedListLooksAgain(t *testing.T) {
	labels := []docfields.Label{
		{ID: "t1", Kind: docfields.KindType, Name: "Fattura", Algorithm: rules.Any, Pattern: "fattura"},
		{ID: "g1", Kind: docfields.KindTag, Name: "Furgone", Algorithm: rules.None},
		{ID: "c1", Kind: docfields.KindCounterparty, Name: "Ferrobruno"},
	}
	for name, c := range map[string]struct {
		method, id, body string
		want             []string
		after            string
	}{
		"a new type":              {http.MethodPost, "", `{"kind":"type","name":"Bolletta"}`, []string{"types"}, "save label"},
		"a new tag":               {http.MethodPost, "", `{"kind":"tag","name":"Casa","match_algorithm":"none"}`, []string{"tags"}, "save label"},
		"a new tag with a rule":   {http.MethodPost, "", `{"kind":"tag","name":"Casa","match_algorithm":"any","match_pattern":"casa"}`, []string{"tags"}, "run l-new"},
		"a new correspondent":     {http.MethodPost, "", `{"kind":"counterparty","name":"Verdi","match_algorithm":"any","match_pattern":"verdi"}`, nil, ""},
		"a renamed type":          {http.MethodPut, "/t1", `{"kind":"type","name":"Fatture","match_algorithm":"any","match_pattern":"fattura"}`, []string{"types"}, "run t1"},
		"a renamed tag":           {http.MethodPut, "/g1", `{"kind":"tag","name":"Camion","match_algorithm":"none"}`, []string{"tags"}, "save label"},
		"a renamed correspondent": {http.MethodPut, "/c1", `{"kind":"counterparty","name":"Ferro"}`, nil, ""},
		"another rule":            {http.MethodPut, "/t1", `{"kind":"type","name":"Fattura","match_algorithm":"any","match_pattern":"invoice"}`, []string{"types"}, "run t1"},
		"no rule any more":        {http.MethodPut, "/t1", `{"kind":"type","name":"Fattura","match_algorithm":"none"}`, nil, ""},
		"nothing changed":         {http.MethodPut, "/t1", `{"kind":"type","name":"Fattura","match_algorithm":"any","match_pattern":"fattura"}`, nil, ""},
		"a deleted type":          {http.MethodDelete, "/t1", "", []string{"types"}, "delete label t1"},
		"a deleted tag":           {http.MethodDelete, "/g1", "", []string{"tags"}, "delete label g1"},
		"a deleted correspondent": {http.MethodDelete, "/c1", "", nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			for _, down := range []error{nil, errors.New("arcadedb is away")} {
				store := &fakeDocumentsStore{labels: labels, lookErr: down}
				code, _ := documentsRequest(t, documentsServer(store), c.method, "/api/documents/labels"+c.id, c.body)
				if got, after := store.looks(); code != http.StatusOK || !slices.Equal(got, c.want) || after != c.after || store.identity != documentsOwner {
					t.Fatalf("%d, looked again at %v after %q; calls %v", code, got, after, store.calls)
				}
			}
			store := &fakeDocumentsStore{labels: labels, missing: []string{cmp.Or(strings.TrimPrefix(c.id, "/"), "l-new")}}
			if code, _ := documentsRequest(t, documentsServer(store), c.method, "/api/documents/labels"+c.id, c.body); code != http.StatusNotFound {
				t.Fatalf("a refused change = %d", code)
			}
			if got, _ := store.looks(); got != nil {
				t.Fatalf("a refused change looked again at %v", got)
			}
		})
	}
}

// The new name is on the list also when its rule could not run.
func TestALabelWhoseRuleFailsIsLookedForAgain(t *testing.T) {
	store := &fakeDocumentsStore{ruleErr: errors.New("arcadedb is away")}
	code, _ := documentsRequest(t, documentsServer(store), http.MethodPost, "/api/documents/labels", `{"kind":"type","name":"Bolletta","match_algorithm":"any","match_pattern":"bolletta"}`)
	if got, _ := store.looks(); code < 500 || !slices.Equal(got, []string{"types"}) {
		t.Fatalf("%d, looked again at %v", code, got)
	}
}

// The papers are read against the person's name and firms: a profile saved with others looks again, one
// saved as it was does not.
func TestAChangedNameOrFirmLooksAgain(t *testing.T) {
	stored := onboarding.Answers{Name: "Davide Prova", Company: "Brentasole, Sorgente", Role: "tecnico"}
	for name, c := range map[string]struct {
		doc    ProfileDoc
		editor fakeProfileEditor
		want   int
	}{
		"nothing changed":  {ProfileDoc{Name: "Davide Prova", Company: " Brentasole, Sorgente ", Role: "tecnico"}, fakeProfileEditor{}, 0},
		"another role":     {ProfileDoc{Name: "Davide Prova", Company: "Brentasole, Sorgente", Role: "capo"}, fakeProfileEditor{}, 0},
		"another firm":     {ProfileDoc{Name: "Davide Prova", Company: "Brentasole"}, fakeProfileEditor{}, 1},
		"another name":     {ProfileDoc{Name: "Davide", Company: "Brentasole, Sorgente"}, fakeProfileEditor{}, 1},
		"no firm any more": {ProfileDoc{Name: "Davide Prova"}, fakeProfileEditor{}, 1},
		"not known":        {ProfileDoc{Name: "Davide Prova", Company: "Brentasole, Sorgente"}, fakeProfileEditor{loadErr: errors.New("away")}, 1},
		"not saved":        {ProfileDoc{Name: "Davide"}, fakeProfileEditor{saveErr: errors.New("away")}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			c.editor.stored = stored
			store := &fakeDocumentsStore{calls: []string{"start"}}
			rr, r := profileReq(t, http.MethodPut, c.doc, "op-1")
			(&Server{profiles: &c.editor, documents: store}).handleProfilePut(rr, r)
			if got, _ := store.looks(); len(got) != c.want || c.want > 0 && (got[0] != "profile" || store.identity != "op-1") {
				t.Fatalf("looked again at %v for %q", got, store.identity)
			}
			rr, r = profileReq(t, http.MethodPut, c.doc, "op-1")
			(&Server{profiles: &c.editor}).handleProfilePut(rr, r)
			if (rr.Code == http.StatusOK) != (c.editor.saveErr == nil) {
				t.Fatalf("with no documents: %d", rr.Code)
			}
		})
	}
}

// The phone closed the page once its change was saved: the look is still asked for, and an ArcadeDB that
// does not answer holds the save no longer than a few seconds.
func TestAClosedPageStillLooksAgain(t *testing.T) {
	store := &fakeDocumentsStore{}
	_, r := profileReq(t, http.MethodPut, ProfileDoc{Name: "Davide"}, "op-1")
	ctx, closed := context.WithCancel(r.Context())
	closed()
	(&Server{profiles: &fakeProfileEditor{}, documents: store}).handleProfilePut(httptest.NewRecorder(), r.WithContext(ctx))
	if len(store.calls) != 1 || store.lookGone != nil || store.lookLeft <= 0 || store.lookLeft > 5*time.Second {
		t.Fatalf("calls %v, gone %v, for %s", store.calls, store.lookGone, store.lookLeft)
	}
}

func TestTheFirstProfileLooksAgain(t *testing.T) {
	for body, c := range map[string]struct {
		err  error
		want int
	}{
		`{"name":"Davide","company":"Brentasole"}`: {nil, 1}, `{"name":"Davide"}`: {nil, 1}, `{}`: {nil, 0},
		`{"name":"Prova"}`: {errors.New("away"), 0},
	} {
		store := &fakeDocumentsStore{calls: []string{"start"}}
		s := &Server{onboarding: &fakeOnboarding{profileErr: c.err}, documents: store}
		rr := httptest.NewRecorder()
		s.handleProfileSubmit(rr, withPrincipal(httptest.NewRequest(http.MethodPost, "/api/onboarding/profile", strings.NewReader(body)), "op-1"))
		if got, _ := store.looks(); len(got) != c.want {
			t.Fatalf("%s: %d %s, looked again at %v", body, rr.Code, rr.Body, got)
		}
	}
}
