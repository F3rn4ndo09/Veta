-- +goose Up
-- Mesa de ayuda (TIC). Statuses: abierto, en_proceso, en_espera, resuelto,
-- cerrado, cancelado. "Vencido" is derived from the due dates, not stored.
CREATE TABLE helpdesk_categories (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name          text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 80),
    active        boolean NOT NULL DEFAULT true,
    sort          integer NOT NULL DEFAULT 0,
    -- Responsible role; informational until non-TIC categories exist.
    owner_role_id uuid REFERENCES roles (id)
);
CREATE UNIQUE INDEX helpdesk_categories_name_idx ON helpdesk_categories (lower(name)) WHERE active;

INSERT INTO helpdesk_categories (name, sort) VALUES
    ('Equipos de cómputo', 10),
    ('Impresoras y escáneres', 20),
    ('Red e internet', 30),
    ('Correo y cuentas', 40),
    ('Veta (este sistema)', 50),
    ('Telefonía y celulares', 60),
    ('Software y licencias', 70),
    ('Otro', 99);

CREATE TABLE helpdesk_sla (
    priority           text PRIMARY KEY CHECK (priority IN ('baja', 'media', 'alta', 'critica')),
    response_minutes   integer NOT NULL CHECK (response_minutes > 0),
    resolution_minutes integer NOT NULL CHECK (resolution_minutes > 0),
    always             boolean NOT NULL DEFAULT false
);
INSERT INTO helpdesk_sla VALUES
    ('baja', 480, 4320, false),
    ('media', 240, 1440, false),
    ('alta', 60, 480, false),
    ('critica', 30, 240, true);

CREATE TABLE helpdesk_counters (
    year integer PRIMARY KEY,
    last integer NOT NULL
);

CREATE TABLE helpdesk_tickets (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code                text NOT NULL,
    requester_id        uuid NOT NULL REFERENCES users (id),
    created_by          uuid NOT NULL REFERENCES users (id),
    assignee_id         uuid REFERENCES users (id),
    category_id         uuid NOT NULL REFERENCES helpdesk_categories (id),
    sede_id             uuid REFERENCES sedes (id),
    asset               text NOT NULL DEFAULT '' CHECK (length(asset) <= 150),
    title               text NOT NULL CHECK (length(btrim(title)) BETWEEN 1 AND 150),
    description         text NOT NULL CHECK (length(btrim(description)) BETWEEN 1 AND 5000),
    priority            text NOT NULL REFERENCES helpdesk_sla (priority),
    status              text NOT NULL DEFAULT 'abierto'
                        CHECK (status IN ('abierto', 'en_proceso', 'en_espera', 'resuelto', 'cerrado', 'cancelado')),
    first_response_at   timestamptz,
    resolved_at         timestamptz,
    closed_at           timestamptz,
    canceled_at         timestamptz,
    response_due_at     timestamptz NOT NULL,
    resolution_due_at   timestamptz NOT NULL,
    paused_since        timestamptz,
    paused_seconds      integer NOT NULL DEFAULT 0,
    overdue_notified_at timestamptz,
    solution            text NOT NULL DEFAULT '' CHECK (length(solution) <= 5000),
    cancel_reason       text NOT NULL DEFAULT '' CHECK (length(cancel_reason) <= 500),
    reopen_count        integer NOT NULL DEFAULT 0,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT helpdesk_tickets_code_key UNIQUE (code)
);
CREATE INDEX helpdesk_tickets_status_idx ON helpdesk_tickets (status);
CREATE INDEX helpdesk_tickets_assignee_idx ON helpdesk_tickets (assignee_id);
CREATE INDEX helpdesk_tickets_requester_idx ON helpdesk_tickets (requester_id);
CREATE INDEX helpdesk_tickets_due_idx ON helpdesk_tickets (resolution_due_at);

CREATE TABLE helpdesk_comments (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id  uuid NOT NULL REFERENCES helpdesk_tickets (id),
    author_id  uuid NOT NULL REFERENCES users (id),
    body       text NOT NULL CHECK (length(btrim(body)) BETWEEN 1 AND 5000),
    internal   boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX helpdesk_comments_ticket_idx ON helpdesk_comments (ticket_id, created_at);

CREATE TABLE helpdesk_attachments (
    ticket_id   uuid NOT NULL REFERENCES helpdesk_tickets (id),
    comment_id  uuid REFERENCES helpdesk_comments (id),
    file_sha256 char(64) NOT NULL REFERENCES files (sha256),
    uploaded_by uuid NOT NULL REFERENCES users (id),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX helpdesk_attachments_ticket_idx ON helpdesk_attachments (ticket_id);

CREATE TABLE helpdesk_events (
    id         bigserial PRIMARY KEY,
    ticket_id  uuid NOT NULL REFERENCES helpdesk_tickets (id),
    actor_id   uuid REFERENCES users (id),
    kind       text NOT NULL,
    from_value text NOT NULL DEFAULT '',
    to_value   text NOT NULL DEFAULT '',
    note       text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX helpdesk_events_ticket_idx ON helpdesk_events (ticket_id, created_at);

-- +goose Down
DROP TABLE helpdesk_events;
DROP TABLE helpdesk_attachments;
DROP TABLE helpdesk_comments;
DROP TABLE helpdesk_tickets;
DROP TABLE helpdesk_counters;
DROP TABLE helpdesk_sla;
DROP TABLE helpdesk_categories;
