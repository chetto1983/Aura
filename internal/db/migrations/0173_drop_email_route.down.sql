-- Reverse 0173: the three CHECKs admit 'email' again. The rows the up moved stay where they went:
-- a rollback cannot tell them from rows set to stdout, '' or cancelled since.
ALTER TABLE aura.scheduler_tasks
    DROP CONSTRAINT scheduler_tasks_notify_route_chk,
    ADD CONSTRAINT scheduler_tasks_notify_route_chk
        CHECK (notify_route IN ('none', 'stdout', 'telegram', 'whatsapp', 'email'));

ALTER TABLE aura.pending_notifications
    DROP CONSTRAINT pending_notifications_notify_route_chk,
    ADD CONSTRAINT pending_notifications_notify_route_chk
        CHECK (notify_route IN ('none', 'stdout', 'telegram', 'whatsapp', 'email'));

ALTER TABLE aura.identity_profiles
    DROP CONSTRAINT identity_profiles_default_notify_check,
    ADD CONSTRAINT identity_profiles_default_notify_check
        CHECK (default_notify IN ('', 'none', 'stdout', 'telegram', 'whatsapp', 'email'));
