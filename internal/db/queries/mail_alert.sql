-- name: SeenMailAlertRows :many
-- The settled rows among the given message ids; the caller keeps those of the right account. An
-- unjudged mail is not settled: the next tick asks again.
SELECT account, message_id
FROM aura.mail_alert_ledger
WHERE identity_id = @identity_id AND message_id = ANY(@message_ids::text[]) AND verdict <> 'unjudged';

-- name: RecordMailAlertRow :one
-- A settled verdict is never rewritten, so marking the inbox seen again leaves an alerted mail
-- alerted. Only an unjudged row takes the new verdict. The row's ref comes back only when this
-- write landed: no row means another tick settled the mail first.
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
WHERE aura.mail_alert_ledger.verdict = 'unjudged'
RETURNING ref;

-- name: PruneMailAlertLedger :execrows
DELETE FROM aura.mail_alert_ledger WHERE identity_id = @identity_id AND received_at < @before;

-- name: GetMailAlertSettings :one
SELECT * FROM aura.mail_alert_settings WHERE identity_id = $1;

-- name: ListAlertedMail :many
-- The mail that reached the person in [@from_time, @to_time): alerted by the model, or by the
-- baseline when the day's model calls ran out or the route refused the question. Quiet and seen
-- rows never did.
SELECT ref, from_address, subject, feedback, judged_at
FROM aura.mail_alert_ledger
WHERE identity_id = @identity_id
  AND verdict IN ('alerted', 'baseline_cap_alerted', 'baseline_rejected_alerted')
  AND judged_at >= @from_time AND judged_at < @to_time
ORDER BY judged_at, ref;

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

-- name: SetMailAlertSentence :exec
-- The person's own criterion, creating their settings row with its defaults if they never chose.
INSERT INTO aura.mail_alert_settings (identity_id, sentence)
VALUES (@identity_id, @sentence)
ON CONFLICT (identity_id) DO UPDATE SET sentence = EXCLUDED.sentence, updated_at = now();

-- name: SetMailAlertMemory :exec
-- Whether the memory arm reads the person's memory about a sender, creating their settings row with
-- its defaults if they never chose.
INSERT INTO aura.mail_alert_settings (identity_id, memory)
VALUES (@identity_id, @memory)
ON CONFLICT (identity_id) DO UPDATE SET memory = EXCLUDED.memory, updated_at = now();

-- name: SetMailAlertDocuments :exec
-- Whether the document arm searches the person's library for a subject, creating their settings row
-- with its defaults if they never chose.
INSERT INTO aura.mail_alert_settings (identity_id, documents)
VALUES (@identity_id, @documents)
ON CONFLICT (identity_id) DO UPDATE SET documents = EXCLUDED.documents, updated_at = now();

-- name: MailAlertPool :many
-- The rows whose text was read, received since @since, with what marks them: the example pool.
SELECT account, message_id, received_at, verdict, from_address, subject, lead, tagged, feedback
FROM aura.mail_alert_ledger
WHERE identity_id = @identity_id AND received_at >= @since
  AND (from_address IS NOT NULL OR subject IS NOT NULL OR lead IS NOT NULL);

