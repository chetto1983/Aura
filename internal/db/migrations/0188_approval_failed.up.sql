-- The Activity panel's Approvazioni tab says when an approved call then failed: an accepted card
-- whose tool returned an error reads "non riuscita", not as a call that went through.
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0187 was the head.
-- Spec: docs/superpowers/specs/2026-12-20-activity-panel-design.md, "After the Task 2b VM check".
--
-- WHY A COLUMN, NOT aura.tool_invocations. The ledger's end row is keyed on the resumed turn's
-- request_id, which the record does not hold, its writes are best effort, and a tool_call_id
-- repeats across rounds: a failed call and its successful retry in one conversation cannot be told
-- apart by call id or by time. The runner knows the outcome when it ends the record, and writes it
-- in the same compare-and-set that moves running to done. A call recovered after a crash, whose
-- outcome nobody saw, stays false.
ALTER TABLE aura.tool_approvals
    ADD COLUMN failed boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT tool_approvals_failed_is_done CHECK (NOT failed OR status = 'done');
