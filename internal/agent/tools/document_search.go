package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/documents"
)

// DocumentLibrary is the retrieval seam the document_search tool depends on,
// narrowed to the one method it calls so tests can supply a fake without the
// whole documents service.
type DocumentLibrary interface {
	Retrieve(context.Context, documents.RetrievalRequest) (documents.RetrievalResponse, error)
}

// DocumentSearch is the tool that answers questions about the user's uploaded
// documents, returning passages that carry their own provenance.
type DocumentSearch struct {
	Library DocumentLibrary
	// Fields resolves and counts the field filters. Nil refuses them: there is no store to read.
	Fields DocumentFieldFilters
}

type documentSearchArgs struct {
	Query       string   `json:"query"`
	Limit       int      `json:"limit"`
	DocumentIDs []string `json:"document_ids"`
	Neighbours  int      `json:"neighbours"`
	Offset      int      `json:"offset"`
	Note        string   `json:"note"`
	documentFieldArgs
}

// documentSearchResult is the retrieval answer plus what each field filter did and the lists a
// filter can name. Those two come first: encoding/json writes fields in declaration order, and a
// result past the preview cap is cut inside the passages, while the agent picks its next filter
// from them. Documents is the model's view of the answer's documents (document_search_view.go),
// which shadows the embedded response's own.
type documentSearchResult struct {
	Filters []documentFilterReport  `json:"filters,omitempty"`
	Lists   *docfields.LibraryLists `json:"library_lists,omitempty"`
	listingPage
	DocumentFields map[string]docfields.FieldNames `json:"document_fields,omitempty"`
	Omitted        []omittedDocument               `json:"omitted_documents,omitempty"`
	documents.RetrievalResponse
	Documents []viewDocument `json:"documents"`
}

