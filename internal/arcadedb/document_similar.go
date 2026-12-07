package arcadedb

import (
	"context"
	"fmt"
	"strconv"
)

// SimilarLegs selects which evidence ranks similar documents.
//
// Measured 2026-12-05 on the 15 related pairs of
// scripts/fixtures/document_retrieval_eval/related_pairs.json (similar_bench_test.go): dense
// recall@3 0.789 and MRR 0.922, More Like This 0.533 and 0.642, the two fused by `vector.fuse`
// 0.578 and 0.754, fused per document 0.600 and 0.766. Dense ships; the lexical leg only answers
// for a document with no vector. No fused leg is kept: it lost to dense alone (BASELINE OR DROP).
type SimilarLegs string

const (
	// SimilarLexical is More Like This over the passages' full-text index.
	SimilarLexical SimilarLegs = "lexical"
	// SimilarDense is the nearest passages to the mean of the document's passage vectors, one
	// per document.
	SimilarDense SimilarLegs = "dense"
)

// similarSourcePassages is More Like This's maxSourceDocs default: the engine refuses more
// source RIDs than that (https://docs.arcadedb.com/arcadedb/how-to/data-modeling/full-text-index,
// "More Like This Configuration"), so a long document is represented by its first 25 passages.
const similarSourcePassages = 25

// similarFetch bounds the passages More Like This returns, which firstPerDocument then reduces
// to documents (vector-search, "Bounding the cost of a full-text leg").
const similarFetch = 100

// SimilarResult is the documents most like one document, best first, and the legs that ranked
// them: SimilarLexical when the document has no vector in any space, whatever was asked.
type SimilarResult struct {
	DocumentIDs []string
	Legs        SimilarLegs
}

// similarSource is what the legs need to know about the document they start from.
type similarSource struct {
	excluded []string
	space    string
}

// SimilarDocuments returns up to limit other documents like documentID. The document itself
// and its exact copies (the same raw_sha256, which the detail lists as duplicates) are never
// returned. A document with no passages has nothing to compare and returns none.
func (c *Client) SimilarDocuments(ctx context.Context, documentID string, limit int, legs SimilarLegs) (SimilarResult, error) {
	if limit <= 0 {
		return SimilarResult{}, fmt.Errorf("arcadedb: similar documents need a positive limit")
	}
	switch legs {
	case SimilarLexical, SimilarDense:
	default:
		return SimilarResult{}, fmt.Errorf("arcadedb: unknown similar legs %q", legs)
	}
	source, found, err := c.similarSource(ctx, documentID)
	if err != nil || !found {
		return SimilarResult{Legs: legs}, err
	}
	params := map[string]any{"id": documentID, "excluded": source.excluded, "fetch": similarFetch, "limit": limit}
	if legs != SimilarLexical {
		vector, err := c.meanPassageVector(ctx, documentID, source.space)
		if err != nil {
			return SimilarResult{}, err
		}
		if vector == nil {
			legs = SimilarLexical
		}
		params["embedding"], params["space"] = vector, source.space
	}
	rows, err := c.Query(ctx, similarStatement(legs), params)
	if err != nil {
		return SimilarResult{}, fmt.Errorf("arcadedb: similar documents: %w", err)
	}
	return SimilarResult{DocumentIDs: firstPerDocument(rows, limit), Legs: legs}, nil
}

// similarSource reads the document's embedding space and the ids it must not be compared with:
// itself and its exact copies, by the IndexedDocument hash the detail's duplicates read too.
func (c *Client) similarSource(ctx context.Context, documentID string) (similarSource, bool, error) {
	rows, err := c.Query(ctx, "SELECT embed_space FROM "+documentPassageType+
		" WHERE search_document_id = :id ORDER BY ordinal LIMIT 1", map[string]any{"id": documentID})
	if err != nil {
		if IsMissingType(err, documentPassageType) {
			return similarSource{}, false, nil
		}
		return similarSource{}, false, fmt.Errorf("arcadedb: read the document's passages: %w", err)
	}
	if len(rows) == 0 {
		return similarSource{}, false, nil
	}
	source := similarSource{excluded: []string{documentID}, space: rowString(rows[0], "embed_space")}
	copies, err := c.Query(ctx, "SELECT search_document_id FROM "+IndexedDocumentType+" WHERE raw_sha256 IN "+
		"(SELECT raw_sha256 FROM "+IndexedDocumentType+" WHERE search_document_id = :id AND raw_sha256 <> '') "+
		"AND search_document_id <> :id", map[string]any{"id": documentID})
	if err != nil {
		return similarSource{}, false, fmt.Errorf("arcadedb: read the document's copies: %w", err)
	}
	for _, row := range copies {
		source.excluded = append(source.excluded, rowString(row, "search_document_id"))
	}
	return source, true, nil
}

// meanPassageVector is the element-wise mean of the document's passage vectors in its space,
// or nil when it has none.
func (c *Client) meanPassageVector(ctx context.Context, documentID, space string) ([]float64, error) {
	if space == "" {
		return nil, nil
	}
	rows, err := c.Query(ctx, "SELECT `vector.avg`("+documentEmbeddingProperty+") AS v FROM "+documentPassageType+
		" WHERE search_document_id = :id AND embed_space = :space AND "+documentEmbeddingProperty+" IS NOT NULL",
		map[string]any{"id": documentID, "space": space})
	if err != nil {
		return nil, fmt.Errorf("arcadedb: mean passage vector: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	values, _ := rows[0]["v"].([]any)
	vector := make([]float64, 0, len(values))
	for _, value := range values {
		f, ok := finiteFloat(value)
		if !ok {
			return nil, nil
		}
		vector = append(vector, f)
	}
	if len(vector) == 0 {
		return nil, nil
	}
	return vector, nil
}

// The two legs. Both leave out the excluded documents inside the search, so they never take a
// slot: `excludeSource` alone drops only the source passages, and a document longer than 25
// passages would match its own remaining ones. The dense leg's groupBy returns one row per
// document, its nearest passage (vector, "vector.neighbors()" options).
var (
	similarLexicalStatement = "SELECT search_document_id FROM " + documentPassageType +
		" WHERE SEARCH_INDEX_MORE('" + documentPassageType + "[text]', (SELECT @rid FROM " + documentPassageType +
		" WHERE search_document_id = :id ORDER BY ordinal LIMIT " + strconv.Itoa(similarSourcePassages) + ").@rid) = true" +
		" AND search_document_id NOT IN :excluded ORDER BY $similarity DESC LIMIT :fetch"
	similarDenseStatement = "SELECT search_document_id FROM (SELECT expand(`vector.neighbors`('" + documentPassageType +
		"[" + documentEmbeddingProperty + "]', :embedding, :limit, " +
		"{ where: 'embed_space = :space AND search_document_id NOT IN :excluded', groupBy: 'search_document_id' })))"
)

func similarStatement(legs SimilarLegs) string {
	if legs == SimilarDense {
		return similarDenseStatement
	}
	return similarLexicalStatement
}

// firstPerDocument keeps the ranked documents in order, each once, up to limit.
func firstPerDocument(rows []map[string]any, limit int) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, row := range rows {
		id := rowString(row, "search_document_id")
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if len(out) == limit {
			break
		}
	}
	return out
}
