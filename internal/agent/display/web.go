package display

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/chetto1983/aura/internal/web"
)

// normalizeWebSearch maps a web_search result ([]web.Result) to
// a web_result Payload (DISP-01). One WebItem per hit, Domain derived from the URL
// host, the metadata tier (PublishedAt/Thumbnail) lifted from ResultMetadata
// when present, and a stable URL-keyed RefID assigned via the per-turn Registry so
// each hit is a consulted source (D-05). An empty result set still yields a
// recognized (true) web_result payload — "no hits" is a valid typed display.
func normalizeWebSearch(toolCallID string, results []web.Result, reg *Registry) (Payload, bool) {
	items := make([]WebItem, 0, len(results))
	for i := range results {
		r := &results[i]
		item := WebItem{
			Title:   r.Title,
			URL:     r.URL,
			Snippet: r.Snippet,
			Domain:  hostOf(r.URL),
		}
		if r.Metadata != nil {
			item.PublishedAt = r.Metadata.PublishedAt
			item.Thumbnail = r.Metadata.Thumbnail
		}
		item.RefID = reg.Add(KindWebResult, r.Title, r.URL, r.Snippet)
		items = append(items, item)
	}
	return Payload{
		Type:       KindWebResult,
		ToolCallID: toolCallID,
		WebResults: items,
		Sources:    reg.Sources(),
	}, true
}

// normalizeWebFetch maps a web_fetch result (web.Page, fetcher.go:22-28) to a
// document Payload (DISP-01): the fetched markdown rendered through the sanitized
// MarkdownText host. The fetched page is registered as a source the answer can cite.
func normalizeWebFetch(toolCallID string, page web.Page, reg *Registry) (Payload, bool) {
	reg.Add(KindDocument, page.Title, page.URL, "")
	reg.markFetch(page.URL, "")
	return Payload{
		Type:       KindDocument,
		ToolCallID: toolCallID,
		Title:      page.Title,
		Document: &Document{
			Title:     page.Title,
			URL:       page.URL,
			ContentMD: page.ContentMD,
		},
		Sources: reg.Sources(),
	}, true
}

// normalizeFailedFetch marks the source a failed web_fetch was reading, when its preview is
// the inline {error,reason,status_code} object, and returns the turn's sources with it. A
// page nobody listed, or a preview that is no failure, returns ok=false.
func normalizeFailedFetch(in PreviewInput, reg *Registry) (Payload, bool) {
	var failure struct {
		Error      string `json:"error"`
		Reason     string `json:"reason"`
		StatusCode int    `json:"status_code"`
	}
	if json.Unmarshal([]byte(in.ResultPreview), &failure) != nil || failure.Error == "" {
		return Payload{}, false
	}
	var args struct {
		URL string `json:"url"`
	}
	if json.Unmarshal([]byte(in.Arguments), &args) != nil {
		return Payload{}, false
	}
	we := web.WebError{Code: failure.Error, Reason: failure.Reason, StatusCode: failure.StatusCode}
	if !reg.markFetch(args.URL, we.Error()) {
		return Payload{}, false
	}
	return Payload{Type: KindSources, ToolCallID: in.ToolCallID, Sources: reg.Sources()}, true
}

// normalizeLongFetch clears the failure on the source a later web_fetch did read, when the page is
// too long for its preview: the JSON arrives cut, or with a footer after it, and does not decode as
// a web.Page. It returns ok=false when the preview is no page or the list does not change.
func normalizeLongFetch(in PreviewInput, reg *Registry) (Payload, bool) {
	var page web.Page
	if json.Unmarshal([]byte(in.ResultPreview), &page) == nil {
		return Payload{}, false
	}
	read := leadingURL(in.ResultPreview)
	if read == "" || !reg.unread(read) {
		return Payload{}, false
	}
	reg.markFetch(read, "")
	return Payload{Type: KindSources, ToolCallID: in.ToolCallID, Sources: reg.Sources()}, true
}

// leadingURL reads "url" from the start of a web.Page whose JSON may be cut after it, or "".
func leadingURL(preview string) string {
	dec := json.NewDecoder(strings.NewReader(preview))
	if open, err := dec.Token(); err != nil || open != json.Delim('{') {
		return ""
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return ""
		}
		var value any
		if dec.Decode(&value) != nil {
			return ""
		}
		if key == "url" {
			address, _ := value.(string)
			return address
		}
	}
	return ""
}

// hostOf returns the lower-cased host of rawURL, or "" when it cannot be parsed
// (the Domain field is a display hint, never a security decision).
func hostOf(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}
