-- Reverse 0171: the column comes back as 0051 made it, NULL on every row (never reminded).
ALTER TABLE aura.scheduler_tasks ADD COLUMN approval_reminded_at timestamptz;
