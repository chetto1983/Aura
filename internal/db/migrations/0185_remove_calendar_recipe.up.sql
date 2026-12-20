-- The calendar recipe is gone: Gofer's mail recipe is the agent's mail, calendar and contacts, and
-- the PIM it mounted is retired (docs/superpowers/plans/2026-12-19-remove-the-pim.md, Task 3).
-- Every removal is "if present": an install that never mounted the PIM has none of these rows.
-- aura.message_drafts keeps its email drafts as history; no CHECK is narrowed.

DELETE FROM aura.mcp_server WHERE source = 'recipe:calendar';
DELETE FROM aura.identity_mcp_oauth WHERE server_name = 'calendar';

-- starts_with, not LIKE 'calendar__%': in a LIKE pattern _ matches any character.
DELETE FROM aura.gateway_approval_grants WHERE starts_with(tool, 'calendar__');
DELETE FROM aura.gateway_tool_policies WHERE starts_with(tool, 'calendar__');
