-- Mail follow-ups: the conversations a person asked Aura to follow, and the kind of the task that
-- reads them (docs/superpowers/specs/2026-12-21-mail-follow-ups-design.md).
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0189 was the head.
ALTER TABLE aura.scheduler_tasks DROP CONSTRAINT scheduler_tasks_kind_check;
ALTER TABLE aura.scheduler_tasks ADD CONSTRAINT scheduler_tasks_kind_check
    CHECK (kind IN ('reminder', 'agent_job', 'backup_postgres',
        'skill_ttl_sweep', 'identity_purge', 'sandbox_reap', 'share_expiry_sweep',
        'retention_sweep', 'memory_embed_backfill', 'observability_check',
        'memory_mention_link', 'backup_objects', 'message',
        'memory_tidy', 'mail_alert', 'mail_follow'));

-- One sweep per identity, however many conversations it follows.
CREATE UNIQUE INDEX scheduler_tasks_one_mail_follow
    ON aura.scheduler_tasks (identity_id)
    WHERE kind = 'mail_follow' AND status IN ('active', 'paused');

-- One row per followed conversation, keyed on Gofer's account and thread id. anchor_id is the reply
-- target, line_at the instant a message must be newer than to count, changed_at when the state last
-- changed. counterpart and subject are the sender's text.
CREATE TABLE aura.mail_follows (
    id                     bigserial   PRIMARY KEY,
    identity_id            uuid        NOT NULL REFERENCES aura.identities (id) ON DELETE CASCADE,
    account                text        NOT NULL,
    thread_id              text        NOT NULL,
    anchor_id              text        NOT NULL,
    counterpart            text        NOT NULL,
    subject                text        NOT NULL,
    anchor_at              timestamptz NOT NULL,
    line_at                timestamptz NOT NULL,
    deadline               timestamptz NOT NULL,
    changed_at             timestamptz NOT NULL DEFAULT now(),
    created_at             timestamptz NOT NULL DEFAULT now(),
    origin_conversation_id uuid,
    state                  text        NOT NULL DEFAULT 'open'
        CHECK (state IN ('open', 'answered', 'expired', 'dropped')),
    last_failure_notice    timestamptz,
    UNIQUE (identity_id, account, thread_id)
);
GRANT SELECT, INSERT, UPDATE, DELETE ON aura.mail_follows TO aura_app;
GRANT ALL ON aura.mail_follows TO aura_migrate;
GRANT USAGE, SELECT ON SEQUENCE aura.mail_follows_id_seq TO aura_app;
GRANT ALL ON SEQUENCE aura.mail_follows_id_seq TO aura_migrate;
ALTER TABLE aura.mail_follows ENABLE ROW LEVEL SECURITY;
CREATE POLICY mail_follows_owner_isolation ON aura.mail_follows
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY mail_follows_require_identity ON aura.mail_follows
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');
