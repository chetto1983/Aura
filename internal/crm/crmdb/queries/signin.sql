-- name: LockIdentity :exec
-- The lock Relaticle's own sign-in takes (docker/aura-crm, AuraUserResolver), so that the two never
-- race for the same person.
SELECT pg_advisory_xact_lock(hashtextextended('aura-identity ' || sqlc.arg(issuer)::text || ' ' || sqlc.arg(subject)::text, 0));

-- name: FindPerson :one
-- One row as long as the team workspace exists; user_id is null for somebody never seen.
SELECT w.id AS workspace_id, u.id AS user_id, u.name, u.email, u.timezone, m.role
  FROM workspaces w
  LEFT JOIN aura_identities i ON i.issuer = $1 AND i.subject = $2
  LEFT JOIN users u ON u.id = i.user_id
  LEFT JOIN workspace_user m ON m.user_id = u.id AND m.workspace_id = w.id
 WHERE w.slug = $3;

-- name: EmailHeldByAnother :one
-- The email asked about is in lower case; an account made in Relaticle itself keeps its own as typed.
SELECT EXISTS (SELECT 1 FROM users WHERE lower(email) = $1 AND id <> sqlc.arg(user_id));

-- name: InsertUser :exec
-- No password: nobody signs in to Relaticle's own screens with this account.
INSERT INTO users (id, name, email, email_verified_at, current_workspace_id, created_at, updated_at)
VALUES ($1, $2, $3, sqlc.arg(now), $4, sqlc.arg(now), sqlc.arg(now));

-- name: InsertIdentity :exec
INSERT INTO aura_identities (issuer, subject, user_id, created_at, updated_at)
VALUES ($1, $2, $3, sqlc.arg(now), sqlc.arg(now));

-- name: UpdateProfile :exec
UPDATE users SET name = $2, email = $3, updated_at = sqlc.arg(now) WHERE id = $1;

-- name: SeatMember :exec
INSERT INTO workspace_user (workspace_id, user_id, role, created_at, updated_at)
VALUES ($1, $2, $3, sqlc.arg(now), sqlc.arg(now))
ON CONFLICT (workspace_id, user_id) DO UPDATE SET role = excluded.role, updated_at = excluded.updated_at;

-- name: WorkspaceName :one
SELECT name FROM workspaces WHERE id = $1;

-- name: Colleagues :many
-- In the order they joined, the workspace's owner last.
SELECT u.id, u.name, u.email
  FROM workspaces w
  JOIN users u ON u.id = w.user_id OR u.id IN (SELECT s.user_id FROM workspace_user s WHERE s.workspace_id = w.id)
  LEFT JOIN workspace_user m ON m.workspace_id = w.id AND m.user_id = u.id
 WHERE w.id = $1
 ORDER BY u.id = w.user_id, m.id;
