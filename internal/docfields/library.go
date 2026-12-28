package docfields

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// The library, as the Documenti view lists it: every indexed document, whether or not anyone has
// labelled it, with its fields. A document is named by its IndexedDocument.search_document_id,
// the id document_search returns too, and its record is created when it is first written.

// sortColumns are the orders a list may ask for, each by its IndexedDocument property.
var sortColumns = map[string]string{"file_name": "file_name", "indexed_at": "indexed_at", "document_date": "df_date"}

// DocumentRow is one document of the library with its fields.
type DocumentRow struct {
	ID          string     `json:"id"`
	SourceKey   string     `json:"source_key"`
	FileName    string     `json:"file_name"`
	FileType    string     `json:"file_type"`
	SizeBytes   int64      `json:"size_bytes"`
	IndexedAt   string     `json:"indexed_at"`
	RawSHA256   string     `json:"raw_sha256,omitempty"`
	RecordID    string     `json:"record_id,omitempty"`
	Values      []Value    `json:"values"`
	Guesses     []Value    `json:"guesses,omitempty"`
	ReviewedAt  *time.Time `json:"reviewed_at,omitempty"`
	NeedsReview bool       `json:"needs_review"`
	// Match is, in a content search, the document's best-scoring passage.
	Match *PassageMatch `json:"match,omitempty"`
}

// DocumentDetail is one document with what the operator rejected and its history.
type DocumentDetail struct {
	DocumentRow
	Rejections []ValueRef  `json:"rejections"`
	History    []Event     `json:"history"`
	Duplicates []Duplicate `json:"duplicates"`
}

// ListQuery filters, orders and pages the library. Fields holds the label ids a document must
// hold, Exclude the ones it must not (its types, counterparties and tags), and Unassigned the
// fields that must hold nothing: "type", "counterparty", "tags". Fields.IncludeUnreviewed decides,
// for all three, whether suggestions count. SearchMode selects filename matching or the content
// index. Inbox is the documents filled and not confirmed yet, independently of NeedsReview suggestions.
// FileType defaults to documents; all explicitly includes media, code and unknown extensions.
// SourceKeys and SourcePrefixes are a scope: the objects named, or any below a folder. DocumentIDs
// narrows to known documents by the id the search returns. DuplicatesOnly keeps the documents
// whose bytes another document also holds.
// Sort is a column of sortColumns, descending with a leading "-". Counts is how much of the
// result List counts.
type ListQuery struct {
	Fields         arcadedb.FieldFilter
	Exclude        arcadedb.FieldFilter
	Unassigned     []string
	Search         string
	SearchMode     string
	FileType       string
	Inbox          bool
	SourceKeys     []string
	SourcePrefixes []string
	DocumentIDs    []string
	Custom         []CustomFilter
	NeedsReview    bool
	DuplicatesOnly bool
	// Note searches the notes alone: a plain search never matches a note (spec A3, as paperless).
	Note   string
	Sort   string
	Offset int
	Limit  int
	Counts CountMode
}

// fieldProperties maps a field the library counts, and a filter may ask to be empty, to its
// stamped property; tags are empty when the list is.
var fieldProperties = map[string]string{"type": "df_type", "counterparty": "df_counterparty", "tags": "df_tags"}

// Facets counts, per field, how many documents of a result hold each value.
type Facets map[string]map[string]int

// ListResult is one page of the library, the size of the whole result and its facets, as far as
// its query's Counts asked for them.
type ListResult struct {
	Rows   []DocumentRow `json:"rows"`
	Total  int           `json:"total"`
	Facets Facets        `json:"facets"`
}

const documentRowColumns = "search_document_id, source_key, file_name, size_bytes, indexed_at, raw_sha256"

