-- The tool ledger records a call stopped while it ran as 'canceled'. The runner always wrote that
-- word, 0011's CHECK refused it, and the end row was lost: after a Stop the call was a start with
-- no end, and the cockpit showed it as done (lab VM, 2026-12-23).
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0193 was the head.
ALTER TABLE aura.tool_invocations DROP CONSTRAINT tool_invocations_status_check;
ALTER TABLE aura.tool_invocations ADD CONSTRAINT tool_invocations_status_check
    CHECK (status IS NULL OR status IN ('ok', 'error', 'canceled'));
