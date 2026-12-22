package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 4get's names for the engines web_search asks (its `scraper` parameter).
const (
	engineDuckDuckGo = "ddg"
	engineStartpage  = "startpage"
	engineBrave      = "brave"
)

// engineNames is what the model reads as a result's engine.
var engineNames = map[string]string{engineDuckDuckGo: "duckduckgo", engineStartpage: "startpage", engineBrave: "brave"}

// route is one call to 4get: /api/v1/<endpoint>, answered by one engine.
type route struct {
	endpoint string // "web" or "news"
	engine   string
	params   url.Values
}

// countries maps a language to each engine's own `country` value. 4get ignores a value it does
// not know in silence, so a language that is not here is not sent.
var countries = map[string]map[string]string{
	"it": {engineDuckDuckGo: "it-it", engineStartpage: "it_IT", engineBrave: "it"},
	"en": {engineDuckDuckGo: "us-en", engineStartpage: "en_US", engineBrave: "us"},
	"de": {engineDuckDuckGo: "de-de", engineStartpage: "de_DE", engineBrave: "de"},
	"fr": {engineDuckDuckGo: "fr-fr", engineStartpage: "fr_FR", engineBrave: "fr"},
	"es": {engineDuckDuckGo: "es-es", engineStartpage: "es_ES", engineBrave: "es"},
	"pt": {engineDuckDuckGo: "pt-pt", engineStartpage: "pt_PT", engineBrave: "pt"},
	"nl": {engineDuckDuckGo: "nl-nl", engineStartpage: "nl_NL", engineBrave: "nl"},
	"pl": {engineDuckDuckGo: "pl-pl", engineStartpage: "pl_PL", engineBrave: "pl"},
}

// periods maps time_range to its days and to the letter Startpage and DuckDuckGo news read.
var periods = map[string]struct {
	days   int
	letter string
}{"day": {1, "d"}, "week": {7, "w"}, "month": {31, "m"}, "year": {366, "y"}}

// routes picks the engine to ask first and the one to ask when it fails (prd.md §12, 2026-12-22).
func routes(p SearchParams, now time.Time) [2]route {
	query, sites := p.Query, siteRewrite(p.Domains)
	if sites != "" {
		query += " (" + sites + ")"
	}
	if p.Category == "news" && sites == "" {
		return [2]route{newRoute("news", engineDuckDuckGo, query, p, now), newRoute("news", engineBrave, query, p, now)}
	}
	duckduckgo := newRoute("web", engineDuckDuckGo, query, p, now)
	startpage := newRoute("web", engineStartpage, query, p, now)
	if readsPlainHTML(query) {
		return [2]route{startpage, duckduckgo}
	}
	return [2]route{duckduckgo, startpage}
}

// readsPlainHTML repeats the check in 4get's scraper/ddg.php, web(): such a query is read from
// DuckDuckGo's plain HTML page, which answered 8 of 13 with a CAPTCHA (2026-12-22).
func readsPlainHTML(query string) bool {
	return strings.ContainsAny(query, `:"@`) || strings.Contains(query, "email")
}

func newRoute(endpoint, engine, query string, p SearchParams, now time.Time) route {
	v := url.Values{"s": {query}, "scraper": {engine}}
	language, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(p.Language)), "-")
	if country := countries[language][engine]; country != "" {
		v.Set("country", country)
	}
	period, ok := periods[p.TimeRange]
	switch {
	case !ok:
	case engine == engineStartpage:
		v.Set("time", period.letter)
	case engine == engineDuckDuckGo && endpoint == "web":
		v.Set("newer", now.AddDate(0, 0, -period.days).Format(time.DateOnly))
	case engine == engineDuckDuckGo && p.TimeRange != "year":
		v.Set("date", period.letter)
	}
	return route{endpoint: endpoint, engine: engine, params: v}
}

// errEngineFailed is 4get answering that the engine did not: a CAPTCHA, a refusal, a changed
// page. Any other error of ask means 4get itself did not answer.
var errEngineFailed = errors.New("the search engine did not answer 4get")

// fourgetAnswer is 4get's envelope. It answers HTTP 200 whatever happened: Status is "ok" or an
// error sentence, which is backend text and stays here.
type fourgetAnswer struct {
	Status string          `json:"status"`
	NPT    string          `json:"npt"`
	Web    []fourgetResult `json:"web"`
	News   []fourgetResult `json:"news"`
}

type fourgetResult struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	URL         string `json:"url"`
	// Date is Unix seconds, null, or false when PHP's strtotime could not read it.
	Date  any `json:"date"`
	Thumb struct {
		URL string `json:"url"`
	} `json:"thumb"`
}

// published is the result's date, or the zero time when it has none.
func (r fourgetResult) published() time.Time {
	seconds, ok := r.Date.(float64)
	if !ok || seconds <= 0 {
		return time.Time{}
	}
	return time.Unix(int64(seconds), 0).UTC()
}

// maxAnswerBytes bounds the body read, so a broken backend cannot exhaust memory.
const maxAnswerBytes = 4 << 20

// ask makes one call and returns the engine's results.
func (c *Client) ask(ctx context.Context, r route) ([]fourgetResult, error) {
	endpoint := strings.TrimRight(c.cfg.FourgetURL, "/") + "/api/v1/" + r.endpoint + "?" + r.params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent())
	req.Header.Set("Accept", "application/json")

	// No keep-alive: a pooled connection outlives the request and trips goleak.
	httpClient := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("4get status %d", resp.StatusCode)
	}
	var answer fourgetAnswer
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswerBytes)).Decode(&answer); err != nil {
		return nil, fmt.Errorf("decode 4get: %w", err)
	}
	switch {
	case answer.Status == "":
		return nil, errors.New("4get answered without a status")
	case answer.Status != "ok" || !answer.from(r.engine):
		return nil, errEngineFailed
	case r.endpoint == "news":
		return answer.News, nil
	default:
		return answer.Web, nil
	}
}

// from reports whether engine gave the answer. 4get replaces an engine name it does not know with
// its first one, in silence (lib/frontend.php, getscraperfilters); the next-page token, when there
// is one, starts with the name of the engine that answered and a counter ("ddg22.").
func (a fourgetAnswer) from(engine string) bool {
	if a.NPT == "" {
		return true
	}
	name, _, _ := strings.Cut(a.NPT, ".")
	return strings.TrimRight(name, "0123456789") == engine
}
