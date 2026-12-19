-- A mail the decision route refused (400, 413, 422), or answered with nothing to act on, is settled
-- by the baseline at once, as baseline_rejected or baseline_rejected_alerted: the same request gets
-- the same refusal, so asking again every tick buys nothing (Ruling 13). failing_cause is what the
-- stretch of failures began with, 'mail', 'model' or 'context', NULL when none runs: the alarm names
-- the cause the stretch started under, with its start. Slot measured with
-- `ls internal/db/migrations/ | tail -1`: 0181 was the head.
ALTER TABLE aura.mail_alert_ledger DROP CONSTRAINT mail_alert_ledger_verdict_check;
ALTER TABLE aura.mail_alert_ledger ADD CONSTRAINT mail_alert_ledger_verdict_check CHECK (verdict IN
    ('seen', 'skipped_list', 'quiet', 'alerted', 'unjudged', 'dropped', 'baseline_cap',
     'baseline_cap_alerted', 'baseline_rejected', 'baseline_rejected_alerted'));
ALTER TABLE aura.mail_alert_settings
    ADD COLUMN failing_cause text CHECK (failing_cause IN ('mail', 'model', 'context'));