func (t *DocumentSearch) Spec() Spec {
	return Spec{
		Name:    "document_search",
		Summary: "Search the user's uploaded documents and return provenance-bearing passages and openable files.",
		// This text is the ONE description of the capability: cmd/aura's MCP server exposes
		// the same handlers for evaluation and takes its description from this Spec, so what
		// is measured there is what the agent is actually told here.
		Description: "THE tool for questions about the operator's uploaded documents (PDF, DOCX, XLSX, PPTX, " +
			"CSV, HTML, MD, TXT and more). It returns reconciled documents with bounded passages; each passage " +
			"carries a citation_token, which holds the source hash and the character span, and a locator holding " +
			"the document's OWN heading_path; each document carries the source SHA-256 and per-leg retrieval " +
			"evidence with its size, passage count and index time, and the answer carries an explicit " +
			"degradation or abstention status. " +
			"A document with unreadable is in the library but its text could not be read: do not open it and " +
			"try no other tool on it, unless the operator then asks for it (gives you the password, has you " +
			"split the file). Tell the operator which file it is, why it cannot be read and what " +
			"helps, as the value says, never that nothing was found in it; its score and its place in the " +
			"list say nothing of whether it holds the answer. " +
			"Read the passages before answering: a filename match alone is not evidence, and abstained:true " +
			"means this library does not hold the answer -- say so rather than answering from your own " +
			"knowledge. " +
			"A question that will take more than a few searches or many long passages -- a comparison across " +
			"documents, everything the library says on a topic -- belongs in a worker: call swarm_spawn with one " +
			"goal that states the question, the answer format and that each fact must carry its citation_token, " +
			"so the passages are read in the worker's context and only its report enters this conversation. " +
			"One or two lookups: search here yourself. " +
			"Before calling an empty answer final, read indexing: it is how far the ingest has got, and " +
			"status \"running\" means the library has not caught up yet, so a document added moments ago may " +
			"simply not be there YET rather than be absent -- say that, and search again instead of " +
			"concluding the file does not exist. status \"ready\" means the ingest has caught up, so an " +
			"empty answer really is an empty answer. " +
			"In an answer to the operator cite ONLY the document's title and the locator's heading_path returned " +
			"here; the citation_token is for a worker's report and for your own tools. Never cite a section, " +
			"chapter or page number you read inside the passage text: a passage starts wherever its chunk " +
			"starts, so the numbering visible in it is usually not its own. heading_path names the " +
			"section the passage STARTS in, and a long passage runs on past it: it places the passage, " +
			"not every line inside it, so quote the text you are relying on rather than telling a reader " +
			"that section holds it. " +
			"When a passage stops mid-table or mid-definition, the rest of it is in the ADJACENT chunk, which " +
			"no rephrasing of the query will ever rank -- repeat the search with neighbours to pull the " +
			"passages either side of every hit, each with its own citation_token and locator. " +
			"When a hit reports requires_open, or the question is about the whole file rather than one passage " +
			"-- any count, sum, average, maximum, grouping, sort, cross-column filter or 'how many' over a " +
			"spreadsheet or table, and any conversion -- call document_open with that document_id; it writes " +
			"the real file into /workspace, and uploaded documents are not otherwise on the filesystem. " +
			"query may be a question, a topic, an entity, an exact identifier or a filename. Quote a name or a " +
			"phrase that must appear verbatim, as in \"Ubuntu Mono\": a document carrying every quoted phrase, " +
			"identifier and filename of the query ranks first whatever its score, with an exact evidence leg; " +
			"a term the library holds in hundreds of passages is checked only in its best-matching ones. " +
			"exact_terms lists what the search checked word for word. When it is absent no name was, so an " +
			"abstention may only mean the name was not quoted: quote it and search again. score is the " +
			"document's similarity to the question, and 0 for a document that only an exact term admitted: " +
			"its exact evidence carries the term's match score, and its place in the list, not its score, " +
			"says it answers first. " +
			"A ranked search shows whole documents up to about 12,000 characters; the lowest-ranked ones past that are named in " +
			"omitted_documents, with id, title and score, and their text is not shown: to read them, search " +
			"again with the same query and document_ids set to those ids. A larger limit adds names " +
			"there, not text. " +
			"Omit query to list up to " +
			"limit of the documents type, counterparty, tags or a date bound admit, or of the whole library with no " +
			"filter, most recently added first, with matching_documents saying how many there are in all: that is " +
			"how to answer 'show me the documents tagged X' or 'what is in my library', which a ranked search can " +
			"miss. A listed document has no passages: " +
			"answer from its title and document_fields, and open it only to read its content. next_offset, when " +
			"present, is where the next page starts: pass it as offset to read on. " +
			"document_ids narrows a search to ids already returned to this operator, or, with no query, lists " +
			"those documents with their fields. " +
			"type, counterparty and tags narrow it to documents whose fields hold those names, from the " +
			"operator's own lists (case-insensitive, exact); tags_mode all asks for every tag; date_from and " +
			"date_to bound the document's date (YYYY-MM-DD); include_unreviewed false keeps only values the " +
			"operator set or accepted. filters in the result says what each admitted, whether a match rests on " +
			"suggestions, and the names on the list that resemble one that matched nothing -- correct the name, " +
			"or read library_lists for the names there are. " +
			"Three counts, three scopes: library_lists counts the whole library, suggestions included; " +
			"admitted_documents is what each filter admits on its own across the library; matching_documents is " +
			"what a listing's filters, @-scope, document_ids and include_unreviewed admit together. " +
			"library_lists in every result names the types and tags the operator's library holds, with how " +
			"many documents carry each: when the question asks for a kind of document or a quality its words " +
			"do not spell (internal, draft), filter by the listed name. " +
			"document_fields names each returned document's type, counterparty, document_date and tags; " +
			"reviewed true is a value the operator set or accepted, false a suggestion. Its notes are the " +
			"operator's own remarks on the document, newest first: at most 5, each cut at 600 characters " +
			"(truncated true), with notes_total saying how many there are. A note can settle what the file " +
			"cannot, such as whether an invoice was paid. " +
			"note searches those notes, which a query never matches: \"which documents did I mark as paid\" is " +
			"{\"note\":\"pagata\"}, in the operator's own words. With no query it lists the documents whose notes " +
			"hold it; with a query it ranks only them. Its filters entry says how many documents' notes match. " +
			"Files YOU created live under /workspace: read those with read_file/search_files instead. " +
			"Example: {\"query\":\"customer code for WPT SRL\",\"document_ids\":[\"doc_9f2c\"]}.",
		Parameters: json.RawMessage(`{
  "type": "object",
  "properties": {
    "query": {"type": "string", "minLength": 1, "description": "Natural-language question, fact, topic, or filename; quote a name that must appear verbatim. Omit it to list the documents the filters admit, or the whole library."},
    "limit": {"type": "integer", "minimum": 1, "maximum": 50, "description": "Maximum documents to return. Default 5 for a search, 8 for a listing. A search shows whole documents up to about 12,000 characters and names the rest in omitted_documents."},
    "document_ids": {"type": "array", "maxItems": 100, "items": {"type": "string", "minLength": 1}, "description": "Optional owner-scoped document ids: narrow a search, or with no query list those documents."},
    "note": {"type": "string", "minLength": 1, "maxLength": 1000, "description": "Words or a phrase to find in the operator's notes on documents, e.g. pagata. With no query it lists the noted documents; with a query it ranks only them."},
    "offset": {"type": "integer", "minimum": 0, "description": "Listing only (no query): skip this many documents; next_offset says where the next page starts."},
    "neighbours": {"type": "integer", "minimum": 0, "maximum": 3, "description": "Also return this many passages either side of every hit. Default 0."},
    "type": {"type": "array", "maxItems": 20, "items": {"type": "string", "minLength": 1}, "description": "Document type names, e.g. Fattura."},
    "counterparty": {"type": "array", "maxItems": 20, "items": {"type": "string", "minLength": 1}, "description": "Counterparty names."},
    "tags": {"type": "array", "maxItems": 20, "items": {"type": "string", "minLength": 1}, "description": "Tag names."},
    "tags_mode": {"type": "string", "enum": ["any", "all"], "description": "any (default) or all of tags."},
    "date_from": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$", "description": "Earliest document date, YYYY-MM-DD."},
    "date_to": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$", "description": "Latest document date, YYYY-MM-DD."},
    "include_unreviewed": {"type": "boolean", "description": "Match suggested values too. Default true."}
  }
}`),
		// This remains in the working set because choosing filesystem or public-web
		// search before the owner's private library is both a quality and privacy failure.
		Deferred: false,
	}
}

