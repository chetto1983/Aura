package arcadedb

import "strconv"

// fusedStatement is the measured query, parameter for parameter. No outer ORDER BY:
// `vector.rerank` returns descending by its own score -- measured 2026-09-09 on the live
// corpus, 0.7530/0.7314/0.7291/0.7216/0.7183/0.7063 in that order.
//
// The rerank is not a refinement of the ranking, it is what makes the score MEAN anything.
// `vector.fuse` emits reciprocal-rank scores, 1/(60+rank), so every source's rank 1 gets the
// same number whether it is right or wrong: measured the same day, all five out-of-corpus
// questions scored exactly 0.016393442, while a correct filename lookup found by ONE leg
// scored that identical 0.016393442 and reranked to 0.7651. Thresholding the fused rank
// would therefore have rejected a perfect match and kept a nonsense one. See embeddingGemmaFloors.
// The group key is the CONTENT hash, not the document id. One file uploaded and also
// attached to a chat is two S3 objects and therefore two IndexedDocument rows -- correctly,
// since CocoIndex reconciles a row and its passages together -- but it is one file to
// whoever asked, and grouping by id spent two of their result slots on it. Manual §6.4.19:
// grouping is "integrated into the index traversal proper", so the copies never enter the
// candidate pool rather than being filtered out of it afterwards.
//
// MEASURED 2026-09-09 and NOT changed as a result: ordering by the fusion's own RRF score
// instead of by the rerank -- scoring the cosine with `vector.cosineSimilarity` in the
// projection so the floor and the reported number stayed identical -- produced the SAME
// ranking for all 16 questions of docs/document-retrieval-order-pilot.json, recall@1 0.875
// and MRR 0.912 either way. The hypothesis was that reranking discards the lexical leg's
// evidence, which it does in principle; on this corpus the two legs agree closely enough
// that it changes nothing. What that does NOT show: one corpus of 118 documents, one
// embedder, and a lexical leg that rarely disagrees with the dense one at this scale.
//
// The scope predicate reaches BOTH sub-pipelines and, when the caller named documents,
// restricts both to them. Measured 2026-08-08 to leave the
// ranking bit-identical, so it costs nothing and its absence would have silently ignored
// a caller's document filter.
//
// scoped is whether the caller named documents, sources or fields (candidateWhere). Only the dense
// leg changes with it, see fusedDenseOptions; the full-text leg always carries where, which names
// the space (denseSpaceFilter).
func fusedStatement(where string, scoped bool, strategy FusionStrategy, limit int) string {
	scope := ""
	if scoped {
		scope = where
	}
	return "SELECT " + passageCandidateFields + ", score AS fused_score FROM (" +
		"SELECT expand(`vector.rerank`((SELECT expand(`vector.fuse`(" +
		"`vector.neighbors`('" + documentPassageType + "[embedding]', :embedding, :fetch, " +
		fusedDenseOptions(scope) + ")," +
		"(SELECT @rid, $score FROM " + documentPassageType +
		" WHERE SEARCH_INDEX('" + documentPassageType + "[text]', :query) = true AND " + where + ")," +
		"{ fusion: '" + string(strategy) + "', groupBy: 'raw_sha256', groupSize: " +
		strconv.Itoa(fusedGroupSize) + " }" +
		"))), :embedding, '" + documentEmbeddingProperty + "', :candidates)" +
		")) WHERE score >= :min_relevance LIMIT " + strconv.Itoa(limit)
}

// fusedDenseOptions is the options map of the fused statement's vector.neighbors. scope is the
// WHERE of a scoped search, and empty for an unscoped one.
//
// Unscoped, the space is `where: { embed_space: :space }`: ArcadeDB #10169, the `where` row of the
// vector.neighbors options table (arcadedb-docs, reference/extended-functions/vector.adoc, since
// 26.11.1). It tests the predicate on each candidate the search meets, where a `filter` subquery
// listed every passage of the space on every call: 3.7 to 4.8 ms against 5.1 to 6.6 ms on 561
// passages, with the same ordered answers
// (docs/superpowers/verification/2026-12-11-arcadedb-26-12-1-vector-where.md). Bound as :space, a
// blank, unknown or null space matches nothing, so it cannot widen the search.
//
// Which plan runs is the engine's. With the library in one space the predicate keeps nearly every
// record and the graph is walked; a space under arcadedb.vectorIndex.prefilterMaxSelectivity (20% of
// the vectors) is listed through the `embed_space` index and scored directly. PROFILE does not show
// which, so that is read from the documentation and not observed.
//
// Scoped, the filter subquery stays: the documentation prefers `where` for a restriction that keeps
// a sizeable share of the records and `filter` for a small list, and a scope names few documents.
func fusedDenseOptions(scope string) string {
	if scope == "" {
		return "{ where: { embed_space: :space }, maxDistance: :max_distance }"
	}
	return "{ filter: (SELECT @rid FROM " + documentPassageType + " WHERE " + scope + ").@rid, " +
		"maxDistance: :max_distance }"
}
