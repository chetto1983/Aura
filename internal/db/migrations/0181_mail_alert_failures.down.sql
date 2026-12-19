ALTER TABLE aura.mail_alert_ledger ALTER COLUMN ref DROP NOT NULL;
ALTER TABLE aura.mail_alert_settings
    DROP COLUMN alarmed_accounts,
    DROP COLUMN failing_alarmed,
    DROP COLUMN failing_since;