func (t *DocumentSearch) Execute(ctx context.Context, raw json.RawMessage) (ToolResult, error) {
	if t.Library == nil {
		return ToolResult{}, fmt.Errorf("document_search: document library is not configured")
	}
	var args documentSearchArgs
	if err := decodeStrictArgs(raw, &args); err != nil {
		return ToolResult{}, fmt.Errorf("document_search args: %w", err)
	}
	args.Query, args.Note = strings.TrimSpace(args.Query), strings.TrimSpace(args.Note)
	listing := args.Query == ""
	if args.Offset < 0 || (args.Offset > 0 && !listing) {
		return ToolResult{}, fmt.Errorf("document_search: offset pages a listing, which has no query, and cannot be negative")
	}
	if args.Limit < 0 {
		return ToolResult{}, fmt.Errorf("document_search: limit must be positive")
	}
	if args.Neighbours < 0 || args.Neighbours > documents.MaxRetrievalNeighbours {
		return ToolResult{}, fmt.Errorf(
			"document_search: neighbours must be between 0 and %d", documents.MaxRetrievalNeighbours,
		)
	}

	owner := ownerFromContext(ctx)
	fields, filters, err := t.fieldFilter(ctx, owner, args.documentFieldArgs)
	if err != nil {
		return ToolResult{}, fmt.Errorf("document_search: %w", err)
	}
	scope := args.DocumentIDs
	if args.Note != "" {
		var report documentFilterReport
		if report, scope, err = t.noteFilter(ctx, owner, args); err != nil {
			return ToolResult{}, fmt.Errorf("document_search: %w", err)
		}
		filters = append(filters, report)
	}
	response, page := filterAbstention(args.Query), listingPage{}
	switch {
	case admitsNothing(filters), args.Note != "" && !listing && len(scope) == 0:
	case listing:
		response, page, err = t.listDocuments(ctx, owner, fields, args)
	default:
		response, err = t.Library.Retrieve(ctx, documents.RetrievalRequest{
			IdentityID: owner, Query: args.Query,
			Limit: effectiveDocumentLimit(args.Limit, defaultSearchDocuments), DocumentIDs: scope,
			Neighbours: args.Neighbours, SourceScopes: documents.SourceScopesFromContext(ctx), Fields: fields,
		})
	}
	if err != nil {
		return ToolResult{}, fmt.Errorf("document_search: %w", err)
	}
	fitTo := searchFitCap(PreviewCap(ctx))
	if listing {
		fitTo = 0 // a listing pages with next_offset
	}
	out, err := marshalFitted(documentSearchResult{
		RetrievalResponse: response, Documents: searchView(response.Documents),
		Filters: filters, Lists: t.libraryLists(ctx, owner), listingPage: page,
		DocumentFields: t.documentFields(ctx, owner, response.Documents),
	}, fitTo)
	if err != nil {
		return ToolResult{}, fmt.Errorf("document_search: %w", err)
	}
	result, err := NewResult(ctx, string(out))
	if err != nil {
		return ToolResult{}, err
	}
	result.Provenance = &ToolResultProvenance{Source: "document_search", Trust: TrustTrusted}
	return result, nil
}

// decodeStrictArgs decodes exactly one JSON value into dst, refusing unknown fields, so a
// tool whose schema forbids extra properties also refuses them at call time.
func decodeStrictArgs(raw json.RawMessage, dst any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return fmt.Errorf("multiple JSON values")
		}
		return err
	}
	return nil
}
