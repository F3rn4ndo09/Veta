-- +goose Up
-- Errores del sistema (grouped by fingerprint) and route performance
-- (hourly aggregates by route pattern, never raw URLs). Retention: 30 days
-- for performance; errors stay until resolved and are reopened on recurrence.
CREATE TABLE system_errors (
    fingerprint     text PRIMARY KEY,
    source          text NOT NULL CHECK (source IN ('server', 'browser', 'worker')),
    message         text NOT NULL,
    detail          text NOT NULL DEFAULT '',
    path            text NOT NULL DEFAULT '',
    first_seen      timestamptz NOT NULL DEFAULT now(),
    last_seen       timestamptz NOT NULL DEFAULT now(),
    count           bigint NOT NULL DEFAULT 1,
    last_request_id text NOT NULL DEFAULT '',
    last_user_id    uuid REFERENCES users (id),
    resolved_at     timestamptz,
    resolved_by     uuid REFERENCES users (id)
);
CREATE INDEX system_errors_open_idx ON system_errors (last_seen DESC) WHERE resolved_at IS NULL;

CREATE TABLE perf_route_hourly (
    hour     timestamptz NOT NULL,
    method   text NOT NULL,
    pattern  text NOT NULL,
    count    bigint NOT NULL,
    total_ms bigint NOT NULL,
    max_ms   bigint NOT NULL,
    errors   bigint NOT NULL,
    b100     bigint NOT NULL,
    b300     bigint NOT NULL,
    b1000    bigint NOT NULL,
    bslow    bigint NOT NULL,
    PRIMARY KEY (hour, method, pattern)
);

CREATE TABLE perf_slow_requests (
    id         bigserial PRIMARY KEY,
    at         timestamptz NOT NULL,
    method     text NOT NULL,
    pattern    text NOT NULL,
    ms         bigint NOT NULL,
    status     integer NOT NULL,
    request_id text NOT NULL DEFAULT ''
);
CREATE INDEX perf_slow_requests_at_idx ON perf_slow_requests (at DESC);

-- +goose Down
DROP TABLE perf_slow_requests;
DROP TABLE perf_route_hourly;
DROP TABLE system_errors;
