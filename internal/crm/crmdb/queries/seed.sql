-- name: LockSeed :exec
-- Held to the end of the transaction, so that of the services starting together one seeds.
SELECT pg_advisory_xact_lock(hashtextextended('aura-crm seed', 0));

-- name: AnyWorkspace :one
SELECT EXISTS (SELECT 1 FROM workspaces);

-- name: SeedWorkspace :exec
INSERT INTO workspaces (id, user_id, name, personal_workspace, slug, onboarding_step, created_at, updated_at)
VALUES ($1, $2, $3, true, $4, 'use_case', sqlc.arg(now), sqlc.arg(now));

-- name: SeedField :exec
INSERT INTO custom_fields (id, tenant_id, code, name, type, entity_type, sort_order, system_defined, settings, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, sqlc.arg(now), sqlc.arg(now));

-- name: SeedOption :exec
INSERT INTO custom_field_options (id, tenant_id, custom_field_id, name, sort_order, settings, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, sqlc.arg(now), sqlc.arg(now));
