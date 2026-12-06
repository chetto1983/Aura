//go:build mcp_live_integration

package webauth

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type liveCRMActivity struct {
	Items []struct {
		Event string `json:"event"`
		By    string `json:"by"`
		Aura  *struct {
			Run   string `json:"run"`
			Actor string `json:"actor"`
		} `json:"aura"`
	} `json:"items"`
}

// A member's click and the same member's agent write one record; its history tells them apart.
// The cockpit's calls carry no actor; the agent's carry the run the bridge names
// (internal/agent/mcptools/bridge_actor.go), which the overlay records only beside Aura's own
// token (prd.md §13, 2026-12-06).
func testLiveCRMActivity(t *testing.T, tokens *LiveMCPTokenIssuer, crm *pgxpool.Pool) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	member := newLiveCRMPerson("history", "Misura Cronologia")
	token := member.token(t, tokens)
	run := "turn-" + uuid.NewString()
	click := openLiveResourceSessionWithToken(t, liveCRMResource, token, "crm-click")
	agent := openLiveResourceSessionWithHeaders(t, liveCRMResource, token, "crm-agent",
		map[string]string{"X-Aura-Actor-Run-Id": run, "X-Aura-Actor-Role": "parent"})
	forged := openLiveResourceSessionWithHeaders(t, liveCRMResource, token, "crm-forged",
		map[string]string{"X-Aura-Actor-Run-Id": run, "X-Aura-Actor-Role": "owner"})

	name := "Cronologia " + uuid.NewString()[:8] + " [aura-misura]"
	companyID := liveCRMRecordID(t, callLiveToolText(t, ctx, click, "create-company-tool", map[string]any{"name": name}))
	t.Cleanup(func() {
		callLiveToolText(t, context.Background(), click, "delete-company-tool", map[string]any{"id": companyID})
		if _, err := crm.Exec(context.Background(), "DELETE FROM activity_log WHERE subject_id = $1", companyID); err != nil {
			t.Errorf("drop the history of %s: %v", companyID, err)
		}
	})
	callLiveToolText(t, ctx, agent, "update-company-tool", map[string]any{"id": companyID, "name": name + " (agente)"})
	// A custom field alone: Relaticle inserts those rows itself (LabelledChangeLog), past Spatie's hook.
	domain := "cronologia-" + uuid.NewString()[:8] + ".aura-misura.test"
	callLiveToolText(t, ctx, agent, "update-company-tool", map[string]any{"id": companyID, "custom_fields": map[string]any{"domains": []string{domain}}})
	callLiveToolText(t, ctx, forged, "update-company-tool", map[string]any{"id": companyID, "name": name + " (altro)"})

	var history liveCRMActivity
	text := callLiveToolText(t, ctx, click, "list-activity-tool", map[string]any{"record_type": "company", "record_id": companyID})
	if err := json.Unmarshal([]byte(text), &history); err != nil {
		t.Fatalf("a member's history of one record: %v in %s", err, text)
	}
	if len(history.Items) != 4 {
		t.Fatalf("want the create and three updates, got %s", text)
	}
	// Most recent first: the update with an unknown role, the agent's two updates, the click's create.
	forgedEntry, clickEntry := history.Items[0], history.Items[3]
	if forgedEntry.Aura != nil || clickEntry.Aura != nil {
		t.Errorf("an entry without Aura's actor was recorded as Aura's: %s", text)
	}
	for _, agentEntry := range history.Items[1:3] {
		if agentEntry.Aura == nil || agentEntry.Aura.Run != run || agentEntry.Aura.Actor != "parent" {
			t.Errorf("an agent's update does not name its run %s: %s", run, text)
		}
	}
	for _, entry := range history.Items {
		if entry.By != member.profile.Name {
			t.Errorf("an entry is not the member's: %s", text)
		}
	}
}
