-- name: GetInstallation :one
SELECT * FROM aura.installation WHERE singleton;

-- name: SetModuleOff :execrows
UPDATE aura.installation
SET modules_off = CASE WHEN sqlc.arg(is_off)::boolean
      THEN array_append(array_remove(modules_off, sqlc.arg(name)::text), sqlc.arg(name)::text)
      ELSE array_remove(modules_off, sqlc.arg(name)::text) END,
    updated_at = clock_timestamp(),
    updated_by = sqlc.narg(updated_by)
WHERE singleton;

-- name: SetInstallationLicence :execrows
UPDATE aura.installation
SET licence = sqlc.arg(licence), updated_at = clock_timestamp(), updated_by = sqlc.narg(updated_by)
WHERE singleton;
