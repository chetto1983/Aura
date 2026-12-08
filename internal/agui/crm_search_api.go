package agui

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/mcp"
)

const (
	// crmSearchLimit is the hits per entity the box asks for; Relaticle allows 1 to 20.
	crmSearchLimit = 5
	// crmSearchMaxRunes is Relaticle's own bound on the text (SearchTool: max:255).
	crmSearchMaxRunes = 255
)

// crmSearchEntity maps the type of a Relaticle hit (CrmEntity::urlType) to the cockpit's entity.
var crmSearchEntity = map[string]string{
	"company":     "companies",
	"person":      "people",
	"opportunity": "opportunities",
	"task":        "tasks",
	"note":        "notes",
}

type crmSearchHit struct {
	Entity string `json:"entity"`
	ID     string `json:"id"`
	Title  string `json:"title"`
	// Subtitle is a person's or a deal's company (aura.patch, SearchTool): two hits of one name
	// told apart.
	Subtitle string `json:"subtitle,omitempty"`
}

// handleCRMSearch searches every record through Relaticle's `search`, as the identity, which
// matches names, emails, phones and text fields, and checks `view` on each hit. Each hit comes back
// as the cockpit's entity and id, read from the last segment of Relaticle's canonical URL: its
// panel's address never reaches the browser.
func (s *Server) handleCRMSearch(w http.ResponseWriter, r *http.Request) {
	text := strings.TrimSpace(r.URL.Query().Get("q"))
	if text == "" || utf8.RuneCountInString(text) > crmSearchMaxRunes {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_query", "message": "q must be 1 to 255 characters"})
		return
	}
	payload, err := s.crm.Call(r.Context(), "", mcp.CRMSearch, map[string]any{"query": text, "limit": crmSearchLimit})
	if err != nil {
		writeCRMError(w, "search", mcp.CRMSearch, err)
		return
	}
	var found struct {
		Results []struct {
			Type     string `json:"type"`
			URL      string `json:"url"`
			Title    string `json:"title"`
			Subtitle string `json:"subtitle"`
		} `json:"results"`
		Truncated map[string]bool `json:"truncated"`
	}
	if err := json.Unmarshal(crmBody(payload), &found); err != nil {
		slog.Warn("crm: search answered without JSON", "err", err)
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "crm_unreadable"})
		return
	}
	hits := make([]crmSearchHit, 0, len(found.Results))
	for _, hit := range found.Results {
		entity, ok := crmSearchEntity[hit.Type]
		id := crmSearchID(entity, hit.URL)
		if ok && id != "" {
			hits = append(hits, crmSearchHit{Entity: entity, ID: id, Title: hit.Title, Subtitle: hit.Subtitle})
		}
	}
	truncated := false
	for _, more := range found.Truncated {
		truncated = truncated || more
	}
	writeJSON(w, map[string]any{"results": hits, "truncated": truncated})
}

// crmSearchID is the record's id, read as Relaticle's own CanonicalRecordUrl::parse reads it: a
// task or a note has no page of its own, so its URL is the list's deep link carrying the id in the
// query (`tasks?task=<id>`, `notes?tableAction=edit&tableActionRecord=<id>`); any other record's id
// is the last segment of its path.
func crmSearchID(entity, raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	switch entity {
	case "tasks":
		if id := parsed.Query().Get("task"); id != "" {
			return id
		}
		return parsed.Query().Get("tableActionRecord")
	case "notes":
		return parsed.Query().Get("tableActionRecord")
	}
	id := path.Base(parsed.Path)
	if id == "/" || id == "." {
		return ""
	}
	return id
}
