-- What Aura would start from today, on the empty chat, and the kind of the task that looks for it
-- (docs/superpowers/specs/2026-12-27-proposals-design.md).
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0198 was the head.
ALTER TABLE aura.scheduler_tasks DROP CONSTRAINT scheduler_tasks_kind_check;
ALTER TABLE aura.scheduler_tasks ADD CONSTRAINT scheduler_tasks_kind_check
    CHECK (kind IN ('reminder', 'agent_job', 'backup_postgres',
        'skill_ttl_sweep', 'identity_purge', 'sandbox_reap', 'share_expiry_sweep',
        'retention_sweep', 'memory_embed_backfill', 'observability_check',
        'memory_mention_link', 'backup_objects', 'message',
        'memory_tidy', 'mail_alert', 'mail_follow', 'proposals'));

-- Two first openings at once leave one task.
CREATE UNIQUE INDEX scheduler_tasks_one_proposals
    ON aura.scheduler_tasks (identity_id)
    WHERE kind = 'proposals' AND status IN ('active', 'paused');

-- One row per person, written by the first opening of the page. seen_at is the last opening and
-- looked_at the end of the last look that left its proposals: the two say whether the next look is
-- made. gone is the titles last started or set aside, which a look must not offer again.
CREATE TABLE aura.proposals (
    identity_id uuid        PRIMARY KEY REFERENCES aura.identities (id) ON DELETE CASCADE,
    looked_at   timestamptz,
    seen_at     timestamptz NOT NULL,
    items       jsonb       NOT NULL DEFAULT '[]',
    gone        jsonb       NOT NULL DEFAULT '[]'
);
GRANT SELECT, INSERT, UPDATE, DELETE ON aura.proposals TO aura_app;
GRANT ALL ON aura.proposals TO aura_migrate;
ALTER TABLE aura.proposals ENABLE ROW LEVEL SECURITY;
CREATE POLICY proposals_owner_isolation ON aura.proposals
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY proposals_require_identity ON aura.proposals
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');
