-- +goose Up
-- Uploaded files, addressed by the SHA-256 of their content; the bytes live
-- on the veta-files volume under <dir>/<first two hex>/<sha256>.
CREATE TABLE files (
    sha256        char(64) PRIMARY KEY CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    content_type  text NOT NULL,
    size          bigint NOT NULL CHECK (size > 0),
    original_name text NOT NULL DEFAULT '',
    width         integer,
    height        integer,
    created_at    timestamptz NOT NULL DEFAULT now(),
    created_by    uuid REFERENCES users (id)
);

-- +goose Down
DROP TABLE files;
