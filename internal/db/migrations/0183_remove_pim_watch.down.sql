-- Reverse 0183: the watch's seven tables come back empty, as 0150, 0152 and 0153 left them, and the
-- scheduler_tasks.kind CHECK admits pim_watch and pim_digest again, with the two one-live-task
-- indexes. The tasks, their runs and every row of the tables are not restored: rolling back past
-- 0183 loses the identity's rules, labels, corrections and verdicts, so it needs the pre-upgrade
-- backup to keep them (docs/BACKUP-RESTORE.md).
ALTER TABLE aura.scheduler_tasks DROP CONSTRAINT scheduler_tasks_kind_check;
ALTER TABLE aura.scheduler_tasks ADD CONSTRAINT scheduler_tasks_kind_check
    CHECK (kind IN ('reminder', 'agent_job', 'backup_postgres',
        'skill_ttl_sweep', 'identity_purge', 'sandbox_reap', 'share_expiry_sweep',
        'retention_sweep', 'memory_embed_backfill', 'observability_check',
        'memory_mention_link', 'backup_objects', 'pim_watch', 'pim_digest', 'message',
        'memory_tidy', 'mail_alert'));

CREATE UNIQUE INDEX scheduler_tasks_one_pim_watch
    ON aura.scheduler_tasks (identity_id, (payload ->> 'account_id'))
    WHERE kind = 'pim_watch' AND status IN ('active', 'paused');
CREATE UNIQUE INDEX scheduler_tasks_one_pim_digest
    ON aura.scheduler_tasks (identity_id)
    WHERE kind = 'pim_digest' AND status IN ('active', 'paused');

CREATE TABLE aura.pim_watch_settings (
    identity_id               uuid        PRIMARY KEY REFERENCES aura.identities (id) ON DELETE CASCADE,
    digest_hour               smallint    NOT NULL DEFAULT 18 CHECK (digest_hour BETWEEN 0 AND 23),
    daily_alert_cap           integer     NOT NULL DEFAULT 5 CHECK (daily_alert_cap BETWEEN 0 AND 100),
    interval_minutes          integer     NOT NULL DEFAULT 5 CHECK (interval_minutes >= 5),
    last_digest_at            timestamptz,
    verdict_retention_days    integer     NOT NULL DEFAULT 30 CHECK (verdict_retention_days > 0),
    labels_seeded             boolean     NOT NULL DEFAULT false,
    created_at                timestamptz NOT NULL DEFAULT now(),
    updated_at                timestamptz NOT NULL DEFAULT now(),
    label_descriptions_seeded boolean     NOT NULL DEFAULT false
);

CREATE TABLE aura.pim_watch_labels (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    identity_id uuid        NOT NULL REFERENCES aura.identities (id) ON DELETE CASCADE,
    name        text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    tier        text        CHECK (tier IN ('now', 'today', 'later')),
    position    integer     NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT now(),
    description text        NOT NULL DEFAULT '' CHECK (char_length(description) <= 300),
    discard     boolean     NOT NULL DEFAULT false,
    UNIQUE (identity_id, name)
);

CREATE TABLE aura.pim_watch_cursors (
    identity_id      uuid        NOT NULL REFERENCES aura.identities (id) ON DELETE CASCADE,
    account_id       text        NOT NULL,
    resource         text        NOT NULL CHECK (resource IN ('mail', 'calendar')),
    cursor           text        NOT NULL,
    status           text        NOT NULL DEFAULT 'ok' CHECK (status IN ('ok', 'failing', 'unsupported')),
    last_error       text,
    failing_since    timestamptz,
    alarm_kind       text        CHECK (alarm_kind IN ('gap', 'failing')),
    alarm_since      timestamptz,
    alarm_run_id     uuid,
    advanced_at      timestamptz NOT NULL DEFAULT now(),
    alerts_day_start timestamptz,
    alerts_told      integer     NOT NULL DEFAULT 0 CHECK (alerts_told >= 0),
    PRIMARY KEY (identity_id, account_id, resource)
);

CREATE TABLE aura.pim_watch_verdicts (
    identity_id        uuid        NOT NULL REFERENCES aura.identities (id) ON DELETE CASCADE,
    account_id         text        NOT NULL,
    resource           text        NOT NULL CHECK (resource IN ('mail', 'calendar')),
    item_id            text        NOT NULL,
    calendar_id        text        NOT NULL DEFAULT '',
    tier               text        NOT NULL CHECK (tier IN ('now', 'today', 'later')),
    label_id           uuid        REFERENCES aura.pim_watch_labels (id) ON DELETE SET NULL,
    decided_by         text        NOT NULL CHECK (decided_by IN
        ('rule', 'auth_failed', 'people', 'category', 'default', 'calendar', 'person', 'model')),
    decided_at         timestamptz NOT NULL DEFAULT now(),
    auth_failed        boolean     NOT NULL DEFAULT false,
    fingerprint        text        NOT NULL DEFAULT '',
    event_start        timestamptz,
    event_all_day      boolean     NOT NULL DEFAULT false,
    event_self         boolean     NOT NULL DEFAULT false,
    event_change       text        CHECK (event_change IN ('new', 'moved', 'cancelled')),
    alert_run_id       uuid,
    alerted_at         timestamptz,
    notified           boolean     NOT NULL DEFAULT false,
    ladder_tier        text        CHECK (ladder_tier IN ('now', 'today', 'later')),
    ladder_by          text        CHECK (ladder_by IN ('rule', 'auth_failed', 'people', 'category', 'default')),
    centroid_tier      text        CHECK (centroid_tier IN ('now', 'today', 'later')),
    centroid_margin    double precision,
    sender_memory_tier text        CHECK (sender_memory_tier IN ('now', 'today', 'later')),
    written_to         boolean     NOT NULL DEFAULT false,
    provider_important boolean     NOT NULL DEFAULT false,
    bulk               boolean     NOT NULL DEFAULT false,
    model_label_id     uuid        REFERENCES aura.pim_watch_labels (id) ON DELETE SET NULL,
    model_probability  double precision CHECK (model_probability BETWEEN 0 AND 1),
    model_name         text,
    model_tier         text        CHECK (model_tier IN ('now', 'today', 'later')),
    model_discarded    boolean     NOT NULL DEFAULT false,
    model_options      smallint    CHECK (model_options BETWEEN 2 AND 255),
    model_skipped      boolean     NOT NULL DEFAULT false,
    discarded          boolean     NOT NULL DEFAULT false,
    PRIMARY KEY (identity_id, account_id, resource, item_id)
);

