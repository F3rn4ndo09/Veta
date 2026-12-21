-- name: ListModules :many
SELECT key, enabled FROM modules ORDER BY key;

-- name: GetModuleForUpdate :one
SELECT enabled FROM modules WHERE key = $1 FOR UPDATE;

-- name: SetModule :exec
UPDATE modules SET enabled = $2, updated_at = now(), updated_by = sqlc.narg(updated_by) WHERE key = $1;
