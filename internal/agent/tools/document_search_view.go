package tools

import "github.com/chetto1983/aura/internal/documents"

// The model's view of a retrieval answer carries each fact once (spec
// 2026-12-16-document-search-result-size). Measured on the lab VM: 112 of 130 results passed the
// 30,000-character preview, a card restated the passage it sat beside, and each passage restated
// the span and hashes its citation_token already holds. The store and the HTTP API keep them all.
const (
	defaultSearchDocuments = 5
	defaultListedDocuments = 8
	maxDocuments           = 50
)

// unreadableSaid is why a file has no text and what the operator can do about it, as the model
// reads it.
var unreadableSaid = map[string]string{
	"password": "it has a password, so its text cannot be read; what helps: removing the password and loading the file again",
	"empty":    "the file is empty; what helps: loading it again once it has its content",
	"broken":   "the file is damaged and cannot be opened; what helps: loading a new copy of it",
	"no_text":  "no text was found in it; what helps: loading a clearer scan, or the file it was made from",
	"too_long": "it is a scan of more than 20 pages, too long to be read; what helps: splitting it into parts of at most 20 pages and loading those",
	"later":    "it could not be read for now; what helps: nothing the operator has to do, Aura will try it again by herself",
}

// viewDocument shadows the embedded Passages: encoding/json takes the shallower of two fields
// with one name.
type viewDocument struct {
	documents.RetrievalDocument
	Passages []viewPassage `json:"passages"`
}

type viewPassage struct {
	Ordinal       int64                         `json:"ordinal"`
	Text          string                        `json:"text"`
	CitationToken string                        `json:"citation_token"`
	Locator       *viewLocator                  `json:"locator,omitempty"`
	Evidence      []documents.RetrievalEvidence `json:"evidence"`
	ContextBefore []viewNeighbour               `json:"context_before,omitempty"`
	ContextAfter  []viewNeighbour               `json:"context_after,omitempty"`
}

type viewNeighbour struct {
	Ordinal       int64        `json:"ordinal"`
	Text          string       `json:"text"`
	CitationToken string       `json:"citation_token"`
	Locator       *viewLocator `json:"locator,omitempty"`
}

type viewLocator struct {
	HeadingPath []string `json:"heading_path"`
}

// searchView drops a card only when the document carries a passage: a document with none
// (requires_open, the card-only degradation, a listing) has no other content to show.
func searchView(docs []documents.RetrievalDocument) []viewDocument {
	if docs == nil {
		return nil
	}
	out := make([]viewDocument, len(docs))
	for i, doc := range docs {
		if len(doc.Passages) > 0 {
			doc.Card = ""
		}
		doc.Unreadable = unreadableSaid[doc.Unreadable]
		doc.RequiresOpen = doc.RequiresOpen && doc.Unreadable == ""
		out[i] = viewDocument{RetrievalDocument: doc}
		if doc.Passages == nil {
			continue
		}
		out[i].Passages = make([]viewPassage, len(doc.Passages))
		for j, p := range doc.Passages {
			out[i].Passages[j] = viewPassage{
				Ordinal: p.Ordinal, Text: p.Text, CitationToken: p.CitationToken, Locator: locatorView(p.Locator),
				Evidence: p.Evidence, ContextBefore: neighboursView(p.ContextBefore), ContextAfter: neighboursView(p.ContextAfter),
			}
		}
	}
	return out
}

func neighboursView(neighbours []documents.PassageContext) []viewNeighbour {
	if len(neighbours) == 0 {
		return nil
	}
	out := make([]viewNeighbour, len(neighbours))
	for i, n := range neighbours {
		out[i] = viewNeighbour{Ordinal: n.Ordinal, Text: n.Text, CitationToken: n.CitationToken, Locator: locatorView(n.Locator)}
	}
	return out
}

func locatorView(locator documents.PassageLocator) *viewLocator {
	if len(locator.HeadingPath) == 0 {
		return nil
	}
	return &viewLocator{HeadingPath: locator.HeadingPath}
}

func effectiveDocumentLimit(limit, fallback int) int {
	if limit <= 0 {
		return fallback
	}
	return min(limit, maxDocuments)
}
