-- +goose Up
-- Phase 1 grants (catalog, inventory, bodegas, integrations). admin_sistema
-- holds every catalog permission implicitly.
INSERT INTO role_permissions (role_id, permission)
SELECT r.id, g.permission
FROM (VALUES
    ('gerencia', 'operacion.catalogo.ver'),
    ('gerencia', 'operacion.catalogo.crear'),
    ('gerencia', 'operacion.catalogo.editar'),
    ('gerencia', 'operacion.catalogo.precios'),
    ('gerencia', 'operacion.catalogo.publicar'),
    ('gerencia', 'operacion.catalogo.costos'),
    ('gerencia', 'operacion.inventario.ver'),
    ('gerencia', 'operacion.inventario.ajustar'),
    ('gerencia', 'operacion.inventario.aprobar'),
    ('gerencia', 'operacion.inventario.trasladar'),
    ('gerencia', 'core.bodegas.ver'),
    ('gerencia', 'core.bodegas.editar'),
    ('gerencia', 'sistema.integraciones.ver'),
    ('produccion_bodega', 'operacion.catalogo.ver'),
    ('produccion_bodega', 'operacion.inventario.ver'),
    ('produccion_bodega', 'operacion.inventario.ajustar'),
    ('produccion_bodega', 'operacion.inventario.trasladar'),
    ('produccion_bodega', 'core.bodegas.ver'),
    ('compras', 'operacion.catalogo.ver'),
    ('compras', 'operacion.catalogo.costos'),
    ('compras', 'operacion.inventario.ver'),
    ('compras', 'core.bodegas.ver'),
    ('asesor_comercial', 'operacion.catalogo.ver'),
    ('asesor_comercial', 'operacion.inventario.ver'),
    ('asesor_comercial', 'core.bodegas.ver'),
    ('disenador', 'operacion.catalogo.ver'),
    ('contador', 'operacion.catalogo.ver'),
    ('contador', 'operacion.catalogo.costos'),
    ('contador', 'operacion.inventario.ver'),
    ('contador', 'core.bodegas.ver'),
    ('auxiliar_contable', 'operacion.catalogo.ver'),
    ('auxiliar_contable', 'operacion.catalogo.costos'),
    ('auxiliar_contable', 'operacion.inventario.ver'),
    ('auxiliar_contable', 'core.bodegas.ver')
) AS g (role_key, permission)
JOIN roles r ON r.key = g.role_key
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions
WHERE permission LIKE 'operacion.%'
   OR permission IN ('core.bodegas.ver', 'core.bodegas.editar', 'sistema.integraciones.ver', 'sistema.integraciones.editar');
