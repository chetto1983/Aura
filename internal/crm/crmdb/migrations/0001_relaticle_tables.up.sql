-- The 18 of Relaticle 3.17.0's tables that Aura's CRM uses, as they are on an installation
-- (internal/crm/testdata/relaticle/structure.json, which TestMigrateMakesRelaticlesTables compares).
-- Where Relaticle has made them, every statement here finds its table or index and does nothing.

CREATE TABLE IF NOT EXISTS users (
    id char(26) NOT NULL,
    name varchar(255) NOT NULL,
    email varchar(255) NOT NULL,
    email_verified_at timestamp(0),
    password varchar(255),
    remember_token varchar(100),
    current_workspace_id char(26),
    profile_photo_path varchar(2048),
    created_at timestamp(0),
    updated_at timestamp(0),
    two_factor_secret text,
    two_factor_recovery_codes text,
    two_factor_confirmed_at timestamp(0),
    ai_preferences jsonb,
    last_login_at timestamp(0),
    mailcoach_subscriber_uuid varchar(255),
    scheduled_deletion_at timestamp(0),
    timezone varchar(64),
    notification_preferences jsonb,
    subscriber_profile_hash varchar(255),
    rejected_subscriber_profile_hash varchar(255),
    email_sign_in_enabled_at timestamp(0),
    email_bounced_at timestamp(0),
    locale varchar(10),
    two_factor_last_used_step bigint,
    PRIMARY KEY (id),
    CONSTRAINT users_email_unique UNIQUE (email)
);
CREATE INDEX IF NOT EXISTS users_mailcoach_subscriber_uuid_index ON users (mailcoach_subscriber_uuid);
CREATE INDEX IF NOT EXISTS users_scheduled_deletion_at_index ON users (scheduled_deletion_at);
CREATE INDEX IF NOT EXISTS users_timezone_index ON users (timezone);

CREATE TABLE IF NOT EXISTS workspaces (
    id char(26) NOT NULL,
    user_id char(26) NOT NULL,
    name varchar(255) NOT NULL,
    personal_workspace boolean NOT NULL,
    created_at timestamp(0),
    updated_at timestamp(0),
    slug varchar(255) NOT NULL,
    default_email_sharing_tier varchar(30) NOT NULL DEFAULT 'metadata_only',
    contact_creation_mode varchar(20) NOT NULL DEFAULT 'selective',
    auto_create_companies boolean NOT NULL DEFAULT true,
    onboarding_use_case varchar(255),
    onboarding_context jsonb,
    onboarding_referral_source varchar(255),
    scheduled_deletion_at timestamp(0),
    plan varchar(32) NOT NULL DEFAULT 'free',
    stripe_id varchar(255),
    pm_type varchar(255),
    pm_last_four varchar(4),
    trial_ends_at timestamp(0),
    hosted_free_grandfathered_at timestamp(0),
    pro_trial_used_at timestamp(0),
    activation_checklist_dismissed_at timestamp(0),
    setup_nudge_sent_at timestamp(0),
    onboarding_other_use_case varchar(120),
    onboarding_referral_detail varchar(255),
    onboarding_referral_prompt varchar(200),
    onboarding_step varchar(20),
    ai_settings jsonb,
    trial_extended_at timestamp(0),
    trial_reminded_for timestamp(0),
    paused_at timestamp(0),
    deletion_reason varchar(255),
    inactivity_notice_sent_at timestamp(0),
    inactivity_reminded_at timestamp(0),
    PRIMARY KEY (id),
    CONSTRAINT workspaces_slug_unique UNIQUE (slug)
);
CREATE INDEX IF NOT EXISTS workspaces_scheduled_deletion_at_index ON workspaces (scheduled_deletion_at);
CREATE INDEX IF NOT EXISTS workspaces_stripe_id_index ON workspaces (stripe_id);
CREATE INDEX IF NOT EXISTS workspaces_trial_ends_at_index ON workspaces (trial_ends_at) WHERE (trial_ends_at IS NOT NULL);
CREATE INDEX IF NOT EXISTS workspaces_user_id_index ON workspaces (user_id);

