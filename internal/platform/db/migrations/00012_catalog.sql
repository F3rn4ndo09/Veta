-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- One category per product; its 3-letter code is part of every automatic SKU
-- and is therefore immutable.
CREATE TABLE categories (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code      char(3) NOT NULL,
    name      text NOT NULL,
    parent_id uuid REFERENCES categories (id),
    position  integer NOT NULL DEFAULT 0,
    active    boolean NOT NULL DEFAULT true,
    -- Last product sequence handed out for automatic SKUs. A counter, not
    -- max(products.sku_seq): a product moved to another category keeps its
    -- SKUs, so its old number must never be handed out again.
    last_sku_seq integer NOT NULL DEFAULT 0,
    CONSTRAINT categories_code_key UNIQUE (code),
    CONSTRAINT categories_code_format CHECK (code ~ '^[A-Z]{3}$')
);

INSERT INTO categories (code, name, position) VALUES
    ('SFC', 'Sofás cama', 1),
    ('SOF', 'Sofás', 2),
    ('POL', 'Poltronas', 3),
    ('OTT', 'Otomanes', 4),
    ('MCO', 'Mesas de comedor', 5),
    ('MCE', 'Mesas de centro', 6),
    ('MAU', 'Mesas auxiliares', 7),
    ('CON', 'Consolas', 8),
    ('NOC', 'Nocheros', 9),
    ('CAM', 'Camas', 10),
    ('SBA', 'Sillas de barra', 11),
    ('SIL', 'Sillas', 12),
    ('GEN', 'Sin categoría', 13)
ON CONFLICT (code) DO NOTHING;

CREATE TABLE products (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    category_id    uuid NOT NULL REFERENCES categories (id),
    name           text NOT NULL,
    slug           text NOT NULL,
    description    text NOT NULL DEFAULT '',
    item_type      text NOT NULL,
    unit           text NOT NULL DEFAULT 'und',
    lead_time_days integer,
    tax_rate       numeric(5,2) NOT NULL DEFAULT 19.00,
    materials      text NOT NULL DEFAULT '',
    dimensions     text NOT NULL DEFAULT '',
    spaces         text[] NOT NULL DEFAULT '{}',
    collections    text[] NOT NULL DEFAULT '{}',
    published      boolean NOT NULL DEFAULT false,
    active         boolean NOT NULL DEFAULT true,
    shopify_id     bigint,
    -- Per-category sequence used by automatic SKUs (SX-<CAT>-<seq>-<pos>).
    sku_seq        integer NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT products_slug_key UNIQUE (slug),
    CONSTRAINT products_slug_format CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    CONSTRAINT products_item_type CHECK (item_type IN ('stock', 'bajo_pedido', 'servicio', 'insumo')),
    CONSTRAINT products_shopify_id_key UNIQUE (shopify_id),
    CONSTRAINT products_category_seq_key UNIQUE (category_id, sku_seq),
    CONSTRAINT products_lead_time CHECK (lead_time_days IS NULL OR lead_time_days BETWEEN 0 AND 365),
    CONSTRAINT products_tax_rate CHECK (tax_rate BETWEEN 0 AND 100)
);
CREATE INDEX products_name_trgm ON products USING gin (name gin_trgm_ops);
CREATE INDEX products_slug_trgm ON products USING gin (slug gin_trgm_ops);

CREATE TABLE variants (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id uuid NOT NULL REFERENCES products (id),
    sku        text NOT NULL,
    attributes jsonb NOT NULL DEFAULT '{}',
    position   integer NOT NULL,
    active     boolean NOT NULL DEFAULT true,
    shopify_id bigint,
    CONSTRAINT variants_sku_key UNIQUE (sku),
    CONSTRAINT variants_sku_format CHECK (sku ~ '^[A-Z0-9][A-Z0-9-]{2,39}$'),
    CONSTRAINT variants_shopify_id_key UNIQUE (shopify_id),
    CONSTRAINT variants_attributes_object CHECK (jsonb_typeof(attributes) = 'object')
);
CREATE INDEX variants_product_idx ON variants (product_id, position);
CREATE INDEX variants_sku_trgm ON variants USING gin (sku gin_trgm_ops);

CREATE TABLE price_lists (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code         text NOT NULL,
    name         text NOT NULL,
    includes_tax boolean NOT NULL,
    CONSTRAINT price_lists_code_key UNIQUE (code)
);
INSERT INTO price_lists (code, name, includes_tax)
VALUES ('PUBLICO', 'Precio público (IVA incluido)', true)
ON CONFLICT (code) DO NOTHING;

-- Prices are never edited: a new row with a later valid_from replaces the
-- previous one, keeping the history.
CREATE TABLE variant_prices (
    variant_id    uuid NOT NULL REFERENCES variants (id),
    price_list_id uuid NOT NULL REFERENCES price_lists (id),
    price         numeric(18,2) NOT NULL CHECK (price >= 0),
    valid_from    date NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    created_by    uuid REFERENCES users (id),
    PRIMARY KEY (variant_id, price_list_id, valid_from)
);

CREATE TABLE product_images (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id  uuid NOT NULL REFERENCES products (id),
    variant_id  uuid REFERENCES variants (id),
    file_sha256 char(64) NOT NULL REFERENCES files (sha256),
    position    integer NOT NULL DEFAULT 0,
    alt         text NOT NULL DEFAULT ''
);
CREATE INDEX product_images_product_idx ON product_images (product_id, position);

-- +goose Down
DROP TABLE product_images;
DROP TABLE variant_prices;
DROP TABLE price_lists;
DROP TABLE variants;
DROP TABLE products;
DROP TABLE categories;
