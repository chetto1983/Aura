-- What the important-mail alerts remember of their failures, so a restart in the middle of an
-- outage neither forgets it nor says it twice. failing_since is when Gofer or the decision model
-- first failed without a good tick since (NULL when none); failing_alarmed is whether the one alarm
-- of that stretch was told. account_failing keeps, per Gofer account that cannot be read, since
-- when ({"<account id>": "<RFC 3339>"}); alarmed_accounts are those already named in an alarm, so
-- each is named once until it reads again. ref is a generated identity, which Postgres already
-- keeps non-null: the SET NOT NULL changes nothing in the catalogue, it is there so sqlc types
-- `ref` as int64. Slot measured with `ls internal/db/migrations/ | tail -1`: 0180 was the head.
ALTER TABLE aura.mail_alert_settings
    ADD COLUMN failing_since timestamptz,
    ADD COLUMN failing_alarmed boolean NOT NULL DEFAULT false,
    ADD COLUMN account_failing jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(account_failing) = 'object'),
    ADD COLUMN alarmed_accounts text[] NOT NULL DEFAULT '{}';
ALTER TABLE aura.mail_alert_ledger ALTER COLUMN ref SET NOT NULL;
