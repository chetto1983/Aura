package agui

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/redact"
)

// writeCRMError keeps the failures apart, so the surface never shows a failure as an empty list:
// Relaticle refused the call (422, with its own message, in Italian), the CRM is not there (503),
// it stayed busy past the transport's wait (429, with Retry-After), the write is over the CRM's limit
// (413), or the call did not reach it (502).
func writeCRMError(w http.ResponseWriter, entity, verb string, err error) {
	var refused *mcp.ToolCallError
	var busy *mcp.BusyError
	switch {
	case errors.As(err, &busy):
		w.Header().Set("Retry-After", strconv.Itoa(int(busy.RetryAfter.Seconds())))
		writeJSONStatus(w, http.StatusTooManyRequests, map[string]string{"error": "crm_busy"})
	case errors.Is(err, mcp.ErrCRMNoRoute):
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	case errors.Is(err, mcp.ErrCRMBadArgument):
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_body", "message": err.Error()})
	case errors.Is(err, mcp.ErrCRMTooLong):
		writeJSONStatus(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "crm_too_long"})
	case errors.Is(err, mcp.ErrCRMUnavailable):
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "crm_unavailable"})
	case errors.As(err, &refused):
		writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": "crm_refused", "message": refused.Message})
	default:
		slog.Warn("crm: call failed", "entity", redact.Line(entity), "verb", verb, "err", redact.Line(err.Error()))
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "crm_unreachable"})
	}
}
