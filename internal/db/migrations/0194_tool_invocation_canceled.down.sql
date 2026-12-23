-- Reverse 0194: a canceled call becomes an error that says why, as the gateway wrote its own before,
-- and meta still carries "cancelled". The append-only trigger refuses an UPDATE to the table's owner
-- too, so the down lifts it around this one.
ALTER TABLE aura.tool_invocations DISABLE TRIGGER tool_invocations_no_update_delete;
UPDATE aura.tool_invocations SET status = 'error', error = 'context canceled' WHERE status = 'canceled';
ALTER TABLE aura.tool_invocations ENABLE TRIGGER tool_invocations_no_update_delete;

ALTER TABLE aura.tool_invocations DROP CONSTRAINT tool_invocations_status_check;
ALTER TABLE aura.tool_invocations ADD CONSTRAINT tool_invocations_status_check
    CHECK (status IS NULL OR status IN ('ok', 'error'));
