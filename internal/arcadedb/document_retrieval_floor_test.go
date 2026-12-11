package arcadedb

import (
	"strings"
	"testing"
)

// vector.neighbors returns its k nearest however far away they are, so without a distance
// bound the dense leg always produces candidates and retrieval can never answer "nothing
// here". Measured 2026-09-09 on the live 1079-passage corpus: the nearest neighbour for
// five questions the corpus COULD answer sat at 0.247/0.400/0.420/0.651/0.712, and for five
// it could not at 0.706/0.731/0.794/0.798/0.799. 0.72 keeps all five true matches and drops
// four of the five others.
func TestFusedStatementBoundsTheDenseLegByDistance(t *testing.T) {
	statement := fusedStatement("identity_id = :identity_id", false, FusionRRF, 20)
	if !strings.Contains(statement, "maxDistance: :max_distance") {
		t.Fatalf("fused statement has no dense distance bound, so it can never abstain:\n%s", statement)
	}
}

// The dense bound above is the RECALL half and it cannot abstain on its own: it bounds one
// leg, so a lexical hit on an incidental word still enters with nothing left to reject it.
// `vector.fuse` emits an RRF pseudo-score of 1/(60+rank), identical for every source's rank
// 1 -- measured 2026-09-09, all five out-of-corpus questions scored exactly 0.016393442 --
// so no threshold on it carries information. `vector.rerank` replaces it with a real cosine.
func TestFusedStatementReranksBeforeScoring(t *testing.T) {
	statement := fusedStatement("identity_id = :identity_id", false, FusionRRF, 20)
	if !strings.Contains(statement, "`vector.rerank`") {
		t.Fatalf("fused statement scores by RRF rank, which cannot separate relevance:\n%s", statement)
	}
	if !strings.Contains(statement, "score >= :min_relevance") {
		t.Fatalf("fused statement has no relevance floor, so it can never abstain:\n%s", statement)
	}
}

// A vector from another space is never ranked, even inside the 30 s a cached "open" gate
// lives (Review Focus 3). Both sub-pipelines of the fused statement are bound to :space: the
// neighbours' `where` map, and the lexical candidates vector.rerank re-scores against their
// stored vectors, whose WHERE carries denseSpaceFilter. The card statement still filters its
// neighbours with a subquery, so it carries denseSpaceFilter in both legs.
//
// This test required denseSpaceFilter twice in every dense statement, as the fused neighbours'
// filter subquery repeated it. An unscoped search now gives the neighbours `where`
// (document_retrieval_fused.go), which names the space as a map and not as that fragment, so the
// fused statement counts one fragment and one `where` map. The isolation pinned is unchanged: no
// dense leg of either statement can rank another space's vector.
func TestDenseDocumentLegsReadOnlyTheQuerysSpace(t *testing.T) {
	index, requests := testDocumentIndex(t, func(recordedRequest) testResponse {
		return testResponse{Body: `{"result":[]}`}
	})
	if _, err := index.FusedCandidates(t.Context(), fusedFixtureQuery("clienti")); err != nil {
		t.Fatal(err)
	}
	if _, err := index.DocumentCardsScoped(t.Context(), CandidateFilter{IdentityID: documentTestIdentity, Limit: 2},
		"clienti", documentCardVector(), "es1-docs"); err != nil {
		t.Fatal(err)
	}
	if len(*requests) != 2 {
		t.Fatalf("requests = %d, want the fused and the card statement", len(*requests))
	}
	const whereMap = "where: { embed_space: :space }"
	for i, request := range *requests {
		statement, _ := request.Payload["command"].(string)
		params, _ := request.Payload["params"].(map[string]any)
		wantFragments, wantMaps := 2, 0
		if i == 0 {
			wantFragments, wantMaps = 1, 1
		}
		if strings.Count(statement, denseSpaceFilter) != wantFragments ||
			strings.Count(statement, whereMap) != wantMaps || params["space"] != "es1-docs" {
			t.Fatalf("a dense document leg can rank another space's vector (want %d space fragments and %d `where` maps):\n%s\nparams=%v",
				wantFragments, wantMaps, statement, params)
		}
	}
}

// The floors are EmbeddingGemma's measured ones in its space and, lacking a row, in any
// other: the table changes nothing a healthy library returns today.
func TestDocumentLegsTakeTheirFloorsFromTheQuerysSpace(t *testing.T) {
	for _, space := range []string{embeddingGemmaSpace, "es1-never-measured"} {
		index, requests := testDocumentIndex(t, func(recordedRequest) testResponse {
			return testResponse{Body: `{"result":[]}`}
		})
		query := fusedFixtureQuery("clienti")
		query.Space = space
		if _, err := index.FusedCandidates(t.Context(), query); err != nil {
			t.Fatal(err)
		}
		params := (*requests)[0].Payload["params"].(map[string]any)
		if params["max_distance"] != 0.72 || params["min_relevance"] != 0.32 {
			t.Fatalf("space %s: floors = %v / %v, want 0.72 / 0.32", space, params["max_distance"], params["min_relevance"])
		}
	}
	if !DocumentFloorsCalibrated(embeddingGemmaSpace) || DocumentFloorsCalibrated("es1-never-measured") {
		t.Fatal("DocumentFloorsCalibrated disagrees with the table")
	}
}

