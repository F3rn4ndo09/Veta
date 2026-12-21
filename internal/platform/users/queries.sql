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

-- name: UpdateUserProfile :one
UPDATE users SET email = $2, full_name = $3, phone = $4, job_title = $5, updated_at = now() WHERE id = $1 RETURNING *;

-- name: LockAdminCandidates :many
-- Locks the target and every user holding admin_sistema, in id order so that
-- concurrent guarded changes cannot deadlock. The count is taken afterwards,
-- in a new statement, so it sees what the lock holders committed.
SELECT u.id FROM users u
WHERE u.id = $1
   OR EXISTS (SELECT 1 FROM user_roles ur JOIN roles r ON r.id = ur.role_id
              WHERE ur.user_id = u.id AND r.key = 'admin_sistema')
ORDER BY u.id
FOR UPDATE OF u;

-- name: CountActiveAdmins :one
SELECT count(*) FROM users u
WHERE u.active
  AND EXISTS (SELECT 1 FROM user_roles ur JOIN roles r ON r.id = ur.role_id
              WHERE ur.user_id = u.id AND r.key = 'admin_sistema');

-- name: IsActiveAdmin :one
SELECT EXISTS (
    SELECT 1 FROM users u
    WHERE u.id = $1 AND u.active
      AND EXISTS (SELECT 1 FROM user_roles ur JOIN roles r ON r.id = ur.role_id
                  WHERE ur.user_id = u.id AND r.key = 'admin_sistema')
) AS is_admin;

-- name: GetRoleByKey :one
SELECT id, key, name FROM roles WHERE key = $1;

-- name: GetRoleByID :one
SELECT id, key, name FROM roles WHERE id = $1;

-- name: ListUserAssignments :many
SELECT ur.role_id, r.key AS role_key, ur.sede_id
FROM user_roles ur JOIN roles r ON r.id = ur.role_id
WHERE ur.user_id = $1
ORDER BY r.key, ur.sede_id NULLS FIRST;

-- name: ListAssignmentsForUsers :many
SELECT ur.user_id, ur.role_id, r.key AS role_key, ur.sede_id
FROM user_roles ur JOIN roles r ON r.id = ur.role_id
WHERE ur.user_id = ANY(sqlc.arg('ids')::uuid[])
ORDER BY ur.user_id, r.key, ur.sede_id NULLS FIRST;

-- name: DeleteUserRoles :exec
DELETE FROM user_roles WHERE user_id = $1;

-- name: InsertUserRole :exec
INSERT INTO user_roles (user_id, role_id, sede_id) VALUES ($1, $2, $3);

-- name: HoldsAdminRole :one
SELECT EXISTS (
    SELECT 1 FROM user_roles ur JOIN roles r ON r.id = ur.role_id
    WHERE ur.user_id = $1 AND r.key = 'admin_sistema'
) AS holds;

-- name: CallerPermissionScopes :many
-- (permission, scope) pairs an ACTIVE user holds; sede_id NULL = global.
SELECT DISTINCT rp.permission, ur.sede_id
FROM users u
JOIN user_roles ur ON ur.user_id = u.id
JOIN role_permissions rp ON rp.role_id = ur.role_id
WHERE u.id = $1 AND u.active
  AND (ur.sede_id IS NULL OR EXISTS (SELECT 1 FROM sedes se WHERE se.id = ur.sede_id AND se.active));

-- name: TargetPermissionScopes :many
-- Same pairs for a target, whether or not it is active. Inactive-sede pairs
-- still count as held (conservative: reactivating the sede restores them).
SELECT DISTINCT rp.permission, ur.sede_id
FROM user_roles ur
JOIN role_permissions rp ON rp.role_id = ur.role_id
WHERE ur.user_id = $1;

-- name: ListRolePermissionKeys :many
SELECT permission FROM role_permissions WHERE role_id = $1;

-- name: SedeExists :one
-- True only for an existing, active sede: inactive sedes take no assignments.
SELECT EXISTS (SELECT 1 FROM sedes WHERE id = $1 AND active);
