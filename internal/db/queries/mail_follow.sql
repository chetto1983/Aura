-- name: LockMailFollows :exec
-- Holds one identity's follows until the transaction ends, so the open-row cap is counted and
-- filled by one writer at a time.
SELECT pg_advisory_xact_lock(hashtextextended('aura.mail_follows:' || sqlc.arg(identity_id)::text, 0));

-- name: CountOtherOpenMailFollows :one
-- The open follow-ups other than this conversation's, which an upsert does not add to.
SELECT count(*) FROM aura.mail_follows
WHERE identity_id = @identity_id AND state = 'open'
  AND NOT (account = @account AND thread_id = @thread_id);

-- name: UpsertMailFollow :one
-- Following a conversation again reopens it with the new anchor and deadline. line_at never moves
-- back, so a reply already told is not told twice. The row takes over the day its account's outage
-- was last told, whichever row that was told on, but not the outage's start: a closed row's is stale.
INSERT INTO aura.mail_follows (
    identity_id, account, thread_id, anchor_id, counterpart, subject, anchor_at, line_at, deadline,
    origin_conversation_id, last_failure_notice
) VALUES (
    @identity_id, @account, @thread_id, @anchor_id, @counterpart, @subject, @anchor_at, @line_at,
    @deadline, sqlc.narg(origin_conversation_id),
    (SELECT max(m.last_failure_notice) FROM aura.mail_follows m
     WHERE m.identity_id = @identity_id AND m.account = @account)
)
ON CONFLICT (identity_id, account, thread_id) DO UPDATE SET
    anchor_id = EXCLUDED.anchor_id, counterpart = EXCLUDED.counterpart, subject = EXCLUDED.subject,
    anchor_at = EXCLUDED.anchor_at, line_at = GREATEST(aura.mail_follows.line_at, EXCLUDED.line_at),
    deadline = EXCLUDED.deadline, state = 'open', changed_at = now(),
    origin_conversation_id = COALESCE(EXCLUDED.origin_conversation_id, aura.mail_follows.origin_conversation_id),
    failing_since = NULL, lists_failed = false, last_failure_notice = EXCLUDED.last_failure_notice
RETURNING *;

-- name: ListMailFollows :many
-- The open follow-ups by deadline, then those closed after closed_since, the latest first.
SELECT * FROM aura.mail_follows
WHERE identity_id = @identity_id AND (state = 'open' OR changed_at > @closed_since)
ORDER BY (state <> 'open'), CASE WHEN state = 'open' THEN deadline END, changed_at DESC, id;

-- name: TransitionMailFollow :execrows
-- A compare-and-swap on the state. A NULL deadline or line_at leaves the column as it is.
UPDATE aura.mail_follows SET
    state = @to_state, changed_at = now(),
    deadline = COALESCE(sqlc.narg(deadline), deadline),
    line_at = GREATEST(line_at, sqlc.narg(line_at))
WHERE identity_id = @identity_id AND id = @id AND state = @from_state;

-- name: CloseMailFollow :execrows
-- Closes an open follow-up only on the deadline the sweep judged: one moved meanwhile waits for it.
UPDATE aura.mail_follows SET state = @to_state, changed_at = now()
WHERE identity_id = @identity_id AND id = @id AND state = 'open' AND deadline = @deadline;

-- name: ReleaseMailFollowThread :exec
-- Deletes the closed row of the thread an open follow-up is about to move to: nobody watches it, and
-- the unique key would leave the conversation to it.
DELETE FROM aura.mail_follows c USING aura.mail_follows f
WHERE f.identity_id = @identity_id AND f.id = @id
  AND c.identity_id = f.identity_id AND c.account = f.account AND c.thread_id = @to_thread::text
  AND c.state IN ('answered', 'dropped');

-- name: MoveMailFollowThread :execrows
-- A compare-and-swap on the thread: the mail server gave the followed conversation another id.
UPDATE aura.mail_follows SET thread_id = @to_thread
WHERE identity_id = @identity_id AND id = @id AND state = 'open' AND thread_id = @from_thread;

-- name: PostponeMailFollow :execrows
-- Gives an open follow-up a new deadline, only in place of the one the sweep judged.
UPDATE aura.mail_follows SET deadline = @next_deadline
WHERE identity_id = @identity_id AND id = @id AND state = 'open' AND deadline = @deadline;

-- name: PruneMailFollows :exec
-- The follow-ups closed long ago.
DELETE FROM aura.mail_follows
WHERE identity_id = @identity_id AND state <> 'open' AND changed_at <= @closed_before;

-- name: MarkMailFollowsFailing :exec
-- An account that could not be read: an outage already on keeps its start.
UPDATE aura.mail_follows SET failing_since = COALESCE(failing_since, @now::timestamptz)
WHERE identity_id = @identity_id AND account = @account AND state = 'open';

-- name: ClearMailFollowsFailing :exec
-- A good read ends the outage. last_failure_notice stays: it is told once a day.
UPDATE aura.mail_follows SET failing_since = NULL, lists_failed = false
WHERE identity_id = @identity_id AND account = @account AND failing_since IS NOT NULL;

-- name: ClaimMailFollowOutageNotice :execrows
-- Claims the account's outage sentence. A second tick re-checks the row it waited for and claims
-- nothing.
UPDATE aura.mail_follows SET last_failure_notice = @now::timestamptz
WHERE identity_id = @identity_id AND account = @account AND state = 'open'
  AND (last_failure_notice IS NULL OR last_failure_notice <= @due_before::timestamptz);

-- name: MarkMailFollowListsFailing :exec
-- The accounts could not be listed: every open follow-up's account fails, an outage already on keeps
-- its start.
UPDATE aura.mail_follows SET failing_since = COALESCE(failing_since, @now::timestamptz), lists_failed = true
WHERE identity_id = @identity_id AND state = 'open';

-- name: ClaimMailFollowListsNotice :execrows
-- Claims the one sentence about the whole mail once an account has failed since failing_before and
-- was not told of since due_before. It takes the day of every account, so none is told again today.
UPDATE aura.mail_follows f SET last_failure_notice = @now::timestamptz
WHERE f.identity_id = @identity_id AND f.state = 'open' AND EXISTS (
    SELECT 1 FROM aura.mail_follows a
    WHERE a.identity_id = @identity_id
    GROUP BY a.account
    HAVING min(a.failing_since) FILTER (WHERE a.state = 'open') <= @failing_before::timestamptz
       AND COALESCE(max(a.last_failure_notice), '-infinity') <= @due_before::timestamptz);

-- name: MoveMailFollowLine :exec
-- Brings the line of a swept row forward when it fell behind, so a read stays a few days long.
-- changed_at is about the state and stays.
UPDATE aura.mail_follows SET line_at = @line_at
WHERE identity_id = @identity_id AND id = @id AND state IN ('open', 'expired', 'undelivered') AND line_at < @behind::timestamptz;
