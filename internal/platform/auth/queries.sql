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

-- name: LockUserByID :one
SELECT * FROM users WHERE id = $1 FOR UPDATE;

-- name: SetTOTPPending :exec
UPDATE users
SET totp_secret = $2, totp_enabled = false, totp_last_step = NULL, updated_at = $3
WHERE id = $1;

-- name: EnableTOTP :exec
UPDATE users SET totp_enabled = true, totp_last_step = $2, updated_at = $3 WHERE id = $1;

-- name: DisableTOTP :exec
UPDATE users
SET totp_secret = NULL, totp_enabled = false, totp_last_step = NULL, updated_at = $2
WHERE id = $1;

-- name: SetTOTPLastStep :exec
UPDATE users SET totp_last_step = $2 WHERE id = $1;

-- name: ListUnusedRecoveryCodes :many
SELECT id, code_hash FROM mfa_recovery_codes WHERE user_id = $1 AND used_at IS NULL ORDER BY created_at, id;

-- name: UseRecoveryCode :execrows
UPDATE mfa_recovery_codes SET used_at = $2 WHERE id = $1 AND used_at IS NULL;

-- name: DeleteRecoveryCodes :exec
DELETE FROM mfa_recovery_codes WHERE user_id = $1;

-- name: InsertRecoveryCode :exec
INSERT INTO mfa_recovery_codes (user_id, code_hash) VALUES ($1, $2);

-- name: ClearSessionMFAPending :execrows
UPDATE sessions SET mfa_pending = false WHERE id = $1 AND mfa_pending;

-- name: DeletePendingSessionsForUser :exec
DELETE FROM sessions WHERE user_id = $1 AND mfa_pending;

-- name: DeleteOtherSessionsForUser :exec
DELETE FROM sessions WHERE user_id = $1 AND id <> $2;

-- name: ListSessionsForUser :many
SELECT id, created_at, last_seen_at, expires_at, ip, user_agent FROM sessions
WHERE user_id = $1 AND NOT mfa_pending AND expires_at > $2
ORDER BY last_seen_at DESC;

-- name: DeleteUserSession :execrows
DELETE FROM sessions WHERE id = $1 AND user_id = $2;

-- name: DeleteOtherSessionsCount :execrows
DELETE FROM sessions WHERE user_id = $1 AND id <> $2;
