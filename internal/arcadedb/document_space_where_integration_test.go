//go:build arcadedb_integration

// The unscoped document query keeps its dense leg to the query's space with `where`
// (vector.neighbors, reference/extended-functions/vector.adoc, since 26.11.1), and a scoped one
// keeps its filter subquery. Both are driven against a live server with the schema the ingest
// writes, so the `embed_space` index is the one production has.
package arcadedb_test

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
)

const (
	whereSpaceSmall = liveSpace
	whereSpaceLarge = liveOtherSpace
	whereSmallCount = 50
	whereLargeCount = 500
)

// whereVector sits near liveQuery, further out as n grows, so every passage is inside the
// documents' floors and the ranking inside a space is by n.
func whereVector(n int) []float64 { return []float64{1, float64(n) / 2000, 0} }

// seedWherePassages writes count passages to one space, each its own file (its own raw_sha256),
// so the fusion's group-by keeps them all.
func seedWherePassages(t *testing.T, client *arcadedb.Client, space, prefix string, count int) {
	t.Helper()
	for n := 1; n <= count; n++ {
		seedWherePassage(t, client, space, fmt.Sprintf("%s%d", prefix, n), fmt.Sprintf("%s%d:0", prefix, n), whereVector(n))
	}
}

func seedWherePassage(t *testing.T, client *arcadedb.Client, space, document, passageKey string, vector []float64) {
	t.Helper()
	text := "renewal clause of the supply contract " + document
	if _, err := client.Command(context.Background(), "INSERT INTO Passage SET passage_key = :key, "+
		"search_document_id = :id, source_kind = 's3', source_key = :source, raw_sha256 = :raw, "+
		"schema_version = :schema, ordinal = 0, `text` = :text, normalized_text_sha256 = :normalized, "+
		"embedding = :embedding, embed_space = :space", map[string]any{
		"key": passageKey, "id": document, "source": "library/" + document + ".txt", "raw": sha(document),
		"schema": liveSchema, "text": text, "normalized": sha(text), "embedding": vector, "space": space,
	}); err != nil {
		t.Fatalf("insert passage %s: %v", passageKey, err)
	}
}

func whereIndex(t *testing.T, client *arcadedb.Client) *arcadedb.DocumentIndex {
	t.Helper()
	index, err := arcadedb.NewDocumentIndex(oneTenant{client}, arcadedb.DocumentIndexConfig{Dimensions: len(liveQuery)})
	if err != nil {
		t.Fatalf("NewDocumentIndex: %v", err)
	}
	return index
}

func whereSearch(index *arcadedb.DocumentIndex, space string, limit int, filter arcadedb.CandidateFilter) ([]arcadedb.PassageCandidate, error) {
	filter.IdentityID, filter.Limit = liveIdentity, limit
	return index.FusedCandidates(context.Background(), arcadedb.FusedCandidateQuery{
		CandidateFilter: filter, Query: "renewal clause supply contract", Embedding: liveQuery, Space: space,
	})
}

func passageKeys(candidates []arcadedb.PassageCandidate) []string {
	keys := make([]string, len(candidates))
	for i, candidate := range candidates {
		keys[i] = candidate.PassageID
	}
	return keys
}

// A 50-passage space beside a 500-passage one: the case where `where` can scan every vector
// (the documented fallback when the predicate keeps few records), recorded rather than gated.
// The plan is not observable: PROFILE shows `vector.neighbors` as one projection, so which one
// ran is inferred from the documented threshold (arcadedb.vectorIndex.prefilterMaxSelectivity,
// 20% of the live vectors by default), not measured.
func TestDocumentSearchStaysInItsSpace(t *testing.T) {
	client, _ := liveDocumentDatabase(t)
	seedWherePassages(t, client, whereSpaceSmall, "a", whereSmallCount)
	seedWherePassages(t, client, whereSpaceLarge, "b", whereLargeCount)
	// One document in both spaces, each copy the nearest passage of its space.
	seedWherePassage(t, client, whereSpaceSmall, "shared", "shared:in-a", liveQuery)
	seedWherePassage(t, client, whereSpaceLarge, "shared", "shared:in-b", liveQuery)
	index := whereIndex(t, client)

	for _, test := range []struct {
		space, prefix, shared string
		count                 int
	}{
		{whereSpaceSmall, "a", "shared:in-a", whereSmallCount},
		{whereSpaceLarge, "b", "shared:in-b", whereLargeCount},
	} {
		for _, limit := range []int{1, 20} {
			candidates, err := whereSearch(index, test.space, limit, arcadedb.CandidateFilter{})
			if err != nil {
				t.Fatalf("%s limit %d: %v", test.space, limit, err)
			}
			if len(candidates) != limit {
				t.Fatalf("%s limit %d: %d rows, want as many as the limit", test.space, limit, len(candidates))
			}
			for _, candidate := range candidates {
				if !strings.HasPrefix(candidate.PassageID, test.prefix) && candidate.PassageID != test.shared {
					t.Fatalf("%s limit %d returned %s, a passage of another space", test.space, limit, candidate.PassageID)
				}
			}
			if candidates[0].PassageID != test.shared {
				t.Fatalf("%s limit %d: first is %s, want the space's own copy %s of the shared document",
					test.space, limit, candidates[0].PassageID, test.shared)
			}
		}
		t.Logf("space %s (%d of %d passages, %.0f%%): %s", test.space, test.count, whereSmallCount+whereLargeCount+2,
			100*float64(test.count+1)/float64(whereSmallCount+whereLargeCount+2), whereLatency(t, index, test.space))
	}

	none, err := whereSearch(index, "es1-docs-live-none", 20, arcadedb.CandidateFilter{})
	if err != nil || len(none) != 0 {
		t.Fatalf("a space with no passages: %d rows, err %v, want 0", len(none), err)
	}
	if _, err := whereSearch(index, "", 20, arcadedb.CandidateFilter{}); err == nil {
		t.Fatal("a search without its space ran")
	}
}

