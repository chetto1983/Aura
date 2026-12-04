-- The agent_job approval reminder sweep is removed with its throttle stamp (prd.md §15,
-- 2026-12-04): an agent_job is created only from its consent card and 0166 cancelled the
-- pending ones, so no task is reminded any more. Dropping a nullable column rewrites no row.
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0170 was the head.
ALTER TABLE aura.scheduler_tasks DROP COLUMN approval_reminded_at;
