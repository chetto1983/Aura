-- Important-mail alerts: one scheduler task per identity, the ledger of every mail it read, and the
-- person's settings (docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md).
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0174 was the head.
ALTER TABLE aura.scheduler_tasks DROP CONSTRAINT scheduler_tasks_kind_check;
ALTER TABLE aura.scheduler_tasks ADD CONSTRAINT scheduler_tasks_kind_check
    CHECK (kind IN ('reminder', 'agent_job', 'backup_postgres',
        'skill_ttl_sweep', 'identity_purge', 'sandbox_reap', 'share_expiry_sweep',
        'retention_sweep', 'memory_embed_backfill', 'observability_check',
        'memory_mention_link', 'backup_objects', 'pim_watch', 'pim_digest', 'message',
        'memory_tidy', 'mail_alert'));

-- Two clicks on the switch, or two tabs, leave one watch. A switched-off one is paused and keeps
-- its slot, with its conversation and its runs.
CREATE UNIQUE INDEX scheduler_tasks_one_mail_alert
    ON aura.scheduler_tasks (identity_id)
    WHERE kind = 'mail_alert' AND status IN ('active', 'paused');

-- Every mail a tick read, keyed on Gofer's account and message id, so no mail is alerted twice.
-- probability and threshold are NULL when no model was asked. from_address, subject and lead are
-- the text the decision model reads, kept as the person's example pool, and NULL for a mail whose
-- text was never read.
CREATE TABLE aura.mail_alert_ledger (
    identity_id  uuid             NOT NULL REFERENCES aura.identities (id) ON DELETE CASCADE,
    account      text             NOT NULL,
    message_id   text             NOT NULL,
    received_at  timestamptz      NOT NULL,
    verdict      text             NOT NULL CHECK (verdict IN
        ('seen', 'skipped_list', 'quiet', 'alerted', 'unjudged', 'dropped', 'baseline_cap')),
    probability  double precision CHECK (probability BETWEEN 0 AND 1),
    threshold    double precision,
    reason       text             NOT NULL DEFAULT '',
    from_address text,
    subject      text,
    lead         text             CHECK (char_length(lead) <= 600),
    tagged       boolean          NOT NULL DEFAULT false,
    feedback     text             CHECK (feedback IN ('useful', 'not_useful')),
    judged_at    timestamptz      NOT NULL DEFAULT now(),
    PRIMARY KEY (identity_id, account, message_id)
);
CREATE INDEX mail_alert_ledger_received ON aura.mail_alert_ledger (identity_id, received_at);
GRANT SELECT, INSERT, UPDATE, DELETE ON aura.mail_alert_ledger TO aura_app;
GRANT ALL ON aura.mail_alert_ledger TO aura_migrate;
ALTER TABLE aura.mail_alert_ledger ENABLE ROW LEVEL SECURITY;
CREATE POLICY mail_alert_ledger_owner_isolation ON aura.mail_alert_ledger
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY mail_alert_ledger_require_identity ON aura.mail_alert_ledger
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');

-- The person's own criterion, the context arms they let the model read, and the threshold their
-- answers tune. A person with no row has the defaults.
CREATE TABLE aura.mail_alert_settings (
    identity_id uuid             PRIMARY KEY REFERENCES aura.identities (id) ON DELETE CASCADE,
    sentence    text             NOT NULL DEFAULT '' CHECK (char_length(sentence) <= 300),
    memory      boolean          NOT NULL DEFAULT false,
    documents   boolean          NOT NULL DEFAULT false,
    threshold   double precision NOT NULL DEFAULT 0.5 CHECK (threshold BETWEEN 0 AND 1),
    updated_at  timestamptz      NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT, UPDATE, DELETE ON aura.mail_alert_settings TO aura_app;
GRANT ALL ON aura.mail_alert_settings TO aura_migrate;
ALTER TABLE aura.mail_alert_settings ENABLE ROW LEVEL SECURITY;
CREATE POLICY mail_alert_settings_owner_isolation ON aura.mail_alert_settings
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY mail_alert_settings_require_identity ON aura.mail_alert_settings
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');
