package docfields

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// ReviewDocument takes the person's "Va bene" for a document. shown are the values their page had, and
// nil stands for whatever the document holds. When it holds those and no other it is confirmed, and they
// weigh as the person's; when one changed meanwhile, those they saw are taken and the document stays to
// be checked.
func (s *Store) ReviewDocument(ctx context.Context, identityID, documentID string, shown []ValueRef) (confirmed bool, err error) {
	if err := validateDiff(Diff{Remove: shown}); err != nil {
		return false, err
	}
	recordIDs, err := s.documentRecords(ctx, identityID, []string{documentID})
	if err != nil {
		return false, err
	}
	return s.confirm(ctx, identityID, recordIDs[0], shown)
}

// confirm reviews one record. A name on no list that the person saw becomes a label of its list. A value
// whose label is on no list any more names nothing: it is dropped, and holds nothing back.
func (s *Store) confirm(ctx context.Context, identityID, recordID string, shown []ValueRef) (confirmed bool, err error) {
	c, err := s.client(ctx, identityID)
	if err != nil {
		return false, err
	}
	records, err := load(ctx, c, []string{recordID})
	if err != nil {
		return false, err
	}
	var seen []ValueRef
	for _, v := range records[0].Values {
		if shown == nil || slices.Contains(shown, v.ref()) {
			seen = append(seen, v.ref())
		}
	}
	adopted, err := s.adoptProposals(ctx, identityID, seen)
	if err != nil {
		return false, err
	}
	err = s.change(ctx, identityID, []string{recordID}, func(c *arcadedb.Client, _ *script, f *Fields, now time.Time) ([]Event, error) {
		lists, err := readPersonLists(ctx, c)
		if err != nil {
			return nil, err
		}
		events := f.adopt(adopted, now)
		seen := lists.labelled(shown)
		confirmed = shown == nil || f.holdsOnly(seen)
		if f.Values, err = withoutDead(ctx, c, f.Values); err != nil {
			return nil, err
		}
		if confirmed {
			return append(events, f.markReviewed(now)...), nil
		}
		return append(events, f.accept(seen, now)...), nil
	})
	return confirmed && err == nil, err
}

// labelled points each name on no list at the label it has become: the page that set it does not know.
func (l personLists) labelled(refs []ValueRef) []ValueRef {
	out := slices.Clone(refs)
	for i, ref := range out {
		if name, proposed := strings.CutPrefix(ref.ValueKey, proposedPrefix); proposed {
			if id := l.index.find(listOfField[ref.Field], name); id != "" {
				out[i].ValueKey = id
			}
		}
	}
	return out
}

func (f *Fields) holdsOnly(refs []ValueRef) bool {
	return !slices.ContainsFunc(f.Values, func(v Value) bool { return !slices.Contains(refs, v.ref()) }) &&
		!slices.ContainsFunc(refs, func(ref ValueRef) bool { return f.index(ref) < 0 })
}
