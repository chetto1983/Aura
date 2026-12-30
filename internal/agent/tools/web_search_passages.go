package tools

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/utf8cut"
	"github.com/chetto1983/aura/internal/web"
)

// A search reads its first pages and gives the parts that answer the query, as LibreChat and Muse do. On
// the lab VM (2026-12-30) titles and two lines each made a worker open some twenty pages whole; over its
// fourteen searches, these numbers gave 5.7 KB a search against 76 KB of whole pages, in about a second.
const (
	searchPagesRead    = 5
	passagesPerPage    = 4
	passageBytes       = 500
	defaultPagesWithin = 5 * time.Second
)

const passageGap = "\n…\n"

// searchHit is a result as the model reads it. Passages is absent where the page did not open in time, or
// says nothing of the query: the snippet is then all there is.
type searchHit struct {
	web.Result
	Passages string `json:"passages,omitempty"`
}

// readHits opens the first results together and waits for them no longer than within.
func readHits(ctx context.Context, pages fetchEngine, query string, results []web.Result, within time.Duration) []searchHit {
	hits := make([]searchHit, len(results))
	for i, r := range results {
		hits[i].Result = r
	}
	if pages == nil {
		return hits
	}
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	var wg sync.WaitGroup
	for i := range hits[:min(searchPagesRead, len(hits))] {
		wg.Go(func() {
			// A page that refuses is no error of the search.
			if page, err := pages.Fetch(ctx, SessionIDFromContext(ctx), hits[i].URL); err == nil {
				hits[i].Passages = passagesFor(query, page.ContentMD)
			}
		})
	}
	wg.Wait()
	return hits
}

// markdownLinkRe is a link whose address may hold one pair of parentheses.
var markdownLinkRe = regexp.MustCompile(`\[((?:[^\[\]\\]|\\.)*)\]\((?:[^()]|\([^()]*\))*\)`)

// passagesFor is the parts of a page that answer the query best, in the page's order, without the
// addresses of its links.
func passagesFor(query, markdown string) string {
	parts := splitPassages(markdownLinkRe.ReplaceAllString(markdown, "$1"))
	ranked := indexDocuments(parts).rank(query)
	places := make([]int, 0, passagesPerPage)
	for _, r := range ranked[:min(passagesPerPage, len(ranked))] {
		places = append(places, r.doc)
	}
	slices.Sort(places)
	best := make([]string, len(places))
	for i, place := range places {
		best[i] = parts[place]
	}
	return strings.Join(best, passageGap)
}

// splitPassages cuts a page at its line ends into parts of about passageBytes; a longer line, such as a
// table written as one, is cut where it must be.
func splitPassages(markdown string) []string {
	var parts []string
	var part strings.Builder
	closePart := func() {
		if part.Len() > 0 {
			parts = append(parts, part.String())
			part.Reset()
		}
	}
	for line := range strings.Lines(markdown) {
		line = strings.TrimSpace(line)
		for len(line) > passageBytes {
			closePart()
			cut := utf8cut.Prefix(line, passageBytes)
			parts = append(parts, cut)
			line = line[len(cut):]
		}
		if line == "" {
			continue
		}
		if part.Len()+len(line) > passageBytes {
			closePart()
		}
		if part.Len() > 0 {
			part.WriteByte('\n')
		}
		part.WriteString(line)
	}
	closePart()
	return parts
}
