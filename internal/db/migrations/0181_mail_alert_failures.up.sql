-- What the important-mail alerts remember of their failures, so a restart in the middle of an
-- outage neither forgets it nor says it twice. failing_since is when the mail or the decision model
-- first failed without a good tick since (NULL when none); failing_alarmed is whether the one alarm
-- of that stretch was told; alarmed_accounts are the Gofer accounts already named as needing
-- re-authorization, so each is named once until it is read again. ref was a generated identity,
-- which Postgres already keeps non-null; the column now says so, as sqlc reads it. Slot measured
-- with `ls internal/db/migrations/ | tail -1`: 0180 was the head.
ALTER TABLE aura.mail_alert_settings
    ADD COLUMN failing_since timestamptz,
    ADD COLUMN failing_alarmed boolean NOT NULL DEFAULT false,
    ADD COLUMN alarmed_accounts text[] NOT NULL DEFAULT '{}';
ALTER TABLE aura.mail_alert_ledger ALTER COLUMN ref SET NOT NULL;
