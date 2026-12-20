//go:build db_integration

package runner

import (
	"errors"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// decidedOf is the conversation's one decided card as the Activity panel reads it.
func (c *continuation) decidedOf(since time.Time) toolapprovals.Decided {
	c.t.Helper()
	decided, err := c.store.DecidedBetween(ownerCtx(), localIdentityID, since, time.Now().Add(time.Minute))
	if err != nil {
		c.t.Fatalf("DecidedBetween: %v", err)
	}
	var mine []toolapprovals.Decided
	for _, d := range decided {
		if d.ConversationID == c.convID {
			mine = append(mine, d)
		}
	}
	if len(mine) != 1 {
		c.t.Fatalf("decided cards of the conversation = %+v, want one", mine)
	}
	return mine[0]
}

// An accepted call whose tool returned an error, as a Go error or inline in its result, is done
// and failed; one that ran clean is done alone; a declined card never ran and is never failed. Each
// reads back the card's own arguments, one per line, from the pause the park wrote.
func TestAnApprovedCallThatFailedReadsAsFailed(t *testing.T) {
	pool := migratedRunnerPool(t)
	for name, tc := range map[string]struct {
		action string
		fail   error
		inline string
		status toolapprovals.Status
		failed bool
	}{
		"accepted, the tool failed":      {askuser.ActionAccept, errors.New("failed to queue message"), "", toolapprovals.StatusDone, true},
		"accepted, the tool said failed": {askuser.ActionAccept, nil, "http_error 403", toolapprovals.StatusDone, true},
		"accepted, the tool ran":         {askuser.ActionAccept, nil, "", toolapprovals.StatusDone, false},
		"declined":                       {askuser.ActionDecline, errors.New("never runs"), "", toolapprovals.StatusDeclined, false},
	} {
		t.Run(name, func(t *testing.T) {
			since := time.Now().Add(-time.Minute)
			c := newContinuation(t, pool, nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "ok"))
			tool, _ := c.r.registry.Get("skill_manage")
			fixture := tool.(*parkFixtureTool)
			fixture.fail, fixture.inline = tc.fail, tc.inline
			c.answer(c.r, c.park()["G"], tc.action)
			if tc.action == askuser.ActionAccept {
				c.next(c.r)
			}
			got := c.decidedOf(since)
			if got.Status != tc.status || got.Failed != tc.failed {
				t.Fatalf("card = %s, failed %v; want %s, failed %v", got.Status, got.Failed, tc.status, tc.failed)
			}
			if got.Details != "action: delete\nname: obsolete-skill" {
				t.Fatalf("details = %q, want the card's arguments one per line", got.Details)
			}
		})
	}
}
