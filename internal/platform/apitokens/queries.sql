-- name: InsertToken :one
INSERT INTO api_tokens (name, prefix, token_hash, scopes, created_by)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, name, prefix, scopes, created_by, created_at, last_used_at, revoked_at;

-- name: TokenByHash :one
SELECT id, name, prefix, token_hash, scopes, created_by, created_at, last_used_at, revoked_at
FROM api_tokens WHERE token_hash = $1;

-- name: ListTokens :many
SELECT id, name, prefix, scopes, created_by, created_at, last_used_at, revoked_at
FROM api_tokens ORDER BY created_at DESC, id;

-- name: RevokeToken :one
UPDATE api_tokens SET revoked_at = now()
WHERE id = $1 AND revoked_at IS NULL
RETURNING id, name, prefix, scopes, created_by, created_at, last_used_at, revoked_at;

-- name: TouchToken :exec
UPDATE api_tokens SET last_used_at = now()
WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute');
