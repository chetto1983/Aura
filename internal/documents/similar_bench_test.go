//go:build retrieval_eval

// Which evidence ranks "similar documents" (spec A1, plan 2026-12-04 Task 2): More Like This
// alone, the dense leg alone, or both fused per document. The gold is
// scripts/fixtures/document_retrieval_eval/related_pairs.json, written before any similarity was
// computed. The fused arm ships only if it beats both single legs (BASELINE OR DROP).
//
// It reads an identity database that already holds the corpus and complex_corpus, as root:
//
//	AURA_ARCADEDB_URL=http://127.0.0.1:2480 AURA_BENCH_DATABASE=mem_<identity> \
//	AURA_ARCADEDB_ADMIN_USER=root AURA_ARCADEDB_ADMIN_PASSWORD=... \
//	  go test -tags retrieval_eval ./internal/documents/ -run TestSimilarDocumentsBench -v
package documents

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
)

type relatedPairs struct {
	SchemaID string `json:"schema_id"`
	Pairs    []struct {
		QID      string   `json:"qid"`
		Document string   `json:"document"`
		Related  []string `json:"related"`
	} `json:"pairs"`
}

// similarScore is recall@3 over min(3, |related|) and the reciprocal rank of the first related.
func similarScore(ranked, related []string) (recall3, reciprocal float64) {
	hits := 0
	for i, name := range ranked {
		if !slices.Contains(related, name) {
			continue
		}
		if reciprocal == 0 {
			reciprocal = 1 / float64(i+1)
		}
		if i < 3 {
			hits++
		}
	}
	return float64(hits) / float64(min(3, len(related))), reciprocal
}

// documentRRF fuses two rankings of documents by reciprocal rank (k = 60, vector.fuse's default),
// so a document both legs rank high sums both: the engine's fusion sums per passage, and the two
// legs rarely return the same passage of a document.
func documentRRF(rankings ...[]string) []string {
	scores := map[string]float64{}
	for _, ranking := range rankings {
		for i, name := range ranking {
			scores[name] += 1 / float64(60+i+1)
		}
	}
	out := make([]string, 0, len(scores))
	for name := range scores {
		out = append(out, name)
	}
	slices.SortFunc(out, func(a, b string) int {
		if scores[a] != scores[b] {
			if scores[a] > scores[b] {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	return out
}

func TestSimilarDocumentsBench(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	raw, err := os.ReadFile("../../scripts/fixtures/document_retrieval_eval/related_pairs.json")
	if err != nil {
		t.Fatal(err)
	}
	var gold relatedPairs
	if err := json.Unmarshal(raw, &gold); err != nil || gold.SchemaID != "aura.document-similar-eval/v1" || len(gold.Pairs) == 0 {
		t.Fatalf("related pairs: schema %q, %d pairs, %v", gold.SchemaID, len(gold.Pairs), err)
	}
	client, err := arcadedb.New(arcadedb.Config{
		BaseURL: benchEnv(t, "AURA_ARCADEDB_URL"), Database: benchEnv(t, "AURA_BENCH_DATABASE"),
		User: benchEnv(t, "AURA_ARCADEDB_ADMIN_USER"), Password: benchEnv(t, "AURA_ARCADEDB_ADMIN_PASSWORD"),
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := client.Query(ctx, "SELECT search_document_id, source_key FROM IndexedDocument", nil)
	if err != nil {
		t.Fatal(err)
	}
	idOf, nameOf := map[string]string{}, map[string]string{}
	for _, row := range rows {
		id, key := row["search_document_id"].(string), row["source_key"].(string)
		idOf[benchDocName(key)], nameOf[id] = id, benchDocName(key)
	}
	rank := func(id string, legs arcadedb.SimilarLegs) []string {
		result, err := client.SimilarDocuments(ctx, id, 50, legs)
		if err != nil || result.Legs != legs {
			t.Fatalf("%s %s: answered by %s, %v", legs, nameOf[id], result.Legs, err)
		}
		ranked := make([]string, 0, len(result.DocumentIDs))
		for _, similar := range result.DocumentIDs {
			ranked = append(ranked, nameOf[similar])
		}
		return ranked
	}
	for _, arm := range []string{"lexical", "dense", "fused-doc"} {
		var recall, mrr float64
		for _, pair := range gold.Pairs {
			id, ok := idOf[pair.Document]
			if !ok {
				t.Fatalf("%s: %s is not indexed", pair.QID, pair.Document)
			}
			var ranked []string
			if arm == "fused-doc" {
				ranked = documentRRF(rank(id, arcadedb.SimilarLexical), rank(id, arcadedb.SimilarDense))
			} else {
				ranked = rank(id, arcadedb.SimilarLegs(arm))
			}
			r, rr := similarScore(ranked, pair.Related)
			recall, mrr = recall+r, mrr+rr
			t.Logf("%-9s %-22s r@3=%.2f rr=%.2f top3=%v", arm, pair.QID, r, rr, ranked[:min(3, len(ranked))])
		}
		n := float64(len(gold.Pairs))
		t.Logf("ARM %-9s recall@3=%.3f MRR=%.3f n=%d", arm, recall/n, mrr/n, len(gold.Pairs))
	}
}
