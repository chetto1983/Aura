-- Source: defect 1 of the 2026-11-29 lab VM run of docs/superpowers/verification/2026-11-29-unified-approval-phase1-gateway.md
-- (ruling VM-D1). Lands at 0163, the slot after `ls internal/db/migrations/ | tail -1` (0162) at landing time.
--
-- A call that comes after a parked one in a batch that runs in order is answered "not run" and
-- never dispatched (ruling T3-I1). That answer is an ordinary tool turn with no ledger row, so
-- after a reload nothing but its text said it never ran, and the cockpit showed it Completed.
-- held marks the tool turn the runner writes for such an answer, so a reader asks the column
-- instead of the text. The constant default makes the ADD COLUMN metadata-only: every existing
-- turn reads false, which is right, since the turns that predate it were all written as results.
ALTER TABLE aura.conversation_turns
    ADD COLUMN held boolean NOT NULL DEFAULT false;

COMMENT ON COLUMN aura.conversation_turns.held IS
    'The tool turn answers a call that was held behind a parked one and never ran (migration 0163).';
