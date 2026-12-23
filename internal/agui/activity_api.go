package agui

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/chetto1983/aura/internal/activity"
)

// activity_api.go serves GET /api/activity: what the caller's Aura will do next and did on its
// own today and yesterday, for the cockpit's Activity panel.

type activityReader interface {
	Snapshot(ctx context.Context, identityID string) (activity.Snapshot, error)
}

// SetActivityReader wires the Activity panel's read. Until set, its route answers 503.
func (s *Server) SetActivityReader(r activityReader) { s.activity = r }

// ActivityRoute is the panel's read, mounted on the daemon's parent mux too.
const ActivityRoute = "GET /api/activity"

func (s *Server) registerActivityRoute(mux *http.ServeMux) {
	mux.HandleFunc(ActivityRoute, s.handleActivity)
}

type activityRowWire struct {
	At             time.Time       `json:"at"`
	Kind           string          `json:"kind"`
	ID             string          `json:"id"`
	TaskKind       string          `json:"taskKind,omitempty"`
	TaskPayload    json.RawMessage `json:"taskPayload,omitempty"`
	Status         string          `json:"status,omitempty"`
	Summary        string          `json:"summary,omitempty"`
	LastError      string          `json:"lastError,omitempty"`
	Attempts       int             `json:"attempts,omitempty"`
	ConversationID string          `json:"conversationId,omitempty"`
	Scope          string          `json:"scope,omitempty"`
	Brief          string          `json:"brief,omitempty"`
	ToolName       string          `json:"toolName,omitempty"`
	From           string          `json:"from,omitempty"`
	Subject        string          `json:"subject,omitempty"`
	Cause          string          `json:"cause,omitempty"`
	Title          string          `json:"title,omitempty"`
	Recipients     string          `json:"recipients,omitempty"`
	Details        string          `json:"details,omitempty"`
	OmittedChars   int             `json:"omittedChars,omitempty"`
	OmittedArgs    int             `json:"omittedArgs,omitempty"`
	NotUseful      bool            `json:"notUseful,omitempty"`
	Failed         bool            `json:"failed,omitempty"`
	Edits          []messageEdit   `json:"edits,omitempty"`
}

type activityDayWire struct {
	Date             string            `json:"date"`
	Rows             []activityRowWire `json:"rows"`
	Omitted          int               `json:"omitted"`
	Approvals        []activityRowWire `json:"approvals"`
	ApprovalsOmitted int               `json:"approvalsOmitted"`
}

// handleActivity answers for the AUTHENTICATED principal alone, admins included: no request
// parameter selects whose activity is read. 503 unwired; a store error is a sanitized 502 with
// no partial body.
func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	if s.activity == nil {
		http.Error(w, "activity not available", http.StatusServiceUnavailable)
		return
	}
	identityID := scopedIdentityID(r.Context())
	snap, err := s.activity.Snapshot(r.Context(), identityID)
	if err != nil {
		slog.Warn("agui: the activity read failed", "identity_id", identityID, "err", sanitizeErr(err))
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": sanitizeErr(err)})
		return
	}
	days := make([]activityDayWire, 0, len(snap.Days))
	for _, day := range snap.Days {
		days = append(days, activityDayWire{
			Date: day.Date, Rows: activityRowsWire(day.Rows), Omitted: day.Omitted,
			Approvals: activityRowsWire(day.Approvals), ApprovalsOmitted: day.ApprovalsOmitted,
		})
	}
	writeJSON(w, map[string]any{
		"timeZone": snap.TimeZone,
		"upcoming": schedulerTaskRows(snap.Upcoming),
		"days":     days,
	})
}

func activityRowsWire(rows []activity.Row) []activityRowWire {
	out := make([]activityRowWire, 0, len(rows))
	for _, row := range rows {
		edits := messageEdits(row.Edits)
		for i := range edits {
			edits[i].Value = SanitizeString(edits[i].Value)
		}
		out = append(out, activityRowWire{
			At: row.At, Kind: row.Kind, ID: row.ID, TaskKind: row.TaskKind,
			TaskPayload: schedulerPayload(row.TaskPayload), Status: row.Status,
			Summary: SanitizeString(row.Summary), LastError: SanitizeString(row.LastError),
			Attempts: row.Attempts, ConversationID: row.ConversationID, Scope: row.Scope,
			Brief: SanitizeString(row.Brief), ToolName: SanitizeString(row.ToolName), From: SanitizeString(row.From),
			Subject: SanitizeString(row.Subject), Cause: row.Cause, NotUseful: row.NotUseful,
			Title: SanitizeString(row.Title), Recipients: SanitizeString(row.Recipients),
			Details: SanitizeString(row.Details), OmittedChars: row.OmittedChars, OmittedArgs: row.OmittedArgs,
			Failed: row.Failed, Edits: edits,
		})
	}
	return out
}
