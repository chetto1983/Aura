-- The Activity panel's Approvazioni tab titles a decided card by the words the card showed: the
-- title the tool's MCP server declares (Tool.Title, else Annotations.Title) and the recipients its
-- declared recipient_fields name, writeOnly ones masked. Both are recorded when the card is parked,
-- so the history keeps what the card showed after the server changes; a grant keeps the title of
-- the card that created it. Rows written before this migration carry '' and show the tool name.
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0185 was the head.
-- Spec: docs/superpowers/specs/2026-12-20-activity-panel-design.md, "Amendment: an Approvazioni tab".
--
-- The 120-character bounds match the runner's cut (utf8cut.RunePrefix); Postgres length() counts
-- characters, as the cut does.
ALTER TABLE aura.tool_approvals
    ADD COLUMN title text NOT NULL DEFAULT '' CHECK (length(title) <= 120),
    ADD COLUMN recipients text NOT NULL DEFAULT '' CHECK (length(recipients) <= 120);

ALTER TABLE aura.gateway_approval_grants
    ADD COLUMN title text NOT NULL DEFAULT '' CHECK (length(title) <= 120);

-- The panel's read of the decided cards, today and yesterday (ListDecidedToolApprovals).
CREATE INDEX tool_approvals_identity_decided_idx ON aura.tool_approvals (identity_id, decided_at)
    WHERE decided_at IS NOT NULL;
