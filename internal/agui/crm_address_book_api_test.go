package agui

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

type stubAddressBook struct {
	contacts []mcp.AddressContact
	err      error
	calls    [][2]string // identity, query
}

func (s *stubAddressBook) Search(ctx context.Context, query string) ([]mcp.AddressContact, error) {
	s.calls = append(s.calls, [2]string{identityctx.IdentityID(ctx), query})
	return s.contacts, s.err
}

func addressBookServer(crm bool, book AddressBookSearch) http.Handler {
	s := NewServer(&scriptedRunner{}, &fakeConvStore{}, ServerConfig{})
	if crm {
		s.SetCRM(&stubCRM{})
	}
	if book != nil {
		s.SetAddressBook(book)
	}
	return s.Mux()
}

func TestAddressBookSearchesAsTheIdentity(t *testing.T) {
	book := &stubAddressBook{contacts: []mcp.AddressContact{{ID: "c1", Name: "Rubrica Uno",
		Emails: []string{"rubrica.uno@aura.test"}, Phones: []string{}}}}
	rec := crmSend(t, addressBookServer(true, book), http.MethodGet, "/api/crm/address-book?q=rubrica+uno", "", "")
	want := `{"contacts":[{"id":"c1","name":"Rubrica Uno","emails":["rubrica.uno@aura.test"],"phones":[],"organization":"","title":""}]}`
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
	if len(book.calls) != 1 || book.calls[0] != [2]string{"id-1", "rubrica uno"} {
		t.Fatalf("calls = %v", book.calls)
	}
}

func TestAddressBookKeepsItsFailuresApart(t *testing.T) {
	for _, c := range []struct {
		name   string
		crm    bool
		book   AddressBookSearch
		status int
		code   string
	}{
		{"no address book", true, nil, http.StatusServiceUnavailable, "address_book_unavailable"},
		{"no crm to import into", false, &stubAddressBook{}, http.StatusServiceUnavailable, "crm_unavailable"},
		{"mail not mounted", true, &stubAddressBook{err: mcp.ErrAddressBookUnavailable}, http.StatusServiceUnavailable, "address_book_unavailable"},
		{"empty query", true, &stubAddressBook{err: mcp.ErrAddressBookQuery}, http.StatusBadRequest, "invalid_query"},
		{"gofer failed", true, &stubAddressBook{err: errors.New("dial tcp: refused")}, http.StatusBadGateway, "address_book_failed"},
		{"gofer answered nonsense", true, &stubAddressBook{err: mcp.ErrAddressBookUnreadable}, http.StatusBadGateway, "address_book_failed"},
	} {
		rec := crmSend(t, addressBookServer(c.crm, c.book), http.MethodGet, "/api/crm/address-book?q=x", "", "")
		if rec.Code != c.status || crmErrorCode(t, rec)["error"] != c.code {
			t.Errorf("%s: got %d %s, want %d %s", c.name, rec.Code, rec.Body.String(), c.status, c.code)
		}
	}
}
