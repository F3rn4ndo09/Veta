-- +goose Up
-- General configuration (typed keys validated in internal/platform/settings)
-- and the business modules that Gestión TIC can switch off.
CREATE TABLE settings (
    key        text PRIMARY KEY,
    value      jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by uuid REFERENCES users (id)
);

CREATE TABLE modules (
    key        text PRIMARY KEY,
    enabled    boolean NOT NULL DEFAULT true,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by uuid REFERENCES users (id)
);
INSERT INTO modules (key) VALUES ('terceros'), ('catalogo'), ('mesa');

-- +goose Down
DROP TABLE modules;
DROP TABLE settings;
