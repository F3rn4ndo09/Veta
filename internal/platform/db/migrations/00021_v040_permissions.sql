-- +goose Up
-- v0.4.0: Gerencia gets read-only access to the platform health pages.
-- servicio.mesa.* stay with admin_sistema until roles are edited in the UI.
INSERT INTO role_permissions (role_id, permission)
SELECT r.id, p.permission
FROM roles r
CROSS JOIN (VALUES ('sistema.errores.ver'), ('sistema.rendimiento.ver'), ('sistema.respaldos.ver')) AS p (permission)
WHERE r.key = 'gerencia'
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions
WHERE permission IN ('sistema.errores.ver', 'sistema.rendimiento.ver', 'sistema.respaldos.ver')
  AND role_id = (SELECT id FROM roles WHERE key = 'gerencia');
