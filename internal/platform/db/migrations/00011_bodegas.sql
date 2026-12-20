-- +goose Up
-- Warehouses: at least one per sede. Stock lives per bodega (phase 1).
CREATE TABLE bodegas (
    id      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code    text NOT NULL,
    name    text NOT NULL,
    sede_id uuid NOT NULL REFERENCES sedes (id),
    active  boolean NOT NULL DEFAULT true,
    CONSTRAINT bodegas_code_key UNIQUE (code),
    CONSTRAINT bodegas_code_format CHECK (code ~ '^[A-Z]{3}-[A-Z0-9]{2,10}$')
);
CREATE INDEX bodegas_sede_idx ON bodegas (sede_id);

INSERT INTO bodegas (code, name, sede_id)
SELECT v.code, v.name, s.id
FROM (VALUES ('BAQ-PPAL', 'Principal Barranquilla', 'BAQ'),
             ('BOG-PPAL', 'Principal Bogotá', 'BOG')) AS v (code, name, sede)
JOIN sedes s ON s.code = v.sede
ON CONFLICT (code) DO NOTHING;

-- +goose Down
DROP TABLE bodegas;
