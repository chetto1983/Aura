-- aura.installation is this installation of Aura: one row, made here. id is what a licence names,
-- so it moves with a backup and never changes. modules_off names the modules an administrator
-- turned off; internal/modules computes from it, on every read, which modules are on
-- (docs/superpowers/specs/2026-12-27-module-switch-design.md).
CREATE TABLE aura.installation (
    singleton   boolean     PRIMARY KEY DEFAULT true CHECK (singleton),
    id          uuid        NOT NULL DEFAULT gen_random_uuid(),
    created_at  timestamptz NOT NULL DEFAULT now(),
    licence     text        NOT NULL DEFAULT '',
    modules_off text[]      NOT NULL DEFAULT '{}',
    updated_at  timestamptz NOT NULL DEFAULT now(),
    -- The principal, as in aura.settings; NULL until an administrator changes something.
    updated_by  text
);

INSERT INTO aura.installation DEFAULT VALUES;

-- aura_app never inserts or deletes the row: a second id would orphan the licence.
GRANT SELECT, UPDATE ON aura.installation TO aura_app;
GRANT ALL            ON aura.installation TO aura_migrate;
