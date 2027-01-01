-- name: UpsertMCPServer :one
INSERT INTO aura.mcp_server (name, source, enabled, config, env_enc, profiles, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (name) DO UPDATE
SET source     = EXCLUDED.source,
    enabled    = EXCLUDED.enabled,
    config     = EXCLUDED.config,
    env_enc    = EXCLUDED.env_enc,
    profiles   = EXCLUDED.profiles,
    updated_at = now()
RETURNING name, source, enabled, config, env_enc, profiles, created_by, created_at, updated_at;

-- name: ListMCPServers :many
SELECT name, source, enabled, config, env_enc, profiles, created_by, created_at, updated_at
FROM aura.mcp_server
ORDER BY name;

-- name: DeleteMCPServer :execrows
DELETE FROM aura.mcp_server WHERE name = $1;


-- name: SetTxCurrentIdentity :exec
-- The RLS carrier of db.SetTxIdentity, for a transaction that holds only its Queries and has to
-- act as one person after another.
SELECT set_config('app.current_identity', sqlc.arg(identity_id)::text, true);

-- name: ForgetMCPServerGrants :exec
-- What the current identity answered for one server: their sign-in, their standing approvals and
-- their per-tool choices. starts_with, not LIKE: a tool name is full of underscores.
WITH sign_in AS (
    DELETE FROM aura.identity_mcp_oauth o
    WHERE o.identity_id = sqlc.arg(identity_id) AND o.server_name = sqlc.arg(server_name)
), approvals AS (
    DELETE FROM aura.gateway_approval_grants g
    WHERE g.identity_id = sqlc.arg(identity_id) AND starts_with(g.tool, sqlc.arg(tool_prefix)::text)
)
DELETE FROM aura.gateway_tool_policies p
WHERE p.identity_id = sqlc.arg(identity_id) AND starts_with(p.tool, sqlc.arg(tool_prefix)::text);
