-- name: ListRoles :many
SELECT * FROM roles ORDER BY name;

-- name: GetRole :one
SELECT * FROM roles WHERE id = $1;

-- name: GetRoleForUpdate :one
SELECT * FROM roles WHERE id = $1 FOR UPDATE;

-- name: ListAllRolePermissions :many
SELECT role_id, permission FROM role_permissions ORDER BY role_id, permission;

-- name: ListRolePermissions :many
SELECT permission FROM role_permissions WHERE role_id = $1 ORDER BY permission;

-- name: DeleteRolePermissions :exec
DELETE FROM role_permissions WHERE role_id = $1;

-- name: InsertRolePermission :exec
INSERT INTO role_permissions (role_id, permission) VALUES ($1, $2);

-- name: CanUser :one
-- Sede-scoped assignments of an inactive sede grant nothing (deactivating a
-- sede revokes the access scoped to it); global assignments are unaffected.
-- Active users only. sede NULL: any assignment counts; otherwise assignments
-- that are global (sede_id NULL) or for exactly that sede. admin_sistema holds
-- every catalog permission (@in_catalog).
SELECT EXISTS (
    SELECT 1
    FROM users u
    JOIN user_roles ur ON ur.user_id = u.id
    JOIN roles r ON r.id = ur.role_id
    WHERE u.id = sqlc.arg('user_id') AND u.active
      AND (sqlc.narg('sede_id')::uuid IS NULL OR ur.sede_id IS NULL OR ur.sede_id = sqlc.narg('sede_id')::uuid)
      AND (ur.sede_id IS NULL OR EXISTS (SELECT 1 FROM sedes se WHERE se.id = ur.sede_id AND se.active))
      AND ((r.key = 'admin_sistema' AND sqlc.arg('in_catalog')::boolean)
           OR EXISTS (SELECT 1 FROM role_permissions rp
                      WHERE rp.role_id = r.id AND rp.permission = sqlc.arg('permission')::text))
) AS allowed;

-- name: UserHasAdminRole :one
SELECT EXISTS (
    SELECT 1 FROM users u
    JOIN user_roles ur ON ur.user_id = u.id
    JOIN roles r ON r.id = ur.role_id
    WHERE u.id = $1 AND u.active AND r.key = 'admin_sistema'
) AS is_admin;

-- name: UserPermissionKeys :many
SELECT DISTINCT rp.permission
FROM users u
JOIN user_roles ur ON ur.user_id = u.id
JOIN role_permissions rp ON rp.role_id = ur.role_id
WHERE u.id = $1 AND u.active
  AND (ur.sede_id IS NULL OR EXISTS (SELECT 1 FROM sedes se WHERE se.id = ur.sede_id AND se.active))
ORDER BY rp.permission;

-- name: UserSedeScopes :many
-- Inactive sedes are not listed.
SELECT ur.sede_id
FROM users u
JOIN user_roles ur ON ur.user_id = u.id
WHERE u.id = $1 AND u.active
  AND (ur.sede_id IS NULL OR EXISTS (SELECT 1 FROM sedes se WHERE se.id = ur.sede_id AND se.active));

-- name: UserRequiresMFA :one
SELECT EXISTS (
    SELECT 1 FROM users u
    JOIN user_roles ur ON ur.user_id = u.id
    JOIN roles r ON r.id = ur.role_id
    WHERE u.id = $1 AND u.active AND r.requires_mfa
) AS requires_mfa;

-- name: UserHoldsRole :one
SELECT EXISTS (SELECT 1 FROM user_roles WHERE user_id = $1 AND role_id = $2) AS holds;

-- name: UserGlobalPermissionKeys :many
-- Permissions an active user holds through assignments with sede_id NULL.
SELECT DISTINCT rp.permission
FROM users u
JOIN user_roles ur ON ur.user_id = u.id
JOIN role_permissions rp ON rp.role_id = ur.role_id
WHERE u.id = $1 AND u.active AND ur.sede_id IS NULL;
