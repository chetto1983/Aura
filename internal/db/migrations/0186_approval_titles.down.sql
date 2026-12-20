-- Reverse 0186: the recorded titles and recipients are dropped; the panel shows tool names again.
DROP INDEX IF EXISTS aura.tool_approvals_identity_decided_idx;

ALTER TABLE aura.gateway_approval_grants DROP COLUMN IF EXISTS title;

ALTER TABLE aura.tool_approvals
    DROP COLUMN IF EXISTS recipients,
    DROP COLUMN IF EXISTS title;
