ALTER TABLE aura.pending_notifications DROP COLUMN buttons;

UPDATE aura.mail_alert_ledger SET verdict = 'baseline_cap' WHERE verdict = 'baseline_cap_alerted';
ALTER TABLE aura.mail_alert_ledger DROP CONSTRAINT mail_alert_ledger_verdict_check;
ALTER TABLE aura.mail_alert_ledger ADD CONSTRAINT mail_alert_ledger_verdict_check CHECK (verdict IN
    ('seen', 'skipped_list', 'quiet', 'alerted', 'unjudged', 'dropped', 'baseline_cap'));
ALTER TABLE aura.mail_alert_ledger DROP COLUMN ref;