// AURA_DOCUMENT_DENSE_MAX_DISTANCE_RATIO and AURA_DOCUMENT_MIN_RELEVANCE are how a new space's
// floors are measured (spec §9): lowered, they let every candidate's rerank cosine show. A
// positive override wins over the table. Whether a space is calibrated is read from the table
// alone, which never sees the config, so an override cannot change it.
func TestDocumentFloorsHonourOverrides(t *testing.T) {
	const space = "es1-never-measured"
	if got := (DocumentIndexConfig{}).documentFloors(space); got != embeddingGemmaFloors.documents {
		t.Fatalf("no override: floors = %+v, want EmbeddingGemma's", got)
	}
	if got := (DocumentIndexConfig{DenseMaxDistance: 2}).documentFloors(space); got != (denseFloors{2, 0.32}) {
		t.Fatalf("distance override: floors = %+v", got)
	}
	if got := (DocumentIndexConfig{MinRelevance: 0.0001}).documentFloors(embeddingGemmaSpace); got != (denseFloors{0.72, 0.0001}) {
		t.Fatalf("relevance override: floors = %+v", got)
	}
}

// Both dense legs bind the floors: an override reaching the passage leg alone would measure
// half the retrieval.
func TestDocumentFloorOverridesReachBothDenseLegs(t *testing.T) {
	cfg := testDocumentConfig()
	cfg.DenseMaxDistance, cfg.MinRelevance = 1.5, 0.05
	index, requests := testDocumentIndexWith(t, cfg, func(recordedRequest) testResponse {
		return testResponse{Body: `{"result":[]}`}
	})
	if _, err := index.FusedCandidates(t.Context(), fusedFixtureQuery("clienti")); err != nil {
		t.Fatal(err)
	}
	if _, err := index.DocumentCardsScoped(t.Context(), CandidateFilter{IdentityID: documentTestIdentity, Limit: 2},
		"clienti", documentCardVector(), "es1-docs"); err != nil {
		t.Fatal(err)
	}
	if len(*requests) != 2 {
		t.Fatalf("requests = %d, want the fused and the card statement", len(*requests))
	}
	for _, request := range *requests {
		params, _ := request.Payload["params"].(map[string]any)
		if params["max_distance"] != 1.5 || params["min_relevance"] != 0.05 {
			t.Fatalf("floors = %v / %v, want the overrides 1.5 / 0.05", params["max_distance"], params["min_relevance"])
		}
	}
}

func TestDenseDocumentLegsRefuseAQueryWithoutItsSpace(t *testing.T) {
	index, requests := testDocumentIndex(t, func(recordedRequest) testResponse {
		return testResponse{Body: `{"result":[]}`}
	})
	query := fusedFixtureQuery("clienti")
	query.Space = ""
	if _, err := index.FusedCandidates(t.Context(), query); err == nil {
		t.Fatal("a fused read without the query's space ran")
	}
	if _, err := index.DocumentCardsScoped(t.Context(), CandidateFilter{IdentityID: documentTestIdentity, Limit: 2},
		"clienti", documentCardVector(), " "); err == nil {
		t.Fatal("a card read without the query's space ran")
	}
	if len(*requests) != 0 {
		t.Fatalf("requests = %d, want none", len(*requests))
	}
}

// Grouping by the object id spends the candidate budget twice on one file: the same bytes
// under two source keys are two IndexedDocument rows by design, and the fusion cannot tell
// them apart by id. The manual's §6.4.19 is explicit that this belongs in the traversal --
// "deduped at the index level rather than over-fetched and post-partitioned in the
// application" -- so the group key is the content hash, not the document id.
func TestFusedStatementGroupsByContentHash(t *testing.T) {
	statement := fusedStatement("identity_id = :identity_id", false, FusionRRF, 20)
	if !strings.Contains(statement, "groupBy: 'raw_sha256'") {
		t.Fatalf("fusion groups copies of one file as separate documents:\n%s", statement)
	}
}

// The card leg ranked with BM25 while the passage leg ranked with a reranked cosine, so the
// two could not be compared and rankDocuments fell back to a precedence rule. Measured
// 2026-09-09: gi_comuni_cap.xlsx, whose card names every one of its seventeen columns, did
// not come back even when searched by its exact filename, because it has no passages.
// Memory already solved the shape of this — recall runs one reranked query per type and
// merges on the score — so the card leg gets the same wrapper, not a new mechanism.
func TestCardStatementScoresOnTheSameScaleAsPassages(t *testing.T) {
	statement := documentCardStatement("identity_id = :identity_id", 20)
	for _, want := range []string{"`vector.rerank`", "score >= :min_relevance", "card_score"} {
		if !strings.Contains(statement, want) {
			t.Fatalf("card statement is missing %q, so its score cannot meet a passage's:\n%s",
				want, statement)
		}
	}
}
