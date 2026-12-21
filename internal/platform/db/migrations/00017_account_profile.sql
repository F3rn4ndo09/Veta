-- +goose Up
-- Profile fields editable by the user (Mi cuenta) and by TIC (Usuarios).
ALTER TABLE users
    ADD COLUMN phone     text NOT NULL DEFAULT '' CHECK (length(phone) <= 30),
    ADD COLUMN job_title text NOT NULL DEFAULT '' CHECK (length(job_title) <= 100);

-- +goose Down
ALTER TABLE users DROP COLUMN job_title, DROP COLUMN phone;
