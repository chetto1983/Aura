package swarm

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// The job's title is what the panel and the figure say of it: the model's own, else the first 60
// runes of the first goal, never cut inside a character.
func TestSwarmSpawnTitle(t *testing.T) {
	emoji := strings.Repeat("🧪", 70)
	cases := []struct {
		name, title, goal, want string
	}{
		{"given", "Tre mini PC a confronto", "cerca", "Tre mini PC a confronto"},
		{"missing", "", "cerca i tre mini PC", "cerca i tre mini PC"},
		{"blank", "  \n ", "cerca", "cerca"},
		{"padded", "  Prezzi  ", "cerca", "Prezzi"},
		{"long goal of emoji", "", emoji, strings.Repeat("🧪", 60)},
		{"long title", emoji, "cerca", strings.Repeat("🧪", 60)},
		{"quotes and markup survive jsonb", `«Prezzi» <b>"sotto" 400€</b> \n`, "cerca", `«Prezzi» <b>"sotto" 400€</b> \n`},
		{"nothing to name it by", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &recordingDelegationEnqueueStore{}
			result, err := EnqueueDelegation(context.Background(), &DelegationEnqueuer{Store: store}, "identity-1",
				[]string{tc.goal, "second goal"}, DelegationPayload{ConversationID: "conv-1", Title: tc.title})
			if err != nil {
				t.Fatal(err)
			}
			for _, req := range store.requests {
				got, _ := req.Payload["title"].(string)
				if got != tc.want || !utf8.ValidString(got) {
					t.Fatalf("stored title = %q, want %q", got, tc.want)
				}
				back, err := delegationPayloadFromMap(req.Payload)
				if err != nil {
					t.Fatal(err)
				}
				if back.Title != tc.want {
					t.Fatalf("round trip title = %q, want %q", back.Title, tc.want)
				}
			}
			var queued delegationQueuedResult
			if err := json.Unmarshal([]byte(result), &queued); err != nil {
				t.Fatal(err)
			}
			if key, _ := store.requests[0].Payload["fanout_key"].(string); queued.Job == "" || queued.Job != key {
				t.Fatalf("job = %q, want the fan-out key %q", queued.Job, key)
			}
		})
	}
}