// Select is every document a query admits, minus the ones excluded: what "select all in the
// filter" applies to.
func (s *Store) Select(ctx context.Context, identityID string, q ListQuery, exclude []string) (ids []string, err error) {
	defer func() { err = withoutDetail(err) }()
	sc, err := s.libraryScope(ctx, identityID, q)
	if err != nil {
		return nil, err
	}
	rows, err := sc.client.Query(ctx, "SELECT search_document_id FROM IndexedDocument WHERE "+sc.where+" ORDER BY search_document_id", sc.params)
	if arcadedb.IsMissingType(err, arcadedb.IndexedDocumentType) {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("select documents: %w", err)
	}
	ids = make([]string, 0, len(rows))
	for _, row := range rows {
		if id := str(row["search_document_id"]); !slices.Contains(exclude, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// Document reads one document, its rejections and its history.
func (s *Store) Document(ctx context.Context, identityID, documentID string) (DocumentDetail, error) {
	c, err := s.client(ctx, identityID)
	if err != nil {
		return DocumentDetail{}, err
	}
	rows, err := c.Query(ctx, "SELECT "+documentRowColumns+" FROM IndexedDocument WHERE search_document_id = :id",
		map[string]any{"id": documentID})
	if err != nil && !arcadedb.IsMissingType(err, arcadedb.IndexedDocumentType) {
		return DocumentDetail{}, fmt.Errorf("read document: %w", err)
	}
	if len(rows) == 0 {
		return DocumentDetail{}, fmt.Errorf("%w: document %s", ErrNotFound, documentID)
	}
	found, err := withFields(ctx, c, decodeRows(rows))
	if err != nil {
		return DocumentDetail{}, err
	}
	detail := DocumentDetail{DocumentRow: found[0], Rejections: []ValueRef{}, History: []Event{}}
	if detail.Duplicates, err = duplicatesOf(ctx, c, detail.DocumentRow); err != nil {
		return DocumentDetail{}, err
	}
	if detail.RecordID == "" {
		return detail, nil
	}
	f, _, err := byKey(ctx, c, detail.SourceKey)
	if err != nil {
		return DocumentDetail{}, err
	}
	detail.Rejections = append(detail.Rejections, f.Rejections...)
	history, err := s.History(ctx, identityID, detail.RecordID)
	detail.History = append(detail.History, history...)
	return detail, err
}

// ApplyToDocuments changes the named documents by d, as the operator, creating the records of
// documents nobody labelled yet.
func (s *Store) ApplyToDocuments(ctx context.Context, identityID string, documentIDs []string, d Diff) error {
	if err := validateDiff(d); err != nil {
		return err
	}
	chosen := make([]ValueRef, 0, len(d.Set))
	for _, v := range d.Set {
		chosen = append(chosen, v.ref())
	}
	if err := s.takeLabels(ctx, identityID, chosen); err != nil {
		return err
	}
	d, err := s.adoptInDiff(ctx, identityID, d)
	if err != nil {
		return err
	}
	recordIDs, err := s.documentRecords(ctx, identityID, documentIDs)
	if err != nil {
		return err
	}
	return s.ApplyDiff(ctx, identityID, recordIDs, d, SetByOperator)
}

// ReviewDocuments marks the named documents reviewed.
func (s *Store) ReviewDocuments(ctx context.Context, identityID string, documentIDs []string) error {
	recordIDs, err := s.documentRecords(ctx, identityID, documentIDs)
	if err != nil {
		return err
	}
	return s.MarkReviewed(ctx, identityID, recordIDs)
}

// scope is a query resolved against an identity's library: its client, its filter and the
// filter's parameters, and the content search's matches when it has one.
type scope struct {
	client *arcadedb.Client
	where  string
	params map[string]any
	hits   *contentHits
}

// libraryScope resolves the identity's client and the query's predicate, in the stored form once
// the library is complete. A query is refused before any database is resolved. A content search
// reads the passages here, once, or takes them from the identity's searches of the last minutes
// while its library has not changed, and the predicate names the documents it found.
func (s *Store) libraryScope(ctx context.Context, identityID string, q ListQuery) (scope, error) {
	params := map[string]any{}
	where, err := arcadedb.FieldPredicate(q.Fields, params)
	if err != nil {
		return scope{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := validateWorkspaceQuery(q); err != nil {
		return scope{}, err
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return scope{}, err
	}
	stored, err := s.stored(ctx, identityID, c)
	if err != nil {
		return scope{}, err
	}
	predicates := append([]string{where}, libraryPredicates(q, params, stored)...)
	if q.SearchMode != "content" || strings.TrimSpace(q.Search) == "" {
		return scope{client: c, where: strings.Join(predicates, " AND "), params: params}, nil
	}
	rows, err := c.Query(ctx, "SELECT name FROM schema:types WHERE name = :name", map[string]any{"name": arcadedb.IndexedDocumentType})
	if err != nil {
		return scope{}, err
	}
	if len(rows) == 0 {
		return scope{client: c, where: "1 = 0", params: params}, nil
	}
	version, err := readLibraryVersion(ctx, c)
	if err != nil {
		return scope{}, err
	}
	phrase := lucenePhrase(q.Search)
	hits, err := s.searches.hits(ctx, identityID, phrase, version, s.now(), func(ctx context.Context) (contentHits, error) {
		return readContentHits(ctx, c, phrase)
	})
	if err != nil {
		return scope{}, err
	}
	if len(hits.keys) == 0 {
		return scope{client: c, where: "1 = 0", params: params, hits: &hits}, nil
	}
	params["content_keys"] = hits.keys
	predicates = append(predicates, "source_key IN :content_keys")
	return scope{client: c, where: strings.Join(predicates, " AND "), params: params, hits: &hits}, nil
}

// libraryPredicates are the list's own filters beside the search's: exclusions, empty fields, the
// name search and the review state, the file type and the inbox read from what is stored when
// stored is true. A document holding no value passes an exclusion.
func libraryPredicates(q ListQuery, params map[string]any, stored bool) []string {
	property := func(name string) string {
		if q.Fields.IncludeUnreviewed {
			return name
		}
		return name + "_ok"
	}
	var out []string
	for _, excluded := range []struct {
		property, param string
		ids             []string
	}{{"df_type", "not_types", q.Exclude.Types}, {"df_counterparty", "not_counterparties", q.Exclude.Counterparties}} {
		if len(excluded.ids) > 0 {
			params[excluded.param] = excluded.ids
			out = append(out, fmt.Sprintf("(%[1]s IS NULL OR %[1]s NOT IN :%[2]s)", property(excluded.property), excluded.param))
		}
	}
	if len(q.Exclude.Tags) > 0 {
		params["not_tags"] = q.Exclude.Tags
		out = append(out, fmt.Sprintf("(%[1]s IS NULL OR NOT (%[1]s CONTAINSANY :not_tags))", property("df_tags")))
	}
	for _, field := range q.Unassigned {
		name := fieldProperties[field]
		if field == "tags" {
			out = append(out, fmt.Sprintf("(%[1]s IS NULL OR %[1]s.size() = 0)", property(name)))
		} else {
			out = append(out, property(name)+" IS NULL")
		}
	}
	if search := strings.TrimSpace(q.Search); search != "" && q.SearchMode != "content" {
		params["search"] = "%" + arcadedb.EscapeLike(strings.ToLower(search)) + "%"
		out = append(out, "file_name.toLowerCase() LIKE :search")
	}
	if q.NeedsReview {
		out = append(out, "df_needs_review = true")
	}
	if q.DuplicatesOnly {
		out = append(out, duplicatesPredicate)
	}
	return append(out, workspacePredicates(q, params, stored)...)
}

// documentRecords is the record id of each named document, in order, created for those that have
// none: one script for every missing record. A name that is no document of this identity's is
// ErrNotFound, which is what another identity's document is too.
func (s *Store) documentRecords(ctx context.Context, identityID string, documentIDs []string) ([]string, error) {
	ids := slices.Compact(slices.Sorted(slices.Values(documentIDs)))
	if len(ids) == 0 {
		return nil, invalid("no document named")
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return nil, err
	}
	rows, err := c.Query(ctx, "SELECT source_key FROM IndexedDocument WHERE search_document_id IN :ids", map[string]any{"ids": ids})
	if err != nil && !arcadedb.IsMissingType(err, arcadedb.IndexedDocumentType) {
		return nil, fmt.Errorf("read documents: %w", err)
	}
	if len(rows) != len(ids) {
		return nil, fmt.Errorf("%w: %d of %d documents", ErrNotFound, len(ids)-len(rows), len(ids))
	}
	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, str(row["source_key"]))
	}
	return s.recordsFor(ctx, c, identityID, keys)
}

// recordsFor returns the record id of each key, inserting the missing ones in one script. A
// concurrent first use may insert one first; the UNIQUE index refuses the script, and the next
// round reads what it wrote.
func (s *Store) recordsFor(ctx context.Context, c *arcadedb.Client, identityID string, keys []string) ([]string, error) {
	for range 3 {
		rows, err := c.Query(ctx, "SELECT source_key, record_id FROM DocumentFields WHERE source_key IN :keys", map[string]any{"keys": keys})
		if err != nil {
			return nil, fmt.Errorf("read document fields: %w", err)
		}
		held := make(map[string]string, len(rows))
		for _, row := range rows {
			held[str(row["source_key"])] = str(row["record_id"])
		}
		sc := newScript()
		now := s.now().Format(timeLayout)
		for _, key := range keys {
			if held[key] == "" {
				held[key] = uuid.NewString()
				sc.add("INSERT INTO DocumentFields SET source_key = " + sc.bind(key) + ", record_id = " + sc.bind(held[key]) +
					", values = [], rejections = [], tags = [], tags_ok = [], created_at = " + sc.bind(now) + ", updated_at = " + sc.bind(now))
			}
		}
		if len(sc.statements) > 0 {
			if _, err := c.Script(ctx, sc.text(), sc.params); arcadedb.IsDuplicateKey(err) {
				continue
			} else if err != nil {
				return nil, fmt.Errorf("create document fields for %s: %w", identityID, err)
			}
		}
		out := make([]string, 0, len(keys))
		for _, key := range keys {
			out = append(out, held[key])
		}
		return out, nil
	}
	return nil, fmt.Errorf("create document fields for %s: the records kept changing underneath", identityID)
}

// withFields attaches to each row its record's values, when it has one, in one request.
func withFields(ctx context.Context, c *arcadedb.Client, rows []DocumentRow) ([]DocumentRow, error) {
	if len(rows) == 0 {
		return rows, nil
	}
	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, row.SourceKey)
	}
	records, err := c.Query(ctx, "SELECT FROM DocumentFields WHERE source_key IN :keys", map[string]any{"keys": keys})
	if err != nil {
		return nil, fmt.Errorf("read document fields: %w", err)
	}
	byKey := make(map[string]Fields, len(records))
	for _, record := range records {
		f := decodeFields(record)
		byKey[f.SourceKey] = f
	}
	for i := range rows {
		f, ok := byKey[rows[i].SourceKey]
		if !ok {
			continue
		}
		rows[i].RecordID, rows[i].ReviewedAt = f.RecordID, f.ReviewedAt
		rows[i].Values = append(rows[i].Values, f.Values...)
		rows[i].Guesses = f.Guesses
		rows[i].NeedsReview = f.projection().NeedsReview
	}
	return rows, dropDeadGuesses(ctx, c, rows)
}

// dropDeadGuesses leaves out the guesses whose label the person has since deleted: taken, one would
// set an id that names nothing. Without a guess of a label it asks nothing.
func dropDeadGuesses(ctx context.Context, c *arcadedb.Client, rows []DocumentRow) error {
	names := func(g Value) bool {
		_, labelled := listOfField[g.Field]
		return labelled && !strings.HasPrefix(g.ValueKey, proposedPrefix)
	}
	var ids []string
	for _, row := range rows {
		for _, g := range row.Guesses {
			if names(g) {
				ids = append(ids, g.ValueKey)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	labels, err := c.Query(ctx, "SELECT id FROM DocumentLabel WHERE id IN :ids", map[string]any{"ids": ids})
	if err != nil {
		return fmt.Errorf("read the labels of the guesses: %w", err)
	}
	living := make(map[string]bool, len(labels))
	for _, label := range labels {
		living[str(label["id"])] = true
	}
	for i := range rows {
		rows[i].Guesses = slices.DeleteFunc(rows[i].Guesses, func(g Value) bool { return names(g) && !living[g.ValueKey] })
	}
	return nil
}

func decodeRows(rows []map[string]any) []DocumentRow {
	out := make([]DocumentRow, 0, len(rows))
	for _, row := range rows {
		size, _ := row["size_bytes"].(float64)
		out = append(out, DocumentRow{ID: str(row["search_document_id"]), SourceKey: str(row["source_key"]),
			FileName: str(row["file_name"]), FileType: fileTypeFromName(str(row["file_name"])), SizeBytes: int64(size), IndexedAt: str(row["indexed_at"]), RawSHA256: str(row["raw_sha256"]), Values: []Value{}})
	}
	return out
}

// sortKey is the column a sort orders by and whether it descends. The list's default is the
// newest first.
func sortKey(sort string) (column string, desc bool, err error) {
	if sort == "" {
		return "indexed_at", true, nil
	}
	column, ok := sortColumns[strings.TrimPrefix(sort, "-")]
	if !ok {
		return "", false, invalid("unknown sort %q", sort)
	}
	return column, strings.HasPrefix(sort, "-"), nil
}

// orderBy orders by column, then by source_key, which breaks a tie; keyDesc reverses the tie too.
func orderBy(column string, desc, keyDesc bool) string {
	direction := func(desc bool) string {
		if desc {
			return " DESC"
		}
		return ""
	}
	return column + direction(desc) + ", source_key" + direction(keyDesc)
}

func listOrder(sort string) (string, error) {
	column, desc, err := sortKey(sort)
	if err != nil {
		return "", err
	}
	return orderBy(column, desc, false), nil
}
