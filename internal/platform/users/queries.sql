-- name: CreateUser :one
INSERT INTO users (email, full_name, password_hash)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserForUpdate :one
SELECT * FROM users WHERE id = $1 FOR UPDATE;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: ListUsers :many
SELECT * FROM users
WHERE (sqlc.arg('q')::text = ''
       OR email::text ILIKE '%' || sqlc.arg('q') || '%'
       OR full_name ILIKE '%' || sqlc.arg('q') || '%')
ORDER BY full_name, id
LIMIT sqlc.arg('lim') OFFSET sqlc.arg('off');

-- name: CountUsers :one
SELECT count(*) FROM users
WHERE (sqlc.arg('q')::text = ''
       OR email::text ILIKE '%' || sqlc.arg('q') || '%'
       OR full_name ILIKE '%' || sqlc.arg('q') || '%');

-- name: SetUserActive :one
UPDATE users SET active = $2, updated_at = now() WHERE id = $1 RETURNING *;

-- name: SetUserPassword :one
UPDATE users
SET password_hash = $2, failed_logins = 0, locked_until = NULL, updated_at = now()
WHERE id = $1
RETURNING *;
