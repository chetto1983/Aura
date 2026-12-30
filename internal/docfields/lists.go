package docfields

import (
	"cmp"
	"context"
	"slices"
)

// MaxListedNames caps each of the library's lists, so a library with many labels still costs a
// search result a bounded number of names.
const MaxListedNames = 30

// ListedName is one label of the library's lists with how many documents hold it.
type ListedName struct {
	Name      string `json:"name"`
	Documents int    `json:"documents"`
}

// LibraryLists are the types and tags the library's documents hold, most held first: what the
// agent filters by when the operator's words do not spell a label (spec §5, amended 2026-10-23).
type LibraryLists struct {
	Types        []ListedName `json:"types"`
	Tags         []ListedName `json:"tags"`
	OmittedTypes int          `json:"omitted_types,omitempty"`
	OmittedTags  int          `json:"omitted_tags,omitempty"`
}

// LibraryLists counts the whole library, every file type, suggestions included: the counts the
// cockpit's lists page shows, and the values a search filter admits by default.
func (s *Store) LibraryLists(ctx context.Context, identityID string) (LibraryLists, error) {
	held, err := s.libraryCounts(ctx, identityID)
	if err != nil {
		return LibraryLists{}, err
	}
	types, err := s.Labels(ctx, identityID, KindType)
	if err != nil {
		return LibraryLists{}, err
	}
	tags, err := s.Labels(ctx, identityID, KindTag)
	if err != nil {
		return LibraryLists{}, err
	}
	var out LibraryLists
	out.Types, out.OmittedTypes = listed(types, held["type"])
	out.Tags, out.OmittedTags = listed(tags, held["tags"])
	return out, nil
}

// libraryCounts is how many documents of the whole library hold each label.
func (s *Store) libraryCounts(ctx context.Context, identityID string) (Facets, error) {
	sc, err := s.libraryScope(ctx, identityID, ListQuery{FileType: "all"})
	if err != nil {
		return nil, err
	}
	// Only the counts are read, and a page of one row costs them nothing.
	library, _, _, err := readLibrary(ctx, sc.client, sc.where, sc.params, libraryPage{order: "source_key", limit: 1}, facetTop)
	return library.Facets, err
}

// maxFillTags is how many tags a paper is asked about: each is a question of its own.
const maxFillTags = 30

// FillTags are the tags a paper is asked about: the person's, the most used when they are too many. One
// nobody holds yet counts as any other.
func (s *Store) FillTags(ctx context.Context, identityID string) ([]Label, error) {
	tags, err := s.Labels(ctx, identityID, KindTag)
	if err != nil || len(tags) <= maxFillTags {
		return tags, err
	}
	held, err := s.libraryCounts(ctx, identityID)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(tags, func(a, b Label) int { return cmp.Compare(held["tags"][b.ID], held["tags"][a.ID]) })
	return tags[:maxFillTags], nil
}

// listed names the labels some document holds, most documents first and ties by name. A count
// whose label is gone is skipped: it would surface an id the agent cannot filter by.
func listed(labels []Label, counts map[string]int) ([]ListedName, int) {
	names := []ListedName{}
	for _, label := range labels {
		if n := counts[label.ID]; n > 0 {
			names = append(names, ListedName{Name: label.Name, Documents: n})
		}
	}
	slices.SortFunc(names, func(a, b ListedName) int {
		return cmp.Or(cmp.Compare(b.Documents, a.Documents), cmp.Compare(NameKey(a.Name), NameKey(b.Name)))
	})
	if len(names) <= MaxListedNames {
		return names, 0
	}
	return names[:MaxListedNames], len(names) - MaxListedNames
}
