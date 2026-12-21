-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- Optional text columns are NOT NULL with an empty default; an absent value
-- is the empty string. updated_at is maintained by the UPDATE query.
CREATE TABLE terceros (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    doc_type             text NOT NULL,
    doc_number           text NOT NULL,
    dv                   smallint,
    person_type          text NOT NULL,
    first_name           text NOT NULL DEFAULT '',
    middle_name          text NOT NULL DEFAULT '',
    last_name            text NOT NULL DEFAULT '',
    second_last_name     text NOT NULL DEFAULT '',
    business_name        text NOT NULL DEFAULT '',
    trade_name           text NOT NULL DEFAULT '',
    tax_responsibilities text[] NOT NULL DEFAULT '{}',
    tax_regime           text NOT NULL DEFAULT '',
    municipio_dane       char(5) NOT NULL,
    address              text NOT NULL DEFAULT '',
    email                citext NOT NULL DEFAULT '',
    invoice_email        citext NOT NULL DEFAULT '',
    phone                text NOT NULL DEFAULT '',
    mobile               text NOT NULL DEFAULT '',
    is_customer          boolean NOT NULL DEFAULT false,
    is_supplier          boolean NOT NULL DEFAULT false,
    is_employee          boolean NOT NULL DEFAULT false,
    active               boolean NOT NULL DEFAULT true,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    -- Name shown and searched: business name for companies, full name for
    -- people. Must stay in step with Tercero.DisplayName in Go.
    display_name         text GENERATED ALWAYS AS (
        CASE WHEN person_type = 'juridica' THEN business_name
             ELSE btrim(regexp_replace(first_name || ' ' || middle_name || ' ' || last_name || ' ' || second_last_name, '\s+', ' ', 'g'))
        END) STORED,
    CONSTRAINT terceros_doc_key UNIQUE (doc_type, doc_number),
    -- Keep in step with the DocType list in document.go (unverified vs DIAN).
    CONSTRAINT terceros_doc_type_valid CHECK (doc_type IN ('11','12','13','21','22','31','41','42','47','48','50')),
    CONSTRAINT terceros_person_type_valid CHECK (person_type IN ('natural','juridica')),
    CONSTRAINT terceros_dv_only_nit CHECK ((doc_type = '31') = (dv IS NOT NULL) AND (dv IS NULL OR dv BETWEEN 0 AND 9)),
    CONSTRAINT terceros_municipio_format CHECK (municipio_dane ~ '^[0-9]{5}$')
);

CREATE INDEX terceros_display_name_trgm ON terceros USING gin (display_name gin_trgm_ops);
CREATE INDEX terceros_trade_name_trgm ON terceros USING gin (trade_name gin_trgm_ops);
CREATE INDEX terceros_doc_number_prefix ON terceros (doc_number text_pattern_ops);

-- +goose Down
DROP TABLE terceros;