-- name: TakeMailAlertModelCall :one
-- One decision call of the day that began at @day, taken before the call is made: no row when the
-- counted day already holds @cap. ON CONFLICT DO UPDATE locks the person's row and re-checks the
-- WHERE on its latest version, so two ticks racing never take more than @cap between them
-- (https://www.postgresql.org/docs/current/sql-insert.html#SQL-ON-CONFLICT). A new day starts only
-- at a midnight at least 23 hours, the shortest day a clock change makes, after the counted one: a
-- zone moved west mid-day would otherwise start a second day's calls hours after the first, and an
-- earlier day, from a tick that began before midnight or in a zone moved east, counts on the
-- counted day rather than going back.
INSERT INTO aura.mail_alert_settings AS s (identity_id, model_calls, model_calls_since)
VALUES (@identity_id, 1, @day)
ON CONFLICT (identity_id) DO UPDATE SET
    model_calls = CASE WHEN @day < s.model_calls_since + interval '23 hours' THEN s.model_calls + 1 ELSE 1 END,
    model_calls_since = CASE WHEN @day < s.model_calls_since + interval '23 hours' THEN s.model_calls_since ELSE @day END
WHERE s.model_calls_since IS NULL OR @day >= s.model_calls_since + interval '23 hours' OR s.model_calls < @cap::integer
RETURNING model_calls;

-- name: UntagMailAlertRows :exec
UPDATE aura.mail_alert_ledger SET tagged = false WHERE identity_id = @identity_id AND tagged;

-- name: TagMailAlertRow :exec
UPDATE aura.mail_alert_ledger SET tagged = true
WHERE identity_id = @identity_id AND account = @account AND message_id = @message_id;

-- name: StampMailAlertTags :exec
-- The day's tag pass ran, creating the person's settings row with its defaults if they never chose.
INSERT INTO aura.mail_alert_settings (identity_id, tags_read_at)
VALUES (@identity_id, now())
ON CONFLICT (identity_id) DO UPDATE SET tags_read_at = now();

-- name: DropMailAlertUnjudged :execrows
-- A mail no tick could judge while it was in the two days is settled as dropped.
UPDATE aura.mail_alert_ledger SET verdict = 'dropped', judged_at = now()
WHERE identity_id = @identity_id AND verdict = 'unjudged' AND received_at < @before;

-- name: AnswerMailAlert :execrows
-- The person's answer on one of their alerts; the last press wins. No row means the ref is not an
-- alert of theirs: RLS and the identity both keep another person's row out of reach.
UPDATE aura.mail_alert_ledger SET feedback = @feedback
WHERE identity_id = @identity_id AND ref = @ref
  AND verdict IN ('alerted', 'baseline_cap_alerted', 'baseline_rejected_alerted');

-- name: MailAlertScored :many
-- The rows the threshold is tuned on: mail the model gave a probability, received since @since.
-- Which of them carry a mark is the pool's rule, read in Go (rowMark).
SELECT probability::double precision AS probability, verdict, tagged, feedback
FROM aura.mail_alert_ledger
WHERE identity_id = @identity_id AND received_at >= @since AND probability IS NOT NULL;

-- name: SetMailAlertThreshold :exec
-- The threshold the person's marks tuned, creating their settings row with its defaults if they
-- never chose.
INSERT INTO aura.mail_alert_settings (identity_id, threshold)
VALUES (@identity_id, @threshold)
ON CONFLICT (identity_id) DO UPDATE SET threshold = EXCLUDED.threshold, updated_at = now();

-- name: MarkMailAlertFailing :exec
-- The mail, the context or the model failed this tick: the stretch of failures starts now, under
-- @cause, unless one is already running, which keeps its start and its cause. It creates the
-- person's settings row with its defaults if they never chose.
INSERT INTO aura.mail_alert_settings AS s (identity_id, failing_since, failing_cause)
VALUES (@identity_id, @now, @cause::text)
ON CONFLICT (identity_id) DO UPDATE SET
    failing_cause = CASE WHEN s.failing_since IS NULL THEN EXCLUDED.failing_cause ELSE s.failing_cause END,
    failing_since = COALESCE(s.failing_since, EXCLUDED.failing_since);

-- name: ClaimMailAlertFailingAlarm :one
-- The one alarm of a stretch of failures that began at or before @due. The UPDATE re-checks its WHERE
-- on the row's latest version, so two ticks racing claim it once between them: no row means it was
-- already told, or the stretch is younger than the hour.
UPDATE aura.mail_alert_settings SET failing_alarmed = true
WHERE identity_id = @identity_id AND failing_since IS NOT NULL AND failing_since <= @due AND NOT failing_alarmed
RETURNING failing_since, failing_cause;

-- name: ClearMailAlertFailing :exec
-- A tick showed the cause the stretch began with working again: the stretch is over, and a later one
-- may alarm again. A stretch begun under another cause runs on.
UPDATE aura.mail_alert_settings SET failing_since = NULL, failing_cause = NULL, failing_alarmed = false
WHERE identity_id = @identity_id AND (failing_since IS NOT NULL OR failing_alarmed)
  AND (failing_cause IS NULL OR failing_cause = ANY(@causes::text[]));

-- name: LockMailAlertAccountFailures :one
-- The accounts that cannot be read, with since when, and those already named in an alarm; the row
-- is locked, so two ticks take turns.
SELECT account_failing, alarmed_accounts FROM aura.mail_alert_settings WHERE identity_id = @identity_id FOR UPDATE;

-- name: SetMailAlertAccountFailures :exec
-- Creating the person's settings row with its defaults if they never chose.
INSERT INTO aura.mail_alert_settings (identity_id, account_failing, alarmed_accounts)
VALUES (@identity_id, @account_failing::jsonb, @alarmed_accounts::text[])
ON CONFLICT (identity_id) DO UPDATE SET
    account_failing = EXCLUDED.account_failing, alarmed_accounts = EXCLUDED.alarmed_accounts;

-- name: StampMailAlertTagsAt :exec
-- The day's tag pass failed: it is due again at @at, not at the next tick. Creates the person's
-- settings row with its defaults if they never chose.
INSERT INTO aura.mail_alert_settings (identity_id, tags_read_at)
VALUES (@identity_id, @at)
ON CONFLICT (identity_id) DO UPDATE SET tags_read_at = EXCLUDED.tags_read_at;
