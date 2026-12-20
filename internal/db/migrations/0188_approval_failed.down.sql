-- Reverse 0188: an approved call that failed reads as approved again.
ALTER TABLE aura.tool_approvals
    DROP CONSTRAINT IF EXISTS tool_approvals_failed_is_done,
    DROP COLUMN IF EXISTS failed;
