-- name: SeenMailAlertRows :many
-- The settled rows among the given message ids; the caller keeps those of the right account. An
-- unjudged mail is not settled: the next tick asks again.
SELECT account, message_id
FROM aura.mail_alert_ledger
WHERE identity_id = @identity_id AND message_id = ANY(@message_ids::text[]) AND verdict <> 'unjudged';

-- name: RecordMailAlertRow :exec
-- A settled verdict is never rewritten, so marking the inbox seen again leaves an alerted mail
-- alerted. Only an unjudged row takes the new verdict.
INSERT INTO aura.mail_alert_ledger (
    identity_id, account, message_id, received_at, verdict, probability, threshold, reason,
    from_address, subject, lead
) VALUES (
    @identity_id, @account, @message_id, @received_at, @verdict, @probability, @threshold, @reason,
    @from_address, @subject, @lead
)
ON CONFLICT (identity_id, account, message_id) DO UPDATE SET
    received_at = EXCLUDED.received_at, verdict = EXCLUDED.verdict,
    probability = EXCLUDED.probability, threshold = EXCLUDED.threshold, reason = EXCLUDED.reason,
    from_address = EXCLUDED.from_address, subject = EXCLUDED.subject, lead = EXCLUDED.lead,
    judged_at = now()
WHERE aura.mail_alert_ledger.verdict = 'unjudged';

-- name: PruneMailAlertLedger :exec
DELETE FROM aura.mail_alert_ledger WHERE identity_id = @identity_id AND received_at < @before;

-- name: GetMailAlertSettings :one
SELECT * FROM aura.mail_alert_settings WHERE identity_id = $1;

-- name: GetMailAlertKnownAccounts :one
SELECT known_accounts FROM aura.mail_alert_settings WHERE identity_id = $1;

-- name: LearnMailAlertAccounts :exec
-- Adds accounts to the known set, creating the person's settings row with its defaults if they
-- never chose any.
INSERT INTO aura.mail_alert_settings (identity_id, known_accounts)
VALUES (@identity_id, @accounts::text[])
ON CONFLICT (identity_id) DO UPDATE SET
    known_accounts = ARRAY(
        SELECT DISTINCT a FROM unnest(aura.mail_alert_settings.known_accounts || EXCLUDED.known_accounts) AS a
        ORDER BY a),
    updated_at = now();