CREATE INDEX pim_watch_verdicts_decided ON aura.pim_watch_verdicts (identity_id, decided_at);
CREATE INDEX pim_watch_verdicts_owed ON aura.pim_watch_verdicts (identity_id, account_id)
    WHERE alert_run_id IS NOT NULL AND NOT notified;

CREATE TABLE aura.pim_watch_rules (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    identity_id uuid        NOT NULL REFERENCES aura.identities (id) ON DELETE CASCADE,
    key         text        NOT NULL CHECK (char_length(key) BETWEEN 1 AND 320),
    key_kind    text        NOT NULL CHECK (key_kind IN ('sender', 'domain')),
    tier        text        CHECK (tier IN ('now', 'today', 'later')),
    label_id    uuid        REFERENCES aura.pim_watch_labels (id) ON DELETE SET NULL,
    source      text        NOT NULL CHECK (source IN ('person', 'correction')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (identity_id, key_kind, key)
);

CREATE TABLE aura.pim_watch_corrections (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    identity_id uuid        NOT NULL REFERENCES aura.identities (id) ON DELETE CASCADE,
    account_id  text        NOT NULL,
    sender_key  text        NOT NULL,
    tier        text        CHECK (tier IN ('now', 'today', 'later')),
    label_id    uuid        REFERENCES aura.pim_watch_labels (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX pim_watch_corrections_sender ON aura.pim_watch_corrections (identity_id, sender_key, created_at);

CREATE TABLE aura.pim_watch_accounts (
    identity_id      uuid        NOT NULL REFERENCES aura.identities (id) ON DELETE CASCADE,
    account_id       text        NOT NULL,
    cloud_decide     boolean     NOT NULL DEFAULT false,
    decide_error     text        NOT NULL DEFAULT '',
    decide_failed_at timestamptz,
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (identity_id, account_id)
);

GRANT SELECT, INSERT, UPDATE, DELETE ON aura.pim_watch_settings, aura.pim_watch_labels,
    aura.pim_watch_cursors, aura.pim_watch_verdicts, aura.pim_watch_rules,
    aura.pim_watch_corrections, aura.pim_watch_accounts TO aura_app;
GRANT ALL ON aura.pim_watch_settings, aura.pim_watch_labels, aura.pim_watch_cursors,
    aura.pim_watch_verdicts, aura.pim_watch_rules, aura.pim_watch_corrections,
    aura.pim_watch_accounts TO aura_migrate;

ALTER TABLE aura.pim_watch_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE aura.pim_watch_labels ENABLE ROW LEVEL SECURITY;
ALTER TABLE aura.pim_watch_cursors ENABLE ROW LEVEL SECURITY;
ALTER TABLE aura.pim_watch_verdicts ENABLE ROW LEVEL SECURITY;
ALTER TABLE aura.pim_watch_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE aura.pim_watch_corrections ENABLE ROW LEVEL SECURITY;
ALTER TABLE aura.pim_watch_accounts ENABLE ROW LEVEL SECURITY;

CREATE POLICY pim_watch_settings_owner_isolation ON aura.pim_watch_settings
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY pim_watch_settings_require_identity ON aura.pim_watch_settings
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');

CREATE POLICY pim_watch_labels_owner_isolation ON aura.pim_watch_labels
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY pim_watch_labels_require_identity ON aura.pim_watch_labels
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');

CREATE POLICY pim_watch_cursors_owner_isolation ON aura.pim_watch_cursors
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY pim_watch_cursors_require_identity ON aura.pim_watch_cursors
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');

CREATE POLICY pim_watch_verdicts_owner_isolation ON aura.pim_watch_verdicts
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY pim_watch_verdicts_require_identity ON aura.pim_watch_verdicts
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');

CREATE POLICY pim_watch_rules_owner_isolation ON aura.pim_watch_rules
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY pim_watch_rules_require_identity ON aura.pim_watch_rules
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');

CREATE POLICY pim_watch_corrections_owner_isolation ON aura.pim_watch_corrections
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY pim_watch_corrections_require_identity ON aura.pim_watch_corrections
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');

CREATE POLICY pim_watch_accounts_owner_isolation ON aura.pim_watch_accounts
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY pim_watch_accounts_require_identity ON aura.pim_watch_accounts
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');
