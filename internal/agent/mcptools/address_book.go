package mcptools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/mcp"
)

// addressBookTool is the one Gofer tool the cockpit's address book reaches.
const addressBookTool = "search_contacts"

// addressBookLimit is Gofer's own bound on search_contacts' limit ("50 at most").
const addressBookLimit = 50

// addressBookQueryMaxRunes bounds what the browser may search for: a name or an address.
const addressBookQueryMaxRunes = 200

// AddressBook searches the identity's own Gofer address book on the `mail` mount. The mount
// comes and goes with the operator's install, so host is asked on every call; the call runs on
// the session of the identity in ctx, so each person reads only their own contacts.
type AddressBook struct {
	host func() *MountedServer
}

// NewAddressBook returns an address book that asks host for the `mail` mount on every call.
func NewAddressBook(host func() *MountedServer) AddressBook {
	return AddressBook{host: host}
}

// Search returns the contacts whose name or address holds query (measured 2026-12-05: Gofer
// matches a name or an email as written, not the company, despite its tool's description).
func (a AddressBook) Search(ctx context.Context, query string) ([]mcp.AddressContact, error) {
	query = strings.TrimSpace(query)
	if query == "" || utf8.RuneCountInString(query) > addressBookQueryMaxRunes {
		return nil, mcp.ErrAddressBookQuery
	}
	var host *MountedServer
	if a.host != nil {
		host = a.host()
	}
	if host == nil || !host.servesRecipe(mcp.SourceRecipeMail) {
		return nil, mcp.ErrAddressBookUnavailable
	}
	payload, err := host.CallTool(ctx, addressBookTool, map[string]any{"query": query, "limit": addressBookLimit})
	if err != nil {
		return nil, err
	}
	return addressContacts(payload)
}

// addressContacts reads search_contacts' answer, measured on 0.25.0-aura.4:
// {"contacts":[{"id","name","emails":[{"value"}],"phones":[{"value"}],"organization","title",...}]},
// a field left out when empty.
func addressContacts(payload mcp.ToolPayload) ([]mcp.AddressContact, error) {
	raw := payload.Structured
	if len(raw) == 0 {
		raw = json.RawMessage(payload.Text)
	}
	type value struct {
		Value string `json:"value"`
	}
	var answer struct {
		Contacts *[]struct {
			ID           string  `json:"id"`
			Name         string  `json:"name"`
			Emails       []value `json:"emails"`
			Phones       []value `json:"phones"`
			Organization string  `json:"organization"`
			Title        string  `json:"title"`
		} `json:"contacts"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, fmt.Errorf("%w: %w", mcp.ErrAddressBookUnreadable, err)
	}
	if answer.Contacts == nil {
		return nil, fmt.Errorf("%w: no contacts list", mcp.ErrAddressBookUnreadable)
	}
	values := func(in []value) []string {
		out := make([]string, 0, len(in))
		for _, v := range in {
			if v.Value != "" {
				out = append(out, v.Value)
			}
		}
		return out
	}
	contacts := make([]mcp.AddressContact, 0, len(*answer.Contacts))
	for _, c := range *answer.Contacts {
		contacts = append(contacts, mcp.AddressContact{
			ID: c.ID, Name: c.Name, Emails: values(c.Emails), Phones: values(c.Phones),
			Organization: c.Organization, Title: c.Title,
		})
	}
	return contacts, nil
}
