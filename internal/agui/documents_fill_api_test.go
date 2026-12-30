package agui

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/onboarding"
)

func (f *fakeDocumentsStore) FillState(_ context.Context, id string, countWaiting bool) (docfields.FillState, error) {
	f.counted = countWaiting
	return f.state, errors.Join(f.note(id, "fill state"), f.stateErr)
}

func (f *fakeDocumentsStore) FillBefore(_ context.Context, id string) error {
	return errors.Join(f.note(id, "fill before"), f.stateErr)
}

func (f *fakeDocumentsStore) DismissCompanyLine(_ context.Context, id string) error {
	return errors.Join(f.note(id, "dismiss company line"), f.stateErr)
}

// The company line stands while Azienda is empty, papers wait and nobody dismissed it.
func TestTheLinesOverTheDocuments(t *testing.T) {
	for name, c := range map[string]struct {
		state   docfields.FillState
		company string
		before  float64
		needs   bool
	}{
		"nothing to say": {docfields.FillState{}, "", 0, false},
		"from before":    {docfields.FillState{Before: 120}, "", 120, false},
		"no firm":        {docfields.FillState{Waiting: 3}, "", 0, true},
		"only commas":    {docfields.FillState{Waiting: 3}, " , ; ", 0, true},
		"a firm":         {docfields.FillState{Waiting: 3}, "Brentasole", 0, false},
		"dismissed":      {docfields.FillState{Waiting: 3, CompanyLineDismissed: true}, "", 0, false},
		"both lines":     {docfields.FillState{Before: 1, Waiting: 1}, "", 1, true},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeDocumentsStore{state: c.state}
			s := documentsServer(store)
			s.SetProfileEditor(&fakeProfileEditor{stored: onboarding.Answers{Company: c.company}})
			code, body := documentsRequest(t, s, http.MethodGet, "/api/documents/fill", "")
			if code != http.StatusOK || body["before"] != c.before || body["needs_company"] != c.needs || store.identity != documentsOwner {
				t.Fatalf("%d %v for %q", code, body, store.identity)
			}
			// What waits is counted only for a profile that names no firm.
			if store.counted != (strings.Trim(c.company, " ,;") == "") {
				t.Fatalf("counted = %v with firm %q", store.counted, c.company)
			}
		})
	}
}

func TestTheLinesAreNotGuessed(t *testing.T) {
	for name, c := range map[string]struct {
		store   fakeDocumentsStore
		profile ProfileEditor
	}{
		"the library is away": {fakeDocumentsStore{stateErr: errors.New("away")}, &fakeProfileEditor{}},
		"the profile is away": {fakeDocumentsStore{state: docfields.FillState{Waiting: 1}}, &fakeProfileEditor{loadErr: errors.New("away")}},
	} {
		s := documentsServer(&c.store)
		s.SetProfileEditor(c.profile)
		if code, body := documentsRequest(t, s, http.MethodGet, "/api/documents/fill", ""); code != http.StatusInternalServerError || body["needs_company"] != nil {
			t.Errorf("%s: %d %v", name, code, body)
		}
	}
	// With no profile to read, nothing is asked of the person.
	s := documentsServer(&fakeDocumentsStore{state: docfields.FillState{Waiting: 1}})
	if code, body := documentsRequest(t, s, http.MethodGet, "/api/documents/fill", ""); code != http.StatusOK || body["needs_company"] != false {
		t.Errorf("no profiles: %d %v", code, body)
	}
}

func TestThePersonsWordOnTheLines(t *testing.T) {
	store := &fakeDocumentsStore{}
	s := documentsServer(store)
	for _, path := range []string{"/api/documents/fill/before", "/api/documents/fill/company-line"} {
		if code, body := documentsRequest(t, s, http.MethodPost, path, ""); code != http.StatusOK || body["ok"] != true {
			t.Fatalf("%s = %d %v", path, code, body)
		}
	}
	if !slices.Equal(store.calls, []string{"fill before", "dismiss company line"}) || store.identity != documentsOwner {
		t.Fatalf("calls %v for %q", store.calls, store.identity)
	}
}

// A bulk edit is not a document's own page, and no request can say that it is.
func TestOnlyADocumentsPageSaysThatValuesWereSeen(t *testing.T) {
	store := &fakeDocumentsStore{}
	s := documentsServer(store)
	code, _ := documentsRequest(t, s, http.MethodPost, "/api/documents/bulk", `{"selection":{"ids":["d1"]},"diff":{"remove":[{"field":"type","value_key":"t"}]}}`)
	if code != http.StatusOK || store.diff.OwnPage {
		t.Fatalf("bulk = %d, diff %+v", code, store.diff)
	}
	if code, _ = documentsRequest(t, s, http.MethodPatch, "/api/documents/d1", `{"remove":[],"OwnPage":true}`); code != http.StatusBadRequest {
		t.Fatalf("a request that says so = %d", code)
	}
}
