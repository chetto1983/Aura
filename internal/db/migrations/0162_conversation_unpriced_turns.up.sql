-- Source: fix wave B of docs/superpowers/plans/2026-11-27-anthropic-provider.md (D-18).
-- Lands at 0162, the slot after `ls internal/db/migrations/ | tail -1` (0161) at landing time.
--
-- aura.conversations.total_cost_usd sums each assistant turn's cost, and a turn with no
-- honest price (llm.TurnCostUSD) added 0, so a conversation of unpriced Claude turns read
-- as free in the REPL list, the markdown dump and the cockpit. The total stays the priced
-- sum, like cache_metrics' daily aggregate (0161), and unpriced_turns counts the turns it
-- does not include, so every reader can say the total is partial or unknown. Existing rows
-- start at 0: which earlier turns were unpriced is not recorded anywhere.
--
-- aura.guard_conversation_snapshot_write (0047) is left alone: the one UPDATE that moves this
-- column (UpdateConversationAggregates) also sets last_active_at, which the guard already
-- treats as an exported change, so the snapshot version bumps with it.
ALTER TABLE aura.conversations
    ADD COLUMN unpriced_turns integer NOT NULL DEFAULT 0;

COMMENT ON COLUMN aura.conversations.unpriced_turns IS
    'Assistant turns with no honest price, left out of total_cost_usd (migration 0162).';
