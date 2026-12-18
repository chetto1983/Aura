-- The person's answer on an important-mail alert, "Utile" or "Non utile", pressed on Telegram.
-- ref is the short id a button carries: Telegram caps a button's data at 64 bytes, which an
-- account and a Gofer message id do not fit. baseline_cap_alerted is a mail the baseline alerted
-- past the day's decision calls, so a capped mail it did not alert can be an example of "no".
-- buttons keeps the answer buttons beside a notice that waits for quiet hours to end or for a
-- retry, so it is delivered with them. Slot measured with `ls internal/db/migrations/ | tail -1`:
-- 0178 was the head.
ALTER TABLE aura.mail_alert_ledger ADD COLUMN ref bigint GENERATED ALWAYS AS IDENTITY;
ALTER TABLE aura.mail_alert_ledger ADD CONSTRAINT mail_alert_ledger_ref_key UNIQUE (ref);
ALTER TABLE aura.mail_alert_ledger DROP CONSTRAINT mail_alert_ledger_verdict_check;
ALTER TABLE aura.mail_alert_ledger ADD CONSTRAINT mail_alert_ledger_verdict_check CHECK (verdict IN
    ('seen', 'skipped_list', 'quiet', 'alerted', 'unjudged', 'dropped', 'baseline_cap',
     'baseline_cap_alerted'));

ALTER TABLE aura.pending_notifications
    ADD COLUMN buttons jsonb CHECK (buttons IS NULL OR jsonb_typeof(buttons) = 'array');
