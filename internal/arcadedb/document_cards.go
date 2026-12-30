package arcadedb

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// IndexedDocumentType is the vertex type services/ingest writes one record per object to.
// Its DDL lives in services/ingest/arcade.py, which mirrors document_schema.go.
const IndexedDocumentType = "IndexedDocument"

// IsMissingType reports whether err is ArcadeDB refusing a query because this tenant's
// database has no such type yet.
//
// That is not a fault, it is the empty library. The DDL for both ingestion types belongs to
// services/ingest (arcade.py ensure_schema, applied on every ingestion run), NOT to Aura's
// connect-time schema -- which is why an identity that has never had a document ingested
// legitimately has neither type, and why dropping the graph removes them until the next run.
//
// Measured live on 2026-08-31, after the memory graph was emptied: document_search handed
// the model `http 500: Type with name 'IndexedDocument' was not found`. It read that as a
// broken tool rather than an empty shelf, went looking for another way in, and burned the
// rest of the turn. An empty result is both the truth and the answer it can act on.
//
// Measured again on 2026-09-06 against a freshly bootstrapped operator: the card leg had
// been taught this and the fused passage leg had not, so the SAME empty library came back
// as `arcadedb_unavailable` -- an outage the engine was not having. The predicate takes the
// type name for that reason: one empty-library rule, both legs.
//
// The match is deliberately narrow -- the typed ServerError, ArcadeDB's own SchemaException
// class, AND the quoted type name -- so a real schema fault still surfaces as one.
func IsMissingType(err error, typeName string) bool {
	var serverErr *ServerError
	if !errors.As(err, &serverErr) {
		return false
	}
	return strings.Contains(serverErr.Exception, "SchemaException") &&
		strings.Contains(serverErr.Detail, "'"+typeName+"'")
}

// missingIndexedDocumentType is IsMissingType for the card leg's own type.
func missingIndexedDocumentType(err error) bool {
	return IsMissingType(err, IndexedDocumentType)
}

// DocumentCard is one document's own description, as the reconciler recorded it.
//
// It replaces the card the PostgreSQL control plane used to route, and carries no catalog
// id, tags or digest: an object has none of those, and the row that invented them is gone.
// SourceKey is the route back to the bytes; Card is what makes an aggregate answerable at
// all, because a question like "how many customers in Torino" is a property of the whole
// set and lives in no passage.
type DocumentCard struct {
	SearchDocumentID string
	SourceKind       string
	SourceKey        string
	FileName         string
	RawSHA256        string
	// NormalizedSHA256 hashes the EXTRACTED TEXT, where RawSHA256 hashes the bytes. Two
	// files can differ byte for byte and say exactly the same thing, and only this tells
	// that apart from two genuinely different documents. Empty for a record written before
	// services/ingest recorded it.
	NormalizedSHA256 string
	SizeBytes        int64
	PassageCount     int64
	Card             string
	Score            float64
	// Unreadable is why the file cannot be read; empty for one that can.
	Unreadable string
	// IndexedAt is when the reconciler last wrote this record. It is the only ordering a
	// caller can apply to two documents that carry the SAME file name, which the corpus
	// does hold: measured 2026-09-09, two meteo_caraglio_settimanale_verificato.docx of
	// 9028 and 7712 bytes, disagreeing on the forecast they contain.
	IndexedAt time.Time
}

// documentCardStatement scores a card the way a passage is scored, and that is the whole
// point: the two legs used to speak different languages -- BM25 here, a reranked cosine
// there -- so nothing could weigh one against the other and rankDocuments fell back to a
// precedence rule that made a document without passages unreachable. Measured 2026-09-09:
// gi_comuni_cap.xlsx, whose card names all seventeen of its columns, was absent from a
// search for its own filename.
//
// The shape is the one memory's recall already uses for two types at once: one reranked
// query per type, each returning a comparable score, merged on that score afterwards.
//
// AND binds more tightly than OR, so the two SEARCH_INDEX legs are parenthesized before the
// scope is applied; otherwise a card-text match could bypass every source filter.
func documentCardStatement(where string, limit int) string {
	lexical := "(SELECT @rid, $score FROM " + IndexedDocumentType +
		" WHERE (SEARCH_INDEX('" + IndexedDocumentType + "[card]', :query) = true" +
		" OR SEARCH_INDEX('" + IndexedDocumentType + "[file_name_words]', :query) = true)" +
		" AND " + where + ")"
	return "SELECT " + documentCardFields + ", score AS card_score FROM (" +
		"SELECT expand(`vector.rerank`((SELECT expand(`vector.fuse`(" +
		"`vector.neighbors`('" + IndexedDocumentType + "[embedding]', :embedding, :fetch, " +
		"{ filter: (SELECT @rid FROM " + IndexedDocumentType + " WHERE " + where + ").@rid, " +
		"maxDistance: :max_distance })," + lexical + "," +
		"{ fusion: 'RRF' }" +
		"))), :embedding, '" + documentEmbeddingProperty + "', :candidates)" +
		")) WHERE score >= :min_relevance ORDER BY card_score DESC, search_document_id ASC" +
		" LIMIT " + strconv.Itoa(limit)
}

