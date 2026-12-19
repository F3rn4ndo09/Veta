-- +goose Up
-- totp_last_step is the highest 30 s TOTP step already accepted for the user;
-- a code is only valid for a strictly greater step, so it cannot be replayed.
ALTER TABLE users ADD COLUMN totp_last_step bigint;

-- Only Argon2id hashes of recovery codes are stored; used_at marks single use.
CREATE TABLE mfa_recovery_codes (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES users (id),
    code_hash  text NOT NULL,
    used_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX mfa_recovery_codes_user_idx ON mfa_recovery_codes (user_id);

-- +goose Down
DROP TABLE mfa_recovery_codes;
ALTER TABLE users DROP COLUMN totp_last_step;
