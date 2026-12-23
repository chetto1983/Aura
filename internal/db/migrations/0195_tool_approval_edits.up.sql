-- A message that leaves can be corrected in its approval card before it is sent. The record keeps what
-- the person may change, and what they did change.
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0194 was the head.
-- Spec: docs/superpowers/specs/2026-12-22-edit-before-sending-design.md.
--
-- message_fields: NULL is a call that is not a message, and every card parked before this migration;
-- empty is a message with nothing to edit; else the arguments the person may change, in the order the
-- tool's server declares them. It is written once, when the call is parked, so a server that changes
-- its declaration does not widen a waiting card.
-- operator_edits: the fields the person changed, by name, with the text that was sent.
ALTER TABLE aura.tool_approvals
    ADD COLUMN message_fields text[],
    ADD COLUMN operator_edits jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(operator_edits) = 'object');
