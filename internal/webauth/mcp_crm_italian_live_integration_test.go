//go:build mcp_live_integration

package webauth

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/goleak"

	auramcp "github.com/chetto1983/aura/internal/mcp"
)

// Relaticle speaks Italian (plan 2026-12-05-crm-relaticle-serves-aura-identities, Task 2). The team
// workspace is created at the container's first start in APP_LOCALE=it, so its field and stage names
// are stored in Italian, and the MCP route answers in that locale.
func TestCRMLiveSpeaksItalian(t *testing.T) {
	ignoreExisting := goleak.IgnoreCurrent()
	t.Cleanup(func() { goleak.VerifyNone(t, ignoreExisting) })
	t.Cleanup(http.DefaultClient.CloseIdleConnections)

	person := newLiveCRMPerson("it", "Misura Italiano")
	session := person.session(t, newLiveTokenIssuer(t))
	crm := openLiveCRMDatabase(t)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	t.Run("the schema names fields and stages in Italian", func(t *testing.T) {
		opportunity := liveCRMSchema(t, ctx, session, "opportunity")
		assertLiveCRMField(t, opportunity, "stage", "Fase", "Prospezione", "Qualificazione", "Analisi delle esigenze",
			"Proposta di valore", "Identificazione dei decisori", "Analisi della percezione", "Proposta/Preventivo", //nolint:misspell // Italian "preventivo" (price quote), not "prevention".
			"Negoziazione/Revisione", "Chiusa vinta", "Chiusa persa")
		assertLiveCRMField(t, opportunity, "close_date", "Data di chiusura")
		assertLiveCRMField(t, liveCRMSchema(t, ctx, session, "task"), "status", "Stato", "Da fare", "In corso", "Completata")
	})
	t.Run("a validation error is Italian", func(t *testing.T) {
		result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "create-company-tool", Arguments: map[string]any{}})
		if err != nil {
			t.Fatal(err)
		}
		if payload, isError := auramcp.DecodeToolPayload(result); !isError || !strings.Contains(payload.Text, "obbligatori") {
			t.Fatalf("a company with no name answered isError=%v %q, want an Italian validation error", isError, payload.Text)
		}
	})
	// TaskField::doneNames finds the done option by its name in every offered locale; without `it`
	// among them, a task set to "Completata" would count as overdue. The open task is the control:
	// it shows the count moves at all.
	t.Run("a task set to Completata is done", func(t *testing.T) {
		before := liveCRMOverdueTasks(t, ctx, session, crm)
		createLiveCRMOverdueTask(t, ctx, session, "Da fare")
		if got := liveCRMOverdueTasks(t, ctx, session, crm); got != before+1 {
			t.Fatalf("an open task due in the past: overdue %d, want %d", got, before+1)
		}
		createLiveCRMOverdueTask(t, ctx, session, "Completata")
		if got := liveCRMOverdueTasks(t, ctx, session, crm); got != before+1 {
			t.Fatalf("a completed task due in the past: overdue %d, want %d", got, before+1)
		}
	})
}

type liveCRMCustomField struct {
	Name    string `json:"name"`
	Options []struct {
		Label string `json:"label"`
	} `json:"options"`
}

func liveCRMSchema(t *testing.T, ctx context.Context, session *sdkmcp.ClientSession, entity string) map[string]liveCRMCustomField {
	t.Helper()
	var schema struct {
		CustomFields map[string]liveCRMCustomField `json:"custom_fields"`
	}
	if err := json.Unmarshal([]byte(callLiveToolText(t, ctx, session, "get-crm-schema-tool", map[string]any{"entity_type": entity})), &schema); err != nil {
		t.Fatalf("the %s schema: %v", entity, err)
	}
	return schema.CustomFields
}

func assertLiveCRMField(t *testing.T, fields map[string]liveCRMCustomField, code, name string, options ...string) {
	t.Helper()
	field := fields[code]
	labels := []string{}
	for _, option := range field.Options {
		labels = append(labels, option.Label)
	}
	if field.Name != name || !slices.Equal(labels, append([]string{}, options...)) {
		t.Errorf("field %s is %q with options %q, want %q with %q", code, field.Name, labels, name, options)
	}
}

// Relaticle's CrmSummaryQuery keeps the summary for 60 seconds in Laravel's cache, which compose puts in
// the CRM's own database (CACHE_STORE=database), so each read drops it first. The service in Go keeps
// no summary and has no such table.
func liveCRMOverdueTasks(t *testing.T, ctx context.Context, session *sdkmcp.ClientSession, crm *pgxpool.Pool) int {
	t.Helper()
	if os.Getenv("AURA_CRM_LIVE_SERVER") != "go" {
		if _, err := crm.Exec(ctx, "DELETE FROM cache WHERE key LIKE '%crm_summary_%'"); err != nil {
			t.Fatalf("drop the cached CRM summary: %v", err)
		}
	}
	var summary struct {
		Tasks struct {
			Overdue int `json:"overdue"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(callLiveToolText(t, ctx, session, "get-crm-summary-tool", map[string]any{})), &summary); err != nil {
		t.Fatalf("the CRM summary: %v", err)
	}
	return summary.Tasks.Overdue
}

// Due two days ago, so no time zone makes it today.
func createLiveCRMOverdueTask(t *testing.T, ctx context.Context, session *sdkmcp.ClientSession, status string) {
	t.Helper()
	id := liveCRMRecordID(t, callLiveToolText(t, ctx, session, "create-task-tool", map[string]any{
		"title":         "Compito " + status + " [aura-misura]",
		"custom_fields": map[string]any{"status": status, "due_date": time.Now().UTC().AddDate(0, 0, -2).Format("2006-01-02")},
	}))
	t.Cleanup(func() {
		callLiveToolText(t, context.Background(), session, "delete-task-tool", map[string]any{"id": id})
	})
}
