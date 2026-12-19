UPDATE aura.mail_alert_ledger SET verdict = 'baseline_cap' WHERE verdict = 'baseline_rejected';
UPDATE aura.mail_alert_ledger SET verdict = 'baseline_cap_alerted' WHERE verdict = 'baseline_rejected_alerted';
ALTER TABLE aura.mail_alert_ledger DROP CONSTRAINT mail_alert_ledger_verdict_check;
ALTER TABLE aura.mail_alert_ledger ADD CONSTRAINT mail_alert_ledger_verdict_check CHECK (verdict IN
    ('seen', 'skipped_list', 'quiet', 'alerted', 'unjudged', 'dropped', 'baseline_cap',
     'baseline_cap_alerted'));
ALTER TABLE aura.mail_alert_settings DROP COLUMN failing_cause;
