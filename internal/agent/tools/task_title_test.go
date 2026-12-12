package tools

import (
	"encoding/json"
	"strings"
	"testing"
)

// The scheduler board heads a row with payload.title, so the tool has to ask for one: without it
// every job reads as its kind.
func TestTaskSchemaAsksForATitle(t *testing.T) {
	t.Parallel()
	var schema struct {
		Properties struct {
			Payload struct {
				Description string `json:"description"`
			} `json:"payload"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(taskParamsSchema), &schema); err != nil {
		t.Fatalf("schema: %v", err)
	}
	got := schema.Properties.Payload.Description
	for _, want := range []string{`"title"`, "operator's language"} {
		if !strings.Contains(got, want) {
			t.Errorf("payload description lacks %q: %s", want, got)
		}
	}
}
