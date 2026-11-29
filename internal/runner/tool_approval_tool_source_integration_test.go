//go:build db_integration

package runner

import (
	"encoding/json"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/agenttest/shellbox"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/jackc/pgx/v5"
)

// M4: shell_exec is Normal tier, so its accepted call never reaches the gateway's approval step.
// Its one reservation still names the operator who resolved it and the scope the record holds,
// and the runner closes it with one end.
func TestToolSourcedAcceptRecordsTheOperator(t *testing.T) {
	t.Setenv("AURA_SHELL_DESTRUCTIVE_PATTERNS", `(?i)\brm\s+-rf\b`)
	pool := migratedRunnerPool(t)
	box := &shellbox.Box{}
	c := newContinuation(t, pool, []tools.Tool{box.Shell()},
		[]llm.ToolCall{agenttest.MakeToolCall("R", "shell_exec", rmBuildArgs)}, agenttest.TextChunks("stop", "done"))
	tokens := c.park()
	if got := box.Commands(); len(got) != 0 {
		t.Fatalf("the park round ran %v", got)
	}
	// T12-C4: the card is a choice of exactly one scope, once, never a free reply.
	var options []map[string]string
	asOwner(t, pool, localIdentityID, func(tx pgx.Tx) error {
		var raw []byte
		if err := tx.QueryRow(ownerCtx(), `SELECT options FROM aura.paused_states WHERE token = $1`, tokens["R"]).Scan(&raw); err != nil {
			return err
		}
		return json.Unmarshal(raw, &options)
	})
	if len(options) != 1 || options[0]["value"] != "gateway_scope:once:shell_exec" {
		t.Fatalf("the card's options = %v, want exactly once", options)
	}
	c.answer(c.r, tokens["R"], askuser.ActionAccept)
	c.next(c.r)

	var starts, ends int
	var operator, scope string
	asOwner(t, pool, localIdentityID, func(tx pgx.Tx) error {
		return tx.QueryRow(ownerCtx(), `SELECT count(*) FILTER (WHERE event_kind='start'), count(*) FILTER (WHERE event_kind='end'),
			coalesce(max(meta->>'operator_id') FILTER (WHERE event_kind='start'), ''),
			coalesce(max(meta->>'approval_scope') FILTER (WHERE event_kind='start'), '')
			FROM aura.tool_invocations WHERE conversation_id=$1 AND tool_call_id='R'`, c.convID).Scan(&starts, &ends, &operator, &scope)
	})
	record := readRecord(t, pool, tokens["R"])
	if starts != 1 || ends != 1 || operator != localIdentityID || scope != record.scope || scope != "once" {
		t.Fatalf("ledger of R: starts %d, ends %d, operator %q, scope %q (record %q); want 1, 1, the resolver, the record's once",
			starts, ends, operator, scope, record.scope)
	}
	if record.status != string(toolapprovals.StatusDone) || len(box.Commands()) != 1 {
		t.Fatalf("record %s, box ran %v; want done and the rm once", record.status, box.Commands())
	}
}