// What the engine itself does with a space that is blank, absent or hostile, bound as :space:
// it matches nothing, so a space string that slips past the Go check cannot widen the search.
func TestWhereSpaceBoundAsAParameterNeverWidens(t *testing.T) {
	client, _ := liveDocumentDatabase(t)
	seedWherePassages(t, client, whereSpaceSmall, "a", 5)
	if _, err := client.Command(context.Background(), "INSERT INTO Passage SET passage_key = 'unstamped:0', "+
		"search_document_id = 'unstamped', `text` = 'x', embedding = :embedding", map[string]any{"embedding": liveQuery}); err != nil {
		t.Fatalf("insert unstamped passage: %v", err)
	}
	statement := "SELECT expand(`vector.neighbors`('Passage[embedding]', :embedding, 10, { where: { embed_space: :space } }))"
	for name, space := range map[string]any{
		"blank": "", "unknown": "zzz", "null": nil, "a quote": "es1-docs-live-a' OR 1 = 1 --",
		"a brace": "es1-docs-live-a } , filter: 1",
	} {
		rows, err := client.Query(context.Background(), statement, map[string]any{"embedding": liveQuery, "space": space})
		if err != nil || len(rows) != 0 {
			t.Fatalf("space %s: %d rows, err %v, want none", name, len(rows), err)
		}
	}
	rows, err := client.Query(context.Background(), statement, map[string]any{"embedding": liveQuery, "space": whereSpaceSmall})
	if err != nil || len(rows) != 5 {
		t.Fatalf("the real space: %d rows, err %v, want its 5", len(rows), err)
	}
}

func TestScopedDocumentSearchKeepsTheSubquery(t *testing.T) {
	client, _ := liveDocumentDatabase(t)
	seedWherePassages(t, client, whereSpaceSmall, "a", 30)
	seedWherePassages(t, client, whereSpaceLarge, "b", 30)
	index := whereIndex(t, client)

	scoped, err := whereSearch(index, whereSpaceSmall, 20, arcadedb.CandidateFilter{DocumentIDs: []string{"a3", "a7", "b3"}})
	if err != nil {
		t.Fatalf("scoped search: %v", err)
	}
	if got := passageKeys(scoped); !slices.Equal(sorted(got), []string{"a3:0", "a7:0"}) {
		t.Fatalf("scoped to a3, a7 and a document of another space: %v, want a3:0 and a7:0 only", got)
	}
	prefixed, err := whereSearch(index, whereSpaceSmall, 20, arcadedb.CandidateFilter{SourcePrefixes: []string{"library/a1"}})
	if err != nil {
		t.Fatalf("prefix-scoped search: %v", err)
	}
	for _, candidate := range prefixed {
		if !strings.HasPrefix(candidate.SourceKey, "library/a1") {
			t.Fatalf("prefix scope returned %s", candidate.SourceKey)
		}
	}
	if len(prefixed) != 11 {
		t.Fatalf("prefix library/a1 matches a1 and a10-a19: %d rows, want 11", len(prefixed))
	}
	unscoped, err := whereSearch(index, whereSpaceSmall, 20, arcadedb.CandidateFilter{})
	if err != nil || len(unscoped) != 20 {
		t.Fatalf("the same library unscoped: %d rows, err %v, want 20", len(unscoped), err)
	}
}

func sorted(values []string) []string {
	out := slices.Clone(values)
	slices.Sort(out)
	return out
}

func whereLatency(t *testing.T, index *arcadedb.DocumentIndex, space string) string {
	t.Helper()
	const runs = 9
	times := make([]float64, runs)
	for i := range times {
		start := time.Now()
		if _, err := whereSearch(index, space, 20, arcadedb.CandidateFilter{}); err != nil {
			t.Fatalf("timed search: %v", err)
		}
		times[i] = float64(time.Since(start).Microseconds()) / 1000
	}
	slices.Sort(times)
	return fmt.Sprintf("median %.1f ms over %d runs (min %.1f, max %.1f); plan inferred, not observed",
		times[runs/2], runs, times[0], math.Ceil(times[runs-1]*10)/10)
}
