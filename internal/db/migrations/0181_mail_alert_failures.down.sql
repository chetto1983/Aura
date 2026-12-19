-- ref stays NOT NULL: Postgres refuses DROP NOT NULL on an identity column, and the up's SET NOT NULL
-- changed nothing in the catalogue.
ALTER TABLE aura.mail_alert_settings
    DROP COLUMN alarmed_accounts,
    DROP COLUMN account_failing,
    DROP COLUMN failing_alarmed,
    DROP COLUMN failing_since;
