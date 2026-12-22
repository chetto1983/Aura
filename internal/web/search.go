package web

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"
)

// SearchParams is the validated, model-supplied search request (D-09). Domains are
// hostnames only (D-12); Category is an enum (general|news, D-11); TimeRange is
// day|week|month|year. IncludeMetadata toggles the second result tier (D-08).
type SearchParams struct {
	Query           string
	MaxResults      int
	Category        string
	Language        string
	TimeRange       string
	Domains         []string
	IncludeMetadata bool
}

// Result is the model-visible search hit. Metadata is nil unless IncludeMetadata
// was set, so the default wire shape stays {title,url,snippet} (D-07/D-08).
type Result struct {
	Title    string          `json:"title"`
	URL      string          `json:"url"`
	Snippet  string          `json:"snippet"`
	Metadata *ResultMetadata `json:"metadata,omitempty"`
}

// ResultMetadata is the NORMALIZED second tier (D-08/D-10). PublishedAt is a
// pointer so a missing date omits the key rather than emitting "".
type ResultMetadata struct {
	Engine      string  `json:"engine,omitempty"`
	Category    string  `json:"category,omitempty"`
	PublishedAt *string `json:"published_at,omitempty"`
	Thumbnail   string  `json:"thumbnail,omitempty"`
}

// searchCacheTTL is the short fixed TTL for cached search responses (D-33).
const searchCacheTTL = 2 * time.Minute

// Search asks 4get for params, through a second engine when the first fails. An answer with no
// results is an answer; both engines failing is web_search_unavailable, never cached. The
// backend's address and words never reach the model.
func (c *Client) Search(ctx context.Context, params SearchParams) ([]Result, error) {
	if strings.TrimSpace(c.cfg.FourgetURL) == "" {
		return nil, &WebError{Code: CodeSearchUnavailable, Reason: ReasonSearchNotConfigured, Message: "search backend not configured"}
	}
	switch params.Category {
	case "":
		params.Category = "general"
	case "general", "news":
	default:
		return nil, &WebError{Code: CodeSearchUnavailable, Reason: "unsupported_category", Message: "category must be general or news"}
	}

	shape, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	key := cacheKey("search", string(shape))
	if cached, hit := c.cache.get(key); hit {
		var res []Result
		if json.Unmarshal(cached, &res) == nil {
			return res, nil
		}
	}

	now := time.Now()
	found, engine, err := c.askInTurn(ctx, routes(params, now))
	if err != nil {
		if errors.Is(err, errEngineFailed) {
			return nil, &WebError{Code: CodeSearchUnavailable, Reason: ReasonEnginesUnresponsive, Message: "the search engines did not answer, so this is not an empty result; retry later"}
		}
		return nil, &WebError{Code: CodeSearchUnavailable, Reason: ReasonSearchUnreachable, Message: "search backend unavailable"}
	}

	results, undated := mapResults(found, engine, params, now)
	if len(results) == 0 && undated > 0 {
		return nil, &WebError{Code: CodeSearchUnavailable, Reason: ReasonNothingDated, Message: "articles were found but none could be dated inside the period, so this is not an empty result; search again without the period, or retry later"}
	}
	if b, mErr := json.Marshal(results); mErr == nil {
		c.cache.set(key, b, searchCacheTTL)
	}
	return results, nil
}

// askInTurn asks the first route, and the second only when the first fails. The first gets at
// most half of the search deadline, so an engine that hangs leaves time for the other. The error
// is errEngineFailed when 4get answered at least once, else that 4get did not.
func (c *Client) askInTurn(ctx context.Context, pair [2]route) ([]fourgetResult, string, error) {
	limit := time.Duration(c.cfg.WebSearchTimeoutSec) * time.Second
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	firstCtx, cancelFirst := context.WithTimeout(ctx, limit/2)
	found, firstErr := c.ask(firstCtx, pair[0])
	cancelFirst()
	if firstErr == nil {
		return found, pair[0].engine, nil
	}
	if ctx.Err() != nil {
		return nil, "", firstErr
	}
	slog.WarnContext(ctx, "web_search: engine failed, asking the next one",
		"engine", engineNames[pair[0].engine], "next", engineNames[pair[1].engine], "refused", errors.Is(firstErr, errEngineFailed))
	found, err := c.ask(ctx, pair[1])
	if err != nil {
		return nil, "", errors.Join(firstErr, err)
	}
	return found, pair[1].engine, nil
}

// mapResults keeps what the search asked for: a link web_fetch can open, on a requested domain
// (D-13, fewer results rather than an off-domain one) and, for news, inside the period. undated
// counts what only the period left out.
func mapResults(found []fourgetResult, engine string, params SearchParams, now time.Time) (out []Result, undated int) {
	var oldest time.Time
	if period, ok := periods[params.TimeRange]; ok && params.Category == "news" {
		// A day of slack: engines round relative dates ("7 days ago").
		oldest = now.AddDate(0, 0, -period.days-1)
	}
	out = make([]Result, 0, len(found))
	for _, f := range found {
		published := f.published()
		if hostname(f.URL) == "" || !domainAllowed(f.URL, params.Domains) {
			continue
		}
		if published.Before(oldest) {
			undated++
			continue
		}
		r := Result{Title: f.Title, URL: f.URL, Snippet: f.Description}
		if params.IncludeMetadata {
			r.Metadata = &ResultMetadata{Engine: engineNames[engine], Category: params.Category, Thumbnail: f.Thumb.URL}
			if !published.IsZero() {
				at := published.Format(time.RFC3339)
				r.Metadata.PublishedAt = &at
			}
		}
		out = append(out, r)
		if params.MaxResults > 0 && len(out) >= params.MaxResults {
			break
		}
	}
	return out, undated
}

// siteRewrite turns the hostname-only domain set into a `site:a OR site:b` clause,
// rejecting any entry that carries a scheme or path (D-12). Returns "" when no
// valid domain survives.
func siteRewrite(domains []string) string {
	var sites []string
	for _, d := range domains {
		if h := validHostname(d); h != "" {
			sites = append(sites, "site:"+h)
		}
	}
	return strings.Join(sites, " OR ")
}

// validHostname returns the lower-cased hostname when d is a bare hostname (no
// scheme, no path, no port), else "" (D-12 — reject scheme/path).
func validHostname(d string) string {
	d = strings.TrimSpace(strings.ToLower(d))
	if d == "" || strings.ContainsAny(d, "/:? ") {
		return ""
	}
	return d
}

// hostname is rawURL's lower-cased host, or "" when it has none.
func hostname(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// domainAllowed reports whether rawURL's host matches the domain set by exact or
// subdomain suffix match (D-13). An empty set allows everything. An unparseable
// URL is dropped (it cannot be proven on-domain).
func domainAllowed(rawURL string, domains []string) bool {
	if len(domains) == 0 {
		return true
	}
	host := hostname(rawURL)
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" {
			continue
		}
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}