// documentCardFields is every property the reader consumes, in the order decodeCard reads
// them. file_name_words is deliberately absent: it exists only to be indexed.
const documentCardFields = "search_document_id, source_kind, source_key, file_name, " +
	"raw_sha256, normalized_text_sha256, size_bytes, passage_count, card, indexed_at, unreadable"

// DocumentCardsScoped ranks documents by their own description, constrained by the same
// document ids and Garage source coordinates as the fused passage leg, and scored on the same
// reranked cosine against the query's vector. It needs that vector: an embedding failure takes
// it out together with the passage leg, and lexical mode (document_lexical.go) answers then.
// Both legs of the OR matter: the card matches what a document CONTAINS ("Fatturato",
// "Torino"), the split file name matches what it is CALLED. The name needs its own property
// because Lucene's StandardAnalyzer keeps "clienti_complesso.xlsx" as one token -- measured --
// so a search for "clienti" finds nothing against the raw name.
func (d *DocumentIndex) DocumentCardsScoped(
	ctx context.Context,
	filter CandidateFilter,
	query string,
	embedding []float64,
	space string,
) ([]DocumentCard, error) {
	filter, err := d.normalizeCandidateFilter(filter)
	if err != nil {
		return nil, err
	}
	query, err = d.validQuery(query)
	if err != nil {
		return nil, err
	}
	if err := validateDenseVector(embedding, d.config.Dimensions); err != nil {
		return nil, err
	}
	where, params, _ := candidateWhere(filter)
	if where, err = d.config.bindDense(where, params, space); err != nil {
		return nil, err
	}
	client, err := d.tenantClient(ctx, filter.IdentityID)
	if err != nil {
		return nil, err
	}
	params["query"] = escapeLucene(query)
	params["embedding"] = append([]float64(nil), embedding...)
	params["fetch"] = fusedDenseNeighbours
	params["candidates"] = min(max(filter.Limit*4, 20), d.config.MaxRetrievalCandidates)
	rows, err := client.Query(ctx, documentCardStatement(where, filter.Limit), params)
	if err != nil {
		if missingIndexedDocumentType(err) {
			return nil, nil // nothing ingested yet — an empty library, not a failure
		}
		return nil, fmt.Errorf("arcadedb: document cards: %w", err)
	}
	if len(rows) > filter.Limit {
		return nil, fmt.Errorf(
			"arcadedb: document card response has %d rows, limit is %d", len(rows), filter.Limit,
		)
	}
	cards := make([]DocumentCard, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for index, row := range rows {
		card, err := decodeDocumentCard(row)
		if err != nil {
			return nil, fmt.Errorf("arcadedb: document card %d: %w", index, err)
		}
		// The two SEARCH_INDEX legs are OR'd in one statement, so a document matching both
		// the card and its name comes back once -- but a duplicate would silently double
		// its weight in the ranking above, so it is refused rather than tolerated.
		if _, duplicate := seen[card.SearchDocumentID]; duplicate {
			return nil, fmt.Errorf("arcadedb: document card %s appears twice", card.SearchDocumentID)
		}
		seen[card.SearchDocumentID] = struct{}{}
		cards = append(cards, card)
	}
	return cards, nil
}

// ResolveDocumentScope narrows caller-supplied ids to the ones this identity actually has.
//
// An empty request means "every document" and returns an empty scope rather than an error:
// that is how the caller spells "do not filter", and turning it into a lookup of nothing
// would make the unscoped path -- the common one -- return no documents at all.
func (d *DocumentIndex) ResolveDocumentScope(
	ctx context.Context,
	identityID string,
	documentIDs []string,
) ([]string, error) {
	identityID = strings.TrimSpace(identityID)
	if err := validateIdentifier("document identity", identityID); err != nil {
		return nil, err
	}
	requested, err := d.normalizeDocumentIDs(documentIDs)
	if err != nil {
		return nil, err
	}
	if len(requested) == 0 {
		return nil, nil
	}
	client, err := d.tenantClient(ctx, identityID)
	if err != nil {
		return nil, err
	}
	rows, err := client.Query(ctx,
		"SELECT search_document_id FROM "+IndexedDocumentType+
			" WHERE search_document_id IN :ids ORDER BY search_document_id",
		map[string]any{"ids": requested})
	if err != nil {
		if missingIndexedDocumentType(err) {
			return nil, nil // no library, so none of the requested ids are in scope
		}
		return nil, fmt.Errorf("arcadedb: resolve document scope: %w", err)
	}
	scope := make([]string, 0, len(rows))
	for _, row := range rows {
		id, err := requiredString(row, "search_document_id")
		if err != nil {
			return nil, err
		}
		scope = append(scope, id)
	}
	return scope, nil
}

// DocumentByID resolves one document's record from the id a retrieval hit carries.
//
// This is the whole of what document_open used to do in five hops -- doc_<hex> to a catalog
// uuid, to the document, to its active version, to an asset id, to an object. The record
// carries source_key, so the answer is one lookup and the bytes are one Get away.
func (d *DocumentIndex) DocumentByID(
	ctx context.Context,
	identityID string,
	searchDocumentID string,
) (DocumentCard, error) {
	identityID = strings.TrimSpace(identityID)
	if err := validateIdentifier("document identity", identityID); err != nil {
		return DocumentCard{}, err
	}
	searchDocumentID = strings.TrimSpace(searchDocumentID)
	if err := validateIdentifier("document id", searchDocumentID); err != nil {
		return DocumentCard{}, err
	}
	client, err := d.tenantClient(ctx, identityID)
	if err != nil {
		return DocumentCard{}, err
	}
	rows, err := client.Query(ctx,
		"SELECT "+documentCardFields+" FROM "+IndexedDocumentType+
			" WHERE search_document_id = :id LIMIT 2",
		map[string]any{"id": searchDocumentID})
	if err != nil {
		if missingIndexedDocumentType(err) {
			// Identical to the zero-row case below: the caller asked for a document that
			// is not there, and an empty library is one way for that to be true.
			return DocumentCard{}, fmt.Errorf("arcadedb: document %s not found", searchDocumentID)
		}
		return DocumentCard{}, fmt.Errorf("arcadedb: document by id: %w", err)
	}
	if len(rows) == 0 {
		return DocumentCard{}, fmt.Errorf("arcadedb: document %s not found", searchDocumentID)
	}
	// search_document_id is UNIQUE-indexed, so two rows means the index is not doing its
	// job and picking either one would be arbitrary.
	if len(rows) > 1 {
		return DocumentCard{}, fmt.Errorf("arcadedb: document %s is not unique", searchDocumentID)
	}
	return decodeDocumentCard(rows[0])
}

// normalizeDocumentIDs trims, validates and de-duplicates caller-supplied document ids.
//
// Shared by every by-id lookup so a malformed id is refused identically in each, and so
// the bound on how many ids one statement may carry lives in a single place.
func (d *DocumentIndex) normalizeDocumentIDs(documentIDs []string) ([]string, error) {
	requested, err := validDocumentIDs(documentIDs)
	if err != nil {
		return nil, err
	}
	if len(requested) > d.config.MaxDocumentFilters {
		return nil, fmt.Errorf(
			"arcadedb: document filter count %d exceeds maximum %d",
			len(requested), d.config.MaxDocumentFilters)
	}
	return requested, nil
}

func validDocumentIDs(documentIDs []string) ([]string, error) {
	requested := make([]string, 0, len(documentIDs))
	seen := make(map[string]struct{}, len(documentIDs))
	for _, id := range documentIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if err := validateIdentifier("document filter id", id); err != nil {
			return nil, err
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		requested = append(requested, id)
	}
	return requested, nil
}

// DocumentNames resolves each id's display name, for hits the card leg never ranked.
//
// A Passage mirrors the CHUNK, not the object, so it carries no name: a document that
// reached the answer through the passage leg alone would be titled with the tail of its
// key, and a chat attachment's key is a uuid on purpose. The name is one record away in
// this same database, keyed by the id the hit already carries -- the same lookup
// document_open makes -- so it costs one statement per filter ceiling of ids rather than a
// field on every chunk. The passage leg can bring more documents than one statement may
// carry (240 measured on the lab VM, 2026-12-16), so the ids go in batches.
func (d *DocumentIndex) DocumentNames(
	ctx context.Context,
	identityID string,
	documentIDs []string,
) (map[string]string, error) {
	identityID = strings.TrimSpace(identityID)
	if err := validateIdentifier("document identity", identityID); err != nil {
		return nil, err
	}
	requested, err := validDocumentIDs(documentIDs)
	if err != nil {
		return nil, err
	}
	if len(requested) == 0 {
		return nil, nil
	}
	client, err := d.tenantClient(ctx, identityID)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(requested))
	for batch := range slices.Chunk(requested, d.config.MaxDocumentFilters) {
		rows, err := client.Query(ctx,
			"SELECT search_document_id, file_name FROM "+IndexedDocumentType+
				" WHERE search_document_id IN :ids",
			map[string]any{"ids": batch})
		if err != nil {
			if missingIndexedDocumentType(err) {
				return nil, nil // no library, so no names to resolve
			}
			return nil, fmt.Errorf("arcadedb: document names: %w", err)
		}
		if err := collectDocumentNames(names, rows); err != nil {
			return nil, err
		}
	}
	return names, nil
}

