-- +goose Up
-- admin_sistema holds every permission of the catalog implicitly (see
-- internal/platform/rbac); the other roles get their explicit grants below.
-- user_roles.sede_id NULL means "all sedes"; Task 8 adds the FK to sedes.
CREATE TABLE roles (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    key          text NOT NULL,
    name         text NOT NULL,
    requires_mfa boolean NOT NULL DEFAULT false,
    system       boolean NOT NULL DEFAULT false,
    CONSTRAINT roles_key_key UNIQUE (key)
);

CREATE TABLE role_permissions (
    role_id    uuid NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    permission text NOT NULL,
    PRIMARY KEY (role_id, permission)
);

CREATE TABLE user_roles (
    id      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id),
    role_id uuid NOT NULL REFERENCES roles (id),
    sede_id uuid
);
CREATE UNIQUE INDEX user_roles_unique_idx
    ON user_roles (user_id, role_id, coalesce(sede_id, '00000000-0000-0000-0000-000000000000'::uuid));
CREATE INDEX user_roles_role_idx ON user_roles (role_id);

INSERT INTO roles (key, name, requires_mfa, system) VALUES
    ('gerencia',          'Gerencia',                true,  true),
    ('admin_sistema',     'Administrador del sistema', true, true),
    ('asesor_comercial',  'Asesor comercial',        false, true),
    ('disenador',         'Diseñador (D360)',        false, true),
    ('contador',          'Contador',                true,  true),
    ('auxiliar_contable', 'Auxiliar contable',       true,  true),
    ('produccion_bodega', 'Producción/Bodega',       false, true),
    ('compras',           'Compras',                 false, true),
    ('talento_humano',    'Talento humano',          true,  true);

INSERT INTO role_permissions (role_id, permission)
SELECT r.id, g.permission
FROM (VALUES
    ('gerencia', 'sistema.usuarios.ver'),
    ('gerencia', 'sistema.roles.ver'),
    ('gerencia', 'sistema.auditoria.ver'),
    ('gerencia', 'core.sedes.ver'),
    ('gerencia', 'core.terceros.ver'),
    ('gerencia', 'core.terceros.crear'),
    ('gerencia', 'core.terceros.editar'),
    ('gerencia', 'core.terceros.exportar'),
    ('asesor_comercial', 'core.sedes.ver'),
    ('asesor_comercial', 'core.terceros.ver'),
    ('asesor_comercial', 'core.terceros.crear'),
    ('asesor_comercial', 'core.terceros.editar'),
    ('disenador', 'core.sedes.ver'),
    ('contador', 'core.sedes.ver'),
    ('contador', 'core.terceros.ver'),
    ('contador', 'core.terceros.crear'),
    ('contador', 'core.terceros.editar'),
    ('contador', 'core.terceros.exportar'),
    ('auxiliar_contable', 'core.sedes.ver'),
    ('auxiliar_contable', 'core.terceros.ver'),
    ('auxiliar_contable', 'core.terceros.crear'),
    ('auxiliar_contable', 'core.terceros.editar'),
    ('produccion_bodega', 'core.sedes.ver'),
    ('produccion_bodega', 'core.terceros.ver'),
    ('compras', 'core.sedes.ver'),
    ('compras', 'core.terceros.ver'),
    ('compras', 'core.terceros.crear'),
    ('compras', 'core.terceros.editar'),
    ('talento_humano', 'core.sedes.ver'),
    ('talento_humano', 'core.terceros.ver')
) AS g (role_key, permission)
JOIN roles r ON r.key = g.role_key;

-- +goose Down
DROP TABLE user_roles;
DROP TABLE role_permissions;
DROP TABLE roles;
