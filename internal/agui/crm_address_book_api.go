package agui

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/redact"
)

// AddressBookSearch searches the person's own address book on the `mail` recipe's Gofer
// (internal/agent/mcptools/address_book.go), as the identity in ctx.
type AddressBookSearch interface {
	Search(ctx context.Context, query string) ([]mcp.AddressContact, error)
}

// SetAddressBook wires the address book the CRM import reads. Until then its route answers 503.
func (s *Server) SetAddressBook(book AddressBookSearch) {
	s.addressBook = book
}

// registerAddressBookRoute serves the address book beside the CRM it imports into: without the
// CRM there is nothing to import to, and crmRoute answers 503.
func (s *Server) registerAddressBookRoute(mux *http.ServeMux) {
	mux.HandleFunc("GET "+crmBase+"/address-book", s.crmRoute(s.handleAddressBook))
}

// handleAddressBook answers GET /api/crm/address-book?q=: the contacts whose name or address
// holds q, to pick from and import as people.
func (s *Server) handleAddressBook(w http.ResponseWriter, r *http.Request) {
	if s.addressBook == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "address_book_unavailable"})
		return
	}
	contacts, err := s.addressBook.Search(r.Context(), r.URL.Query().Get("q"))
	switch {
	case err == nil:
		writeJSONStatus(w, http.StatusOK, map[string]any{"contacts": contacts})
	case errors.Is(err, mcp.ErrAddressBookQuery):
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_query"})
	case errors.Is(err, mcp.ErrAddressBookUnavailable):
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "address_book_unavailable"})
	default:
		slog.Warn("crm: address book search failed", "err", redact.Line(err.Error()))
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "address_book_failed"})
	}
}
