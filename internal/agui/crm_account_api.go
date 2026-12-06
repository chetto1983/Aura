package agui

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/chetto1983/aura/internal/mcp"
)

type crmMember struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// handleCRMAccount is the person's own CRM account and the workspace's members, through
// Relaticle's who-ami-tool: the cockpit assigns a new task to its writer, offers the colleagues it
// may be assigned to, and groups the tasks by due date in the person's time zone. The members'
// emails and the token's abilities stay in the daemon.
func (s *Server) handleCRMAccount(w http.ResponseWriter, r *http.Request) {
	payload, err := s.crm.Call(r.Context(), "", mcp.CRMAccount, nil)
	if err != nil {
		writeCRMError(w, "account", mcp.CRMAccount, err)
		return
	}
	var account struct {
		User struct {
			crmMember
			Timezone string `json:"timezone"`
		} `json:"user"`
		Members []crmMember `json:"workspace_members"`
	}
	if err := json.Unmarshal(crmBody(payload), &account); err != nil || account.User.ID == "" {
		slog.Warn("crm: who-ami answered without an account", "err", err)
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "crm_unreadable"})
		return
	}
	if account.Members == nil {
		account.Members = []crmMember{}
	}
	writeJSON(w, map[string]any{
		"user":    map[string]string{"id": account.User.ID, "name": account.User.Name, "timezone": account.User.Timezone},
		"members": account.Members,
	})
}