CREATE TABLE IF NOT EXISTS workspace_user (
    id bigserial,
    workspace_id char(26) NOT NULL,
    user_id char(26) NOT NULL,
    role varchar(255),
    created_at timestamp(0),
    updated_at timestamp(0),
    PRIMARY KEY (id),
    CONSTRAINT workspace_user_workspace_id_user_id_unique UNIQUE (workspace_id, user_id),
    CONSTRAINT workspace_user_user_id_foreign FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT workspace_user_workspace_id_foreign FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS workspace_user_user_id_index ON workspace_user (user_id);

CREATE TABLE IF NOT EXISTS aura_identities (
    id bigserial,
    issuer varchar(255) NOT NULL,
    subject varchar(255) NOT NULL,
    user_id char(26) NOT NULL,
    created_at timestamp(0),
    updated_at timestamp(0),
    PRIMARY KEY (id),
    CONSTRAINT aura_identities_issuer_subject_unique UNIQUE (issuer, subject),
    CONSTRAINT aura_identities_user_id_unique UNIQUE (user_id),
    CONSTRAINT aura_identities_user_id_foreign FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS custom_field_sections (
    id char(26) NOT NULL,
    tenant_id char(26),
    width varchar(255),
    code varchar(255) NOT NULL,
    name varchar(255) NOT NULL,
    type varchar(255) NOT NULL,
    entity_type varchar(255) NOT NULL,
    sort_order bigint,
    description varchar(255),
    active boolean NOT NULL DEFAULT true,
    system_defined boolean NOT NULL DEFAULT false,
    settings json,
    created_at timestamp(0),
    updated_at timestamp(0),
    PRIMARY KEY (id),
    CONSTRAINT custom_field_sections_entity_type_code_tenant_id_unique UNIQUE (entity_type, code, tenant_id)
);
CREATE INDEX IF NOT EXISTS custom_field_sections_tenant_entity_active_idx ON custom_field_sections (tenant_id, entity_type, active);
CREATE INDEX IF NOT EXISTS custom_field_sections_tenant_id_index ON custom_field_sections (tenant_id);

CREATE TABLE IF NOT EXISTS custom_fields (
    id char(26) NOT NULL,
    custom_field_section_id char(26),
    width varchar(255),
    tenant_id char(26),
    code varchar(255) NOT NULL,
    name varchar(255) NOT NULL,
    type varchar(255) NOT NULL,
    lookup_type varchar(255),
    entity_type varchar(255) NOT NULL,
    sort_order bigint,
    validation_rules json,
    active boolean NOT NULL DEFAULT true,
    system_defined boolean NOT NULL DEFAULT false,
    settings json,
    created_at timestamp(0),
    updated_at timestamp(0),
    PRIMARY KEY (id),
    CONSTRAINT custom_fields_code_entity_type_tenant_id_unique UNIQUE (code, entity_type, tenant_id)
);
CREATE INDEX IF NOT EXISTS custom_fields_tenant_entity_active_idx ON custom_fields (tenant_id, entity_type, active);
CREATE INDEX IF NOT EXISTS custom_fields_tenant_id_index ON custom_fields (tenant_id);

CREATE TABLE IF NOT EXISTS custom_field_options (
    id char(26) NOT NULL,
    tenant_id char(26),
    custom_field_id char(26) NOT NULL,
    name varchar(255),
    sort_order bigint,
    settings json,
    created_at timestamp(0),
    updated_at timestamp(0),
    PRIMARY KEY (id),
    CONSTRAINT custom_field_options_custom_field_id_name_tenant_id_unique UNIQUE (custom_field_id, name, tenant_id),
    CONSTRAINT custom_field_options_custom_field_id_foreign FOREIGN KEY (custom_field_id) REFERENCES custom_fields(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS custom_field_options_tenant_id_index ON custom_field_options (tenant_id);

CREATE TABLE IF NOT EXISTS companies (
    id char(26) NOT NULL,
    workspace_id char(26) NOT NULL,
    creator_id char(26),
    account_owner_id char(26),
    name varchar(255) NOT NULL,
    creation_source varchar(50) NOT NULL,
    created_at timestamp(0),
    updated_at timestamp(0),
    deleted_at timestamp(0),
    last_email_at timestamp(0),
    last_interaction_at timestamp(0),
    email_count integer NOT NULL DEFAULT 0,
    inbound_email_count integer NOT NULL DEFAULT 0,
    outbound_email_count integer NOT NULL DEFAULT 0,
    meeting_count integer NOT NULL DEFAULT 0,
    last_meeting_at timestamp(0),
    PRIMARY KEY (id),
    CONSTRAINT companies_account_owner_id_foreign FOREIGN KEY (account_owner_id) REFERENCES users(id) ON DELETE SET NULL,
    CONSTRAINT companies_creator_id_foreign FOREIGN KEY (creator_id) REFERENCES users(id) ON DELETE SET NULL,
    CONSTRAINT companies_workspace_id_foreign FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS companies_account_owner_id_index ON companies (account_owner_id);
CREATE INDEX IF NOT EXISTS companies_creator_id_index ON companies (creator_id);
CREATE INDEX IF NOT EXISTS idx_companies_workspace_activity ON companies (workspace_id, deleted_at, creation_source, created_at);

CREATE TABLE IF NOT EXISTS people (
    id char(26) NOT NULL,
    workspace_id char(26) NOT NULL,
    creator_id char(26),
    company_id char(26),
    name varchar(255) NOT NULL,
    creation_source varchar(50) NOT NULL,
    created_at timestamp(0),
    updated_at timestamp(0),
    deleted_at timestamp(0),
    last_email_at timestamp(0),
    last_interaction_at timestamp(0),
    email_count integer NOT NULL DEFAULT 0,
    inbound_email_count integer NOT NULL DEFAULT 0,
    outbound_email_count integer NOT NULL DEFAULT 0,
    meeting_count integer NOT NULL DEFAULT 0,
    last_meeting_at timestamp(0),
    PRIMARY KEY (id),
    CONSTRAINT people_company_id_foreign FOREIGN KEY (company_id) REFERENCES companies(id) ON DELETE SET NULL,
    CONSTRAINT people_creator_id_foreign FOREIGN KEY (creator_id) REFERENCES users(id) ON DELETE SET NULL,
    CONSTRAINT people_workspace_id_foreign FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_people_workspace_activity ON people (workspace_id, deleted_at, creation_source, created_at);
CREATE INDEX IF NOT EXISTS people_company_id_index ON people (company_id);
CREATE INDEX IF NOT EXISTS people_creator_id_index ON people (creator_id);

CREATE TABLE IF NOT EXISTS opportunities (
    id char(26) NOT NULL,
    workspace_id char(26) NOT NULL,
    creator_id char(26),
    company_id char(26),
    contact_id char(26),
    name varchar(255) NOT NULL,
    creation_source varchar(50) NOT NULL,
    created_at timestamp(0),
    updated_at timestamp(0),
    deleted_at timestamp(0),
    order_column numeric(20,10),
    last_email_at timestamp(0),
    last_interaction_at timestamp(0),
    email_count integer NOT NULL DEFAULT 0,
    inbound_email_count integer NOT NULL DEFAULT 0,
    outbound_email_count integer NOT NULL DEFAULT 0,
    meeting_count integer NOT NULL DEFAULT 0,
    last_meeting_at timestamp(0),
    PRIMARY KEY (id),
    CONSTRAINT opportunities_company_id_foreign FOREIGN KEY (company_id) REFERENCES companies(id) ON DELETE SET NULL,
    CONSTRAINT opportunities_contact_id_foreign FOREIGN KEY (contact_id) REFERENCES people(id) ON DELETE SET NULL,
    CONSTRAINT opportunities_creator_id_foreign FOREIGN KEY (creator_id) REFERENCES users(id) ON DELETE SET NULL,
    CONSTRAINT opportunities_workspace_id_foreign FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_opportunities_workspace_activity ON opportunities (workspace_id, deleted_at, creation_source, created_at);
CREATE INDEX IF NOT EXISTS opportunities_company_id_index ON opportunities (company_id);
CREATE INDEX IF NOT EXISTS opportunities_contact_id_index ON opportunities (contact_id);
CREATE INDEX IF NOT EXISTS opportunities_creator_id_index ON opportunities (creator_id);

CREATE TABLE IF NOT EXISTS tasks (
    id char(26) NOT NULL,
    workspace_id char(26) NOT NULL,
    creator_id char(26),
    title varchar(255) NOT NULL,
    creation_source varchar(50) NOT NULL,
    created_at timestamp(0),
    updated_at timestamp(0),
    deleted_at timestamp(0),
    order_column numeric(20,10),
    PRIMARY KEY (id),
    CONSTRAINT tasks_creator_id_foreign FOREIGN KEY (creator_id) REFERENCES users(id) ON DELETE SET NULL,
    CONSTRAINT tasks_workspace_id_foreign FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_tasks_workspace_activity ON tasks (workspace_id, deleted_at, creation_source, created_at);
CREATE INDEX IF NOT EXISTS tasks_creator_id_index ON tasks (creator_id);

CREATE TABLE IF NOT EXISTS notes (
    id char(26) NOT NULL,
    workspace_id char(26) NOT NULL,
    creator_id char(26),
    title varchar(255) NOT NULL,
    creation_source varchar(50) NOT NULL,
    created_at timestamp(0),
    updated_at timestamp(0),
    deleted_at timestamp(0),
    PRIMARY KEY (id),
    CONSTRAINT notes_creator_id_foreign FOREIGN KEY (creator_id) REFERENCES users(id) ON DELETE SET NULL,
    CONSTRAINT notes_workspace_id_foreign FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_notes_workspace_activity ON notes (workspace_id, deleted_at, creation_source, created_at);
CREATE INDEX IF NOT EXISTS notes_creator_id_index ON notes (creator_id);

CREATE TABLE IF NOT EXISTS noteables (
    id bigserial,
    note_id char(26) NOT NULL,
    noteable_type varchar(255) NOT NULL,
    noteable_id char(26) NOT NULL,
    created_at timestamp(0),
    updated_at timestamp(0),
    PRIMARY KEY (id),
    CONSTRAINT noteables_note_id_noteable_type_noteable_id_unique UNIQUE (note_id, noteable_type, noteable_id)
);
CREATE INDEX IF NOT EXISTS noteables_noteable_type_noteable_id_index ON noteables (noteable_type, noteable_id);

CREATE TABLE IF NOT EXISTS taskables (
    id bigserial,
    task_id char(26) NOT NULL,
    taskable_type varchar(255) NOT NULL,
    taskable_id char(26) NOT NULL,
    created_at timestamp(0),
    updated_at timestamp(0),
    PRIMARY KEY (id),
    CONSTRAINT taskables_task_id_taskable_type_taskable_id_unique UNIQUE (task_id, taskable_type, taskable_id)
);
CREATE INDEX IF NOT EXISTS taskables_taskable_type_taskable_id_index ON taskables (taskable_type, taskable_id);

CREATE TABLE IF NOT EXISTS task_user (
    id bigserial,
    task_id char(26) NOT NULL,
    user_id char(26) NOT NULL,
    created_at timestamp(0),
    updated_at timestamp(0),
    PRIMARY KEY (id),
    CONSTRAINT task_user_task_id_user_id_unique UNIQUE (task_id, user_id),
    CONSTRAINT task_user_task_id_foreign FOREIGN KEY (task_id) REFERENCES tasks(id) ON DELETE CASCADE,
    CONSTRAINT task_user_user_id_foreign FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS task_user_task_id_idx ON task_user (task_id);
CREATE INDEX IF NOT EXISTS task_user_user_id_task_id_idx ON task_user (user_id, task_id);

CREATE TABLE IF NOT EXISTS custom_field_values (
    id char(26) NOT NULL,
    tenant_id char(26),
    entity_type varchar(255) NOT NULL,
    entity_id char(26) NOT NULL,
    custom_field_id char(26) NOT NULL,
    string_value text,
    text_value text,
    boolean_value boolean,
    integer_value bigint,
    float_value double precision,
    date_value date,
    datetime_value timestamp(0),
    json_value json,
    PRIMARY KEY (id),
    CONSTRAINT custom_field_values_entity_type_unique UNIQUE (entity_type, entity_id, custom_field_id, tenant_id),
    CONSTRAINT custom_field_values_custom_field_id_foreign FOREIGN KEY (custom_field_id) REFERENCES custom_fields(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS cfv_field_boolean_idx ON custom_field_values (custom_field_id, boolean_value);
CREATE INDEX IF NOT EXISTS cfv_field_date_idx ON custom_field_values (custom_field_id, date_value);
CREATE INDEX IF NOT EXISTS cfv_field_datetime_idx ON custom_field_values (custom_field_id, datetime_value);
CREATE INDEX IF NOT EXISTS cfv_field_float_idx ON custom_field_values (custom_field_id, float_value);
CREATE INDEX IF NOT EXISTS cfv_field_integer_idx ON custom_field_values (custom_field_id, integer_value);
CREATE INDEX IF NOT EXISTS cfv_field_string_idx ON custom_field_values (custom_field_id, string_value);
CREATE INDEX IF NOT EXISTS custom_field_values_entity_id_custom_field_id_index ON custom_field_values (entity_id, custom_field_id);
CREATE INDEX IF NOT EXISTS custom_field_values_entity_type_entity_id_index ON custom_field_values (entity_type, entity_id);
CREATE INDEX IF NOT EXISTS custom_field_values_tenant_entity_idx ON custom_field_values (tenant_id, entity_type, entity_id);
CREATE INDEX IF NOT EXISTS custom_field_values_tenant_id_index ON custom_field_values (tenant_id);

CREATE TABLE IF NOT EXISTS activity_log (
    id bigserial,
    workspace_id char(26),
    log_name varchar(255),
    description text NOT NULL,
    subject_type varchar(255),
    subject_id char(26),
    event varchar(255),
    causer_type varchar(255),
    causer_id char(26),
    attribute_changes json,
    properties json,
    created_at timestamp(0),
    updated_at timestamp(0),
    batch_uuid uuid,
    PRIMARY KEY (id),
    CONSTRAINT activity_log_workspace_id_foreign FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS activity_log_batch_uuid_index ON activity_log (batch_uuid);
CREATE INDEX IF NOT EXISTS activity_log_log_name_index ON activity_log (log_name);
CREATE INDEX IF NOT EXISTS causer ON activity_log (causer_type, causer_id);
CREATE INDEX IF NOT EXISTS idx_activity_log_subject_timeline ON activity_log (subject_type, subject_id, created_at);
CREATE INDEX IF NOT EXISTS idx_activity_log_workspace_activity ON activity_log (workspace_id, created_at);
CREATE INDEX IF NOT EXISTS subject ON activity_log (subject_type, subject_id);

CREATE TABLE IF NOT EXISTS media (
    id bigserial,
    model_type varchar(255) NOT NULL,
    model_id varchar(36) NOT NULL,
    uuid uuid,
    collection_name varchar(255) NOT NULL,
    name varchar(255) NOT NULL,
    file_name varchar(255) NOT NULL,
    mime_type varchar(255),
    disk varchar(255) NOT NULL,
    conversions_disk varchar(255),
    size bigint NOT NULL,
    manipulations json NOT NULL,
    custom_properties json NOT NULL,
    generated_conversions json NOT NULL,
    responsive_images json NOT NULL,
    order_column integer,
    created_at timestamp(0),
    updated_at timestamp(0),
    workspace_id char(26),
    PRIMARY KEY (id),
    CONSTRAINT media_uuid_unique UNIQUE (uuid)
);
CREATE INDEX IF NOT EXISTS media_model_type_model_id_index ON media (model_type, model_id);
CREATE INDEX IF NOT EXISTS media_order_column_index ON media (order_column);
CREATE INDEX IF NOT EXISTS media_workspace_id_index ON media (workspace_id);
