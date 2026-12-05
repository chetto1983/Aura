package mcp

import "errors"

// The cockpit's address book reads the person's own contacts from the `mail` recipe's Gofer
// (internal/agent/mcptools/address_book.go), to import them into the team CRM.
var (
	// ErrAddressBookUnavailable: the `mail` recipe is not installed, or not mounted right now.
	ErrAddressBookUnavailable = errors.New("the address book is not installed or not mounted")
	// ErrAddressBookQuery: an empty or overlong search. Gofer refuses an empty one itself.
	ErrAddressBookQuery = errors.New("the address book search is empty or too long")
	// ErrAddressBookUnreadable: an answer that is not search_contacts' measured shape.
	ErrAddressBookUnreadable = errors.New("the address book answer is unreadable")
)

// AddressContact is one of the person's own contacts, as the cockpit imports it.
type AddressContact struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Emails       []string `json:"emails"`
	Phones       []string `json:"phones"`
	Organization string   `json:"organization"`
	Title        string   `json:"title"`
}
