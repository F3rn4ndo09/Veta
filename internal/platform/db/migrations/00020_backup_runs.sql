-- +goose Up
-- Each run of deploy/scripts/backup.sh records its outcome here (written by
-- the script through psql; a failure to record never fails the backup).
CREATE TABLE backup_runs (
    id          bigserial PRIMARY KEY,
    kind        text NOT NULL CHECK (kind IN ('full', 'diff', 'incr')),
    status      text NOT NULL CHECK (status IN ('ok', 'failed')),
    source      text NOT NULL DEFAULT 'timer',
    label       text NOT NULL DEFAULT '',
    started_at  timestamptz NOT NULL,
    finished_at timestamptz NOT NULL DEFAULT now(),
    message     text NOT NULL DEFAULT ''
);
CREATE INDEX backup_runs_finished_idx ON backup_runs (finished_at DESC);

-- +goose Down
DROP TABLE backup_runs;
