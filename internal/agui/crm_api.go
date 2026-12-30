package agui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/modules"
	"github.com/chetto1983/aura/internal/redact"
)

// CRMRecords runs the cockpit's CRM calls on the team CRM (internal/agent/mcptools/crm_caller.go):
// one tool per entity and verb, from a fixed table, on the session of the identity in ctx.
type CRMRecords interface {
	Call(ctx context.Context, entity, verb string, args map[string]any) (mcp.ToolPayload, error)
}

// SetCRM wires the CRM surface's caller. Until then every CRM route answers 503.
func (s *Server) SetCRM(records CRMRecords) {
	s.crm = records
}

const crmBase = "/api/crm"

func (s *Server) registerCRMRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+crmBase+"/pipeline", s.crmRoute(s.handleCRMPipeline))
	mux.HandleFunc("GET "+crmBase+"/search", s.crmRoute(s.handleCRMSearch))
	mux.HandleFunc("GET "+crmBase+"/account", s.crmRoute(s.handleCRMAccount))
	mux.HandleFunc("GET "+crmBase+"/summary", s.crmRoute(s.handleCRMSummary))
	mux.HandleFunc("GET "+crmBase+"/schema/{entity}", s.crmRoute(s.handleCRMSchema))
	mux.HandleFunc("GET "+crmBase+"/media/{uuid}", s.crmRoute(s.handleCRMMedia))
	mux.HandleFunc("POST "+crmBase+"/files", s.crmRoute(s.handleCRMFileUpload))
	mux.HandleFunc("GET "+crmBase+"/{entity}", s.crmRoute(s.handleCRMList))
	mux.HandleFunc("GET "+crmBase+"/{entity}/{id}", s.crmRoute(s.handleCRMShow))
	mux.HandleFunc("GET "+crmBase+"/history/{entity}/{id}", s.crmRoute(s.handleCRMHistory))
	mux.HandleFunc("POST "+crmBase+"/{entity}", s.crmRoute(s.handleCRMCreate))
	mux.HandleFunc("PATCH "+crmBase+"/{entity}/{id}", s.crmRoute(s.handleCRMUpdate))
	mux.HandleFunc("DELETE "+crmBase+"/{entity}/{id}", s.crmRoute(s.handleCRMDelete))
	mux.HandleFunc("POST "+crmBase+"/{entity}/upsert", s.crmRoute(s.handleCRMUpsert))
	s.registerAddressBookRoute(mux)
	s.registerCRMSettingsRoutes(mux)
}

// crmRecordMaxBytes bounds the write of a record: the longest formatted text one keeps, 200 KB, with the rest
// of it. JSON writes six bytes for one at most, as Go does for a `&`. The CRM's service has the same
// (internal/crm/crmserver/server.go).
const crmRecordMaxBytes = 6*200_000 + 64<<10

// crmPerPage is Relaticle's own maximum for a list tool (BaseListTool::MAX_PER_PAGE).
const crmPerPage = 25

// crmMaxPage is Relaticle's own bound on `page` (its list tools' schema).
const crmMaxPage = 1_000_000

// crmMaxIncludes bounds `include`. Relaticle sets none; a company's panel reads six (its people,
// deals, creator, owner, and its notes and tasks counted).
const crmMaxIncludes = 8

// crmMaxFilterBytes bounds the filter the surface sends: Relaticle takes at most 20 conditions and
// 100 values in a list, which fit in far less.
const crmMaxFilterBytes = 8 << 10

var (
	crmSortPattern = regexp.MustCompile(`^-?[a-z][a-z0-9_.]{0,63}$`)
	// A relation or one of Relaticle's counts, which are camelCase (`peopleCount`).
	crmRelationPattern = regexp.MustCompile(`^[a-z][A-Za-z_]{0,31}$`)
	crmIDPattern       = regexp.MustCompile(`^[0-9A-Za-z]{1,64}$`)
)

