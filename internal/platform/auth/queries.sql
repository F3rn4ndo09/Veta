-- name: LockUserByEmail :one
SELECT id, password_hash, active, failed_logins, locked_until, totp_enabled
FROM users WHERE email = $1 FOR UPDATE;

-- name: SetLoginFailures :exec
UPDATE users SET failed_logins = $2, locked_until = $3 WHERE id = $1;

-- name: ClearLoginFailures :exec
UPDATE users SET failed_logins = 0, locked_until = NULL WHERE id = $1;

-- name: SetPasswordHash :exec
UPDATE users SET password_hash = $2, updated_at = $3 WHERE id = $1;

-- name: InsertSession :one
INSERT INTO sessions (token_hash, user_id, mfa_pending, created_at, last_seen_at, expires_at, ip, user_agent)
VALUES ($1, $2, $3, $4, $4, $5, $6, $7)
RETURNING *;

-- name: GetSessionByHash :one
SELECT * FROM sessions WHERE token_hash = $1;

-- name: TouchSession :exec
UPDATE sessions SET last_seen_at = $2 WHERE id = $1;

-- name: DeleteSessionByID :exec
DELETE FROM sessions WHERE id = $1;

-- name: DeleteSessionByHash :one
DELETE FROM sessions WHERE token_hash = $1 RETURNING user_id;

-- name: DeleteSessionsForUser :exec
DELETE FROM sessions WHERE user_id = $1;