func collectDocumentNames(names map[string]string, rows []map[string]any) error {
	for index, row := range rows {
		id, err := requiredString(row, "search_document_id")
		if err != nil {
			return fmt.Errorf("arcadedb: document name %d: %w", index, err)
		}
		name, err := requiredString(row, "file_name")
		if err != nil {
			return fmt.Errorf("arcadedb: document name %s: %w", id, err)
		}
		names[id] = name
	}
	return nil
}

func decodeDocumentCard(row map[string]any) (DocumentCard, error) {
	card := DocumentCard{}
	var err error
	for _, field := range []struct {
		key    string
		target *string
	}{
		{"search_document_id", &card.SearchDocumentID},
		{"source_kind", &card.SourceKind},
		{"source_key", &card.SourceKey},
		{"file_name", &card.FileName},
		{"raw_sha256", &card.RawSHA256},
	} {
		if *field.target, err = requiredString(row, field.key); err != nil {
			return DocumentCard{}, err
		}
	}
	if !validSHA256(card.RawSHA256) {
		return DocumentCard{}, fmt.Errorf("document card carries an invalid SHA-256")
	}
	// The card itself is OPTIONAL, and that is deliberate: filecard returns an empty card
	// for a file it could not read, and a document that cannot be described still exists,
	// is still searchable by name, and can still be opened.
	if card.Card, err = optionalString(row, "card"); err != nil {
		return DocumentCard{}, err
	}
	// Optional for the same reason indexed_at is: it joined the schema after the first
	// records were written. Validated when present, because a hash that is not one would
	// silently alias two unrelated documents onto each other.
	if card.NormalizedSHA256, err = optionalString(row, "normalized_text_sha256"); err != nil {
		return DocumentCard{}, err
	}
	if card.Unreadable, err = optionalString(row, "unreadable"); err != nil {
		return DocumentCard{}, err
	}
	if card.NormalizedSHA256 != "" && !validSHA256(card.NormalizedSHA256) {
		return DocumentCard{}, fmt.Errorf("document card carries an invalid text SHA-256")
	}
	if card.SizeBytes, err = requiredInt64(row, "size_bytes", false); err != nil {
		return DocumentCard{}, err
	}
	if card.PassageCount, err = requiredInt64(row, "passage_count", false); err != nil {
		return DocumentCard{}, err
	}
	// Optional, unlike the rest: indexed_at joined the schema after the first records were
	// written, so a database reconciled before it existed still answers rather than failing
	// every card in it.
	indexedAt, err := optionalString(row, "indexed_at")
	if err != nil {
		return DocumentCard{}, err
	}
	if card.IndexedAt, err = ParseDateTime(indexedAt); err != nil {
		return DocumentCard{}, fmt.Errorf("document card indexed_at: %w", err)
	}
	card.Score = optionalFloat(row, "card_score")
	return card, nil
}

func optionalFloat(row map[string]any, key string) float64 {
	switch value := row[key].(type) {
	case float64:
		return value
	case int64:
		return float64(value)
	case int:
		return float64(value)
	default:
		return 0
	}
}