// crmRoute resolves the caller before any CRM call. The call must run as the signed-in person,
// so a request without an authenticated principal is refused, never sent as the local identity.
func (s *Server) crmRoute(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.moduleOff(w, r, modules.CRM) {
			return
		}
		if s.crm == nil {
			writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "crm_unavailable"})
			return
		}
		identityID := principalFrom(r.Context())
		if identityID == "" {
			writeJSONStatus(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
			return
		}
		h(w, r.WithContext(identityctx.WithIdentityID(r.Context(), identityID)))
	}
}

func (s *Server) handleCRMList(w http.ResponseWriter, r *http.Request) {
	entity := r.PathValue("entity")
	args, err := crmListArgs(r)
	if err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_query", "message": err.Error()})
		return
	}
	s.answerCRM(r.Context(), w, entity, mcp.CRMList, args)
}

func (s *Server) handleCRMShow(w http.ResponseWriter, r *http.Request) {
	id, ok := crmPathID(w, r)
	if !ok {
		return
	}
	args := map[string]any{"id": id}
	include, err := crmInclude(r.URL.Query().Get("include"))
	if err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_query", "message": err.Error()})
		return
	}
	if len(include) > 0 {
		args["include"] = include
	}
	s.answerCRM(r.Context(), w, r.PathValue("entity"), mcp.CRMShow, args)
}

// handleCRMHistory is a record's history, most recent save first, 25 a page: who, when, what
// changed, and Aura's run for the agent's saves (prd.md §13, 2026-12-06).
func (s *Server) handleCRMHistory(w http.ResponseWriter, r *http.Request) {
	id, ok := crmPathID(w, r)
	if !ok {
		return
	}
	page, err := crmPage(r.URL.Query().Get("page"))
	if err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_query", "message": err.Error()})
		return
	}
	s.answerCRM(r.Context(), w, r.PathValue("entity"), mcp.CRMHistory, map[string]any{"record_id": id, "page": page})
}

func (s *Server) handleCRMCreate(w http.ResponseWriter, r *http.Request) {
	args, ok := decodeCRMBody(w, r)
	if !ok {
		return
	}
	s.answerCRM(r.Context(), w, r.PathValue("entity"), mcp.CRMCreate, args)
}

// handleCRMUpdate sends only the fields the body names, so a concurrent edit of another field
// survives; the id is the path's, never the body's.
func (s *Server) handleCRMUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := crmPathID(w, r)
	if !ok {
		return
	}
	args, ok := decodeCRMBody(w, r)
	if !ok {
		return
	}
	if _, named := args["id"]; named {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_body", "message": "id"})
		return
	}
	args["id"] = id
	s.answerCRM(r.Context(), w, r.PathValue("entity"), mcp.CRMUpdate, args)
}

// handleCRMDelete is the person's own delete, confirmed in the cockpit: no approval card, as for
// their other writes (spec §7). Relaticle's delete is soft.
func (s *Server) handleCRMDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := crmPathID(w, r)
	if !ok {
		return
	}
	s.answerCRM(r.Context(), w, r.PathValue("entity"), mcp.CRMDelete, map[string]any{"id": id})
}

func crmPathID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !crmIDPattern.MatchString(id) {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_id"})
		return "", false
	}
	return id, true
}

// decodeCRMBody reads a write's fields as raw JSON, so the values reach Relaticle byte for byte:
// a number, a date or an option id is never re-encoded on the way. The application/json gate is
// the CSRF floor; the caller's table decides which fields an entity takes. A body too large has an answer of
// its own (413 crm_too_long), for a person can make it shorter.
func decodeCRMBody(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	var body map[string]json.RawMessage
	err := strictDecodeJSON(w, r, &body, decodeOpts{maxBytes: crmRecordMaxBytes})
	if _, tooLong := errors.AsType[*http.MaxBytesError](err); tooLong {
		writeJSONStatus(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "crm_too_long"})
		return nil, false
	}
	if err != nil || body == nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return nil, false
	}
	args := make(map[string]any, len(body)+1)
	for field, value := range body {
		args[field] = value
	}
	return args, true
}

func (s *Server) handleCRMSchema(w http.ResponseWriter, r *http.Request) {
	s.answerCRM(r.Context(), w, r.PathValue("entity"), mcp.CRMSchema, nil)
}

func (s *Server) handleCRMPipeline(w http.ResponseWriter, r *http.Request) {
	s.answerCRM(r.Context(), w, "opportunities", mcp.CRMPipeline, nil)
}

