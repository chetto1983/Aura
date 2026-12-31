package swarm

import (
	"slices"
	"strings"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/steer"
)

// Correction is one change of the person's to a background job.
type Correction struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// correctionTurns are the corrections a worker begins with: the person's words, after the brief or
// the history it goes on from, in the envelope one that comes later has.
func correctionTurns(corrections []Correction) []llm.Message {
	if len(corrections) == 0 {
		return nil
	}
	var words strings.Builder
	for _, correction := range corrections {
		marked, _ := agent.MarkSteer(steer.Message{Source: "cockpit", Text: correction.Text})
		words.WriteString(marked)
	}
	return []llm.Message{{Role: llm.RoleUser, Content: words.String()}}
}

func correctionIDs(corrections []Correction) []string {
	ids := make([]string, len(corrections))
	for i, correction := range corrections {
		ids[i] = correction.ID
	}
	return ids
}

// correctionsBeyond are the corrections of the job that are not among read, as the person wrote them.
func (p DelegationPayload) correctionsBeyond(read []string) []string {
	var unread []string
	for _, correction := range p.Corrections {
		if !slices.Contains(read, correction.ID) {
			unread = append(unread, correction.Text)
		}
	}
	return unread
}

// steerInbox keeps a worker without an inbox at a nil interface, which the agent asks nothing.
func steerInbox(inbox *steer.WorkerInbox) agent.SteerInbox {
	if inbox == nil {
		return nil
	}
	return inbox
}
