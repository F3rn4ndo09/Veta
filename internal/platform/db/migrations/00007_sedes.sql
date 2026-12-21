-- +goose Up
CREATE TABLE sedes (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code           text NOT NULL,
    name           text NOT NULL,
    municipio_dane char(5) NOT NULL,
    address        text NOT NULL,
    phone          text,
    active         boolean NOT NULL DEFAULT true,
    CONSTRAINT sedes_code_key UNIQUE (code),
    CONSTRAINT sedes_code_format CHECK (code ~ '^[A-Z]{3}$'),
    CONSTRAINT sedes_municipio_format CHECK (municipio_dane ~ '^[0-9]{5}$')
);

INSERT INTO sedes (code, name, municipio_dane, address, phone) VALUES
    ('BAQ', 'Barranquilla', '08001', 'Calle 76 # 74-34', '+573006553144'),
    ('BOG', 'Bogotá',       '11001', 'Calle 81 # 8-29',  '+573245180861');

-- Role assignments scoped to a sede must reference an existing one (R3).
ALTER TABLE user_roles
    ADD CONSTRAINT user_roles_sede_id_fkey FOREIGN KEY (sede_id) REFERENCES sedes (id) ON DELETE RESTRICT;

-- +goose Down
ALTER TABLE user_roles DROP CONSTRAINT user_roles_sede_id_fkey;
DROP TABLE sedes;
