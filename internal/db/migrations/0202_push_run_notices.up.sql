-- A second kind of notice (docs/superpowers/plans/2026-12-27-push-notifications-2.md): 'run' is a
-- scheduled run whose result was written in its person's conversation, and its ref the run's id. As
-- with a pause there is no foreign key: a notice whose run is gone is dropped when it comes due.
ALTER TABLE aura.push_notices
    DROP CONSTRAINT push_notices_kind_check,
    ADD CONSTRAINT push_notices_kind_check CHECK (kind IN ('waiting', 'run'));
