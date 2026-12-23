-- Reverse 0195: a card no longer knows it is a message, nor what the person changed in it. The arguments
-- that ran stay in execute_args.
ALTER TABLE aura.tool_approvals
    DROP COLUMN IF EXISTS operator_edits,
    DROP COLUMN IF EXISTS message_fields;
