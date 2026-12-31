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

// correctionsBeyond are the corrections of the job that are not among read.
func (p DelegationPayload) correctionsBeyond(read []string) []Correction {
	return slices.DeleteFunc(slices.Clone(p.Corrections), func(c Correction) bool { return slices.Contains(read, c.ID) })
}

// readBefore are the corrections the worker had read when it stopped to ask: its history has them. A
// worker parked by a version that did not note them has none, and reads them again.
func (p DelegationPayload) readBefore() []string {
	if p.Resume == nil {
		return nil
	}
	return slices.Clone(p.Resume.Read)
}

func correctionTexts(corrections []Correction) []string {
	texts := make([]string, len(corrections))
	for i, correction := range corrections {
		texts[i] = correction.Text
	}
	return texts
}

// recordedInbox notes in the worker's history what the agent drains, where the agent puts it.
type recordedInbox struct {
	*steer.WorkerInbox
	history *historyRecorder
}

func (i recordedInbox) Drain(sessionID string) []steer.Message {
	msgs := i.WorkerInbox.Drain(sessionID)
	i.history.steered(msgs)
	return msgs
}

// steerInbox keeps a worker without an inbox at a nil interface, which the agent asks nothing.
func steerInbox(inbox *steer.WorkerInbox, history *historyRecorder) agent.SteerInbox {
	if inbox == nil {
		return nil
	}
	return recordedInbox{WorkerInbox: inbox, history: history}
}
