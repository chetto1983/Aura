-- Bring the alerts' two tables back empty, as 0175 to 0182 left them, with the kind and its
-- one-live-task index. The tasks, their runs and notices and every row of the tables are not
-- restored: they need the backup made before the update (docs/BACKUP-RESTORE.md).
ALTER TABLE aura.scheduler_tasks DROP CONSTRAINT scheduler_tasks_kind_check;
ALTER TABLE aura.scheduler_tasks ADD CONSTRAINT scheduler_tasks_kind_check
    CHECK (kind IN ('reminder', 'agent_job', 'backup_postgres',
        'skill_ttl_sweep', 'identity_purge', 'sandbox_reap', 'share_expiry_sweep',
        'retention_sweep', 'memory_embed_backfill', 'observability_check',
        'memory_mention_link', 'backup_objects', 'message',
        'memory_tidy', 'mail_alert', 'mail_follow', 'proposals'));

CREATE UNIQUE INDEX scheduler_tasks_one_mail_alert
    ON aura.scheduler_tasks (identity_id)
    WHERE kind = 'mail_alert' AND status IN ('active', 'paused');

CREATE TABLE aura.mail_alert_ledger (
    identity_id  uuid             NOT NULL REFERENCES aura.identities (id) ON DELETE CASCADE,
    account      text             NOT NULL,
    message_id   text             NOT NULL,
    received_at  timestamptz      NOT NULL,
    verdict      text             NOT NULL CHECK (verdict IN
        ('seen', 'skipped_list', 'quiet', 'alerted', 'unjudged', 'dropped', 'baseline_cap',
         'baseline_cap_alerted', 'baseline_rejected', 'baseline_rejected_alerted')),
    probability  double precision CHECK (probability BETWEEN 0 AND 1),
    threshold    double precision,
    reason       text             NOT NULL DEFAULT '',
    from_address text,
    subject      text,
    lead         text             CHECK (char_length(lead) <= 600),
    tagged       boolean          NOT NULL DEFAULT false,
    feedback     text             CHECK (feedback IN ('useful', 'not_useful')),
    judged_at    timestamptz      NOT NULL DEFAULT now(),
    ref          bigint           GENERATED ALWAYS AS IDENTITY,
    PRIMARY KEY (identity_id, account, message_id),
    CONSTRAINT mail_alert_ledger_ref_key UNIQUE (ref)
);
CREATE INDEX mail_alert_ledger_received ON aura.mail_alert_ledger (identity_id, received_at);

CREATE TABLE aura.mail_alert_settings (
    identity_id       uuid             PRIMARY KEY REFERENCES aura.identities (id) ON DELETE CASCADE,
    sentence          text             NOT NULL DEFAULT '' CHECK (char_length(sentence) <= 300),
    memory            boolean          NOT NULL DEFAULT false,
    documents         boolean          NOT NULL DEFAULT false,
    threshold         double precision NOT NULL DEFAULT 0.5 CHECK (threshold BETWEEN 0 AND 1),
    updated_at        timestamptz      NOT NULL DEFAULT now(),
    known_accounts    text[]           NOT NULL DEFAULT '{}',
    tags_read_at      timestamptz,
    model_calls       integer          NOT NULL DEFAULT 0 CHECK (model_calls >= 0),
    model_calls_since timestamptz,
    failing_since     timestamptz,
    failing_alarmed   boolean          NOT NULL DEFAULT false,
    account_failing   jsonb            NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(account_failing) = 'object'),
    alarmed_accounts  text[]           NOT NULL DEFAULT '{}',
    failing_cause     text             CHECK (failing_cause IN ('mail', 'model', 'context'))
);

GRANT SELECT, INSERT, UPDATE, DELETE ON aura.mail_alert_ledger, aura.mail_alert_settings TO aura_app;
GRANT ALL ON aura.mail_alert_ledger, aura.mail_alert_settings TO aura_migrate;

ALTER TABLE aura.mail_alert_ledger ENABLE ROW LEVEL SECURITY;
ALTER TABLE aura.mail_alert_settings ENABLE ROW LEVEL SECURITY;

CREATE POLICY mail_alert_ledger_owner_isolation ON aura.mail_alert_ledger
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY mail_alert_ledger_require_identity ON aura.mail_alert_ledger
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');

CREATE POLICY mail_alert_settings_owner_isolation ON aura.mail_alert_settings
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY mail_alert_settings_require_identity ON aura.mail_alert_settings
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');
