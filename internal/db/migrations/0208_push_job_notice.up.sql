-- A third kind of notice (docs/superpowers/specs/2026-12-27-main-chat-and-call-design.md §2): 'job' is
-- a background job whose answer was stored in its chat, and its ref the id of the job's first row in
-- aura.ingestion_jobs. As with the others there is no foreign key: a notice whose job is gone is
-- dropped when it comes due.
ALTER TABLE aura.push_notices
    DROP CONSTRAINT push_notices_kind_check,
    ADD CONSTRAINT push_notices_kind_check CHECK (kind IN ('waiting', 'run', 'job'));
