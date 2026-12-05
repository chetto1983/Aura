package agui

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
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
	mux.HandleFunc("GET "+crmBase+"/schema/{entity}", s.crmRoute(s.handleCRMSchema))
	mux.HandleFunc("GET "+crmBase+"/{entity}", s.crmRoute(s.handleCRMList))
	mux.HandleFunc("GET "+crmBase+"/{entity}/{id}", s.crmRoute(s.handleCRMShow))
}

// crmPerPage is Relaticle's own maximum for a list tool (BaseListTool::MAX_PER_PAGE).
const crmPerPage = 25

// crmMaxPage is Relaticle's own bound on `page` (its list tools' schema).
const crmMaxPage = 1_000_000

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
	id := r.PathValue("id")
	if !crmIDPattern.MatchString(id) {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_id"})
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

func (s *Server) handleCRMSchema(w http.ResponseWriter, r *http.Request) {
	s.answerCRM(r.Context(), w, r.PathValue("entity"), mcp.CRMSchema, nil)
}

func (s *Server) handleCRMPipeline(w http.ResponseWriter, r *http.Request) {
	s.answerCRM(r.Context(), w, "opportunities", mcp.CRMPipeline, nil)
}

// crmListArgs builds a list call from the query string: `page`, `sort` (`field` or `-field`),
// `filter` (a JSON object in Relaticle's filter grammar), `include` (the singular relations a row
// carries, such as a person's company) and `q`, a search on the field that names the record,
// which the caller turns into a filter.
func crmListArgs(r *http.Request) (map[string]any, error) {
	query := r.URL.Query()
	args := map[string]any{"per_page": crmPerPage, "page": 1}
	if raw := query.Get("page"); raw != "" {
		page, err := strconv.Atoi(raw)
		if err != nil || page < 1 || page > crmMaxPage {
			return nil, errors.New("page must be a whole number from 1")
		}
		args["page"] = page
	}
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
	if len(relations) > 5 {
		return nil, errors.New("include takes at most 5 relations")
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
	body := payload.Structured
	if len(body) == 0 && json.Valid([]byte(payload.Text)) {
		body = json.RawMessage(payload.Text)
	}
	if len(body) == 0 {
		slog.Warn("crm: a tool answered without JSON", "entity", redact.Line(entity), "verb", verb)
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "crm_unreadable"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}
