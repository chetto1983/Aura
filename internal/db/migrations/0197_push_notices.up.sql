-- What a person's devices are still to be told: Aura waits for them
-- (docs/superpowers/specs/2026-12-23-push-notifications-design.md).
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0196 was the head.

-- One row per pause, written with it and deleted once it is told, answered or expired. It holds ids
-- only: the words are read from the pause when it is sent. ref is the pause's token, with no foreign
-- key: a notice whose pause is gone is dropped when it comes due. told lists the devices that have
-- it, so a retry for one never repeats it on another. A sweep moves due_at forward when it takes a
-- row, so a sweep that died gives it back.
-- No row-level security, as aura.pending_notifications has none (0087): the sweep reads across people.
CREATE TABLE aura.push_notices (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    identity_id uuid        NOT NULL REFERENCES aura.identities (id) ON DELETE CASCADE,
    kind        text        NOT NULL CHECK (kind = 'waiting'),
    ref         uuid        NOT NULL,
    due_at      timestamptz NOT NULL,
    expires_at  timestamptz NOT NULL,
    attempts    integer     NOT NULL DEFAULT 0,
    told        uuid[]      NOT NULL DEFAULT '{}',
    UNIQUE (kind, ref)
);
GRANT SELECT, INSERT, UPDATE, DELETE ON aura.push_notices TO aura_app;
GRANT ALL ON aura.push_notices TO aura_migrate;