// handleCRMSummary is the overview, as Relaticle's summary tool counts it: nothing in it names a
// person or a record, so it passes through.
func (s *Server) handleCRMSummary(w http.ResponseWriter, r *http.Request) {
	s.answerCRM(r.Context(), w, "", mcp.CRMSummary, nil)
}

// crmPage reads `page`, 1 when absent, within Relaticle's own bounds.
func crmPage(raw string) (int, error) {
	if raw == "" {
		return 1, nil
	}
	page, err := strconv.Atoi(raw)
	if err != nil || page < 1 || page > crmMaxPage {
		return 0, errors.New("page must be a whole number from 1")
	}
	return page, nil
}

// crmListArgs builds a list call from the query string: `page`, `sort` (`field` or `-field`),
// `filter` (a JSON object in Relaticle's filter grammar), `include` (the singular relations a row
// carries, such as a person's company) and `q`, a search on the field that names the record,
// which the caller turns into a filter.
func crmListArgs(r *http.Request) (map[string]any, error) {
	query := r.URL.Query()
	page, err := crmPage(query.Get("page"))
	if err != nil {
		return nil, err
	}
	args := map[string]any{"per_page": crmPerPage, "page": page}
	if sort := query.Get("sort"); sort != "" {
		if !crmSortPattern.MatchString(sort) {
			return nil, errors.New("sort must name one field")
		}
		args["sort"] = crmSort(sort)
	}
	if raw := query.Get("filter"); raw != "" {
		var filter map[string]any
		if len(raw) > crmMaxFilterBytes || json.Unmarshal([]byte(raw), &filter) != nil || len(filter) == 0 {
			return nil, errors.New("filter must be a JSON object")
		}
		args["filter"] = filter
	}
	if q := strings.TrimSpace(query.Get("q")); q != "" {
		args[mcp.CRMSearchArg] = q
	}
	include, err := crmInclude(query.Get("include"))
	if err != nil {
		return nil, err
	}
	if len(include) > 0 {
		args["include"] = include
	}
	return args, nil
}

// crmSort turns `name` or `-name` into Relaticle's sort object: its list tools refuse a string
// ("Il campo sort deve essere un array", measured 2026-12-05).
func crmSort(sort string) map[string]any {
	if field, desc := strings.CutPrefix(sort, "-"); desc {
		return map[string]any{"field": field, "direction": "desc"}
	}
	return map[string]any{"field": sort, "direction": "asc"}
}

func crmInclude(raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}
	relations := strings.Split(raw, ",")
	if len(relations) > crmMaxIncludes {
		return nil, fmt.Errorf("include takes at most %d relations", crmMaxIncludes)
	}
	for _, relation := range relations {
		if !crmRelationPattern.MatchString(relation) {
			return nil, errors.New("include must list relation names")
		}
	}
	return relations, nil
}

// answerCRM calls the table's tool and answers with its structured content.
func (s *Server) answerCRM(ctx context.Context, w http.ResponseWriter, entity, verb string, args map[string]any) {
	payload, err := s.crm.Call(ctx, entity, verb, args)
	if err != nil {
		writeCRMError(w, entity, verb, err)
		return
	}
	body := crmBody(payload)
	if len(body) == 0 {
		slog.Warn("crm: a tool answered without JSON", "entity", redact.Line(entity), "verb", verb)
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "crm_unreadable"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(s.crmMedia.rewrite(body))
}

// crmBody prefers the text when it is a JSON object. Laravel's Response::structured sends the
// same content twice, the text with its keys in PHP's order; the SDK decodes structuredContent
// into a map, and marshalling it again sorts the keys. A schema's custom_fields is an object
// whose order is the order the form shows the fields in.
func crmBody(payload mcp.ToolPayload) json.RawMessage {
	text := bytes.TrimSpace([]byte(payload.Text))
	if bytes.HasPrefix(text, []byte("{")) && json.Valid(text) {
		return text
	}
	if len(payload.Structured) > 0 {
		return payload.Structured
	}
	if json.Valid(text) {
		return text
	}
	return nil
}
