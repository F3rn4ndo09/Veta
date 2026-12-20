-- +goose Up
-- Stock per bodega and variant. on_hand is never negative; in_transit is
-- stock dispatched to this bodega and not yet received.
CREATE TABLE stock_balances (
    bodega_id  uuid NOT NULL REFERENCES bodegas (id),
    variant_id uuid NOT NULL REFERENCES variants (id),
    on_hand    numeric(14,3) NOT NULL DEFAULT 0 CHECK (on_hand >= 0),
    in_transit numeric(14,3) NOT NULL DEFAULT 0 CHECK (in_transit >= 0),
    PRIMARY KEY (bodega_id, variant_id)
);
CREATE INDEX stock_balances_variant_idx ON stock_balances (variant_id);

-- Global weighted average cost per variant. qty_total is the quantity the
-- company owns (on hand in every bodega plus in transit).
CREATE TABLE variant_costs (
    variant_id uuid PRIMARY KEY REFERENCES variants (id),
    avg_cost   numeric(18,4) NOT NULL DEFAULT 0 CHECK (avg_cost >= 0),
    qty_total  numeric(14,3) NOT NULL DEFAULT 0 CHECK (qty_total >= 0)
);

-- The ledger. qty is signed: positive for entries, negative for exits.
CREATE TABLE stock_movements (
    id             bigserial PRIMARY KEY,
    at             timestamptz NOT NULL DEFAULT now(),
    bodega_id      uuid NOT NULL REFERENCES bodegas (id),
    variant_id     uuid NOT NULL REFERENCES variants (id),
    kind           text NOT NULL,
    qty            numeric(14,3) NOT NULL CHECK (qty <> 0),
    unit_cost      numeric(18,4) NOT NULL CHECK (unit_cost >= 0),
    balance_after  numeric(14,3) NOT NULL,
    avg_cost_after numeric(18,4) NOT NULL,
    ref_type       text NOT NULL DEFAULT '',
    ref_id         uuid,
    user_id        uuid REFERENCES users (id),
    CONSTRAINT stock_movements_kind CHECK (kind IN ('saldo_inicial', 'ajuste_entrada', 'ajuste_salida', 'traslado_salida', 'traslado_entrada')),
    CONSTRAINT stock_movements_sign CHECK ((kind IN ('ajuste_salida', 'traslado_salida')) = (qty < 0))
);
CREATE INDEX stock_movements_variant_at_idx ON stock_movements (variant_id, at, id);
CREATE INDEX stock_movements_bodega_at_idx ON stock_movements (bodega_id, at, id);
CREATE INDEX stock_movements_ref_idx ON stock_movements (ref_type, ref_id);

-- +goose StatementBegin
CREATE FUNCTION stock_movements_reject_change() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'stock_movements is append-only';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER stock_movements_append_only
    BEFORE UPDATE OR DELETE OR TRUNCATE ON stock_movements
    FOR EACH STATEMENT EXECUTE FUNCTION stock_movements_reject_change();

-- Adjustments: created as borrador by someone with ajustar, applied when
-- another person with aprobar approves them.
CREATE TABLE adjustments (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    number        bigserial NOT NULL,
    bodega_id     uuid NOT NULL REFERENCES bodegas (id),
    reason        text NOT NULL,
    status        text NOT NULL DEFAULT 'borrador',
    created_by    uuid NOT NULL REFERENCES users (id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    decided_by    uuid REFERENCES users (id),
    decided_at    timestamptz,
    decision_note text NOT NULL DEFAULT '',
    CONSTRAINT adjustments_number_key UNIQUE (number),
    CONSTRAINT adjustments_status CHECK (status IN ('borrador', 'aprobado', 'rechazado')),
    CONSTRAINT adjustments_decision CHECK ((status = 'borrador') = (decided_by IS NULL))
);
CREATE INDEX adjustments_bodega_idx ON adjustments (bodega_id, created_at DESC);

CREATE TABLE adjustment_lines (
    adjustment_id uuid NOT NULL REFERENCES adjustments (id),
    line_no       integer NOT NULL,
    variant_id    uuid NOT NULL REFERENCES variants (id),
    direction     text NOT NULL CHECK (direction IN ('entrada', 'salida')),
    qty           numeric(14,3) NOT NULL CHECK (qty > 0),
    unit_cost     numeric(18,4) CHECK (unit_cost >= 0),
    PRIMARY KEY (adjustment_id, line_no),
    CONSTRAINT adjustment_lines_entry_cost CHECK (direction = 'salida' OR unit_cost IS NOT NULL)
);

-- Transfers in two steps: dispatch (leaves the origin, in transit at the
-- destination) and receive (enters the destination). unit_cost is the cost
-- each line left with; it enters the destination at the same cost.
CREATE TABLE transfers (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    number         bigserial NOT NULL,
    from_bodega_id uuid NOT NULL REFERENCES bodegas (id),
    to_bodega_id   uuid NOT NULL REFERENCES bodegas (id),
    status         text NOT NULL DEFAULT 'despachado',
    note           text NOT NULL DEFAULT '',
    dispatched_by  uuid NOT NULL REFERENCES users (id),
    dispatched_at  timestamptz NOT NULL DEFAULT now(),
    received_by    uuid REFERENCES users (id),
    received_at    timestamptz,
    cancelled_by   uuid REFERENCES users (id),
    cancelled_at   timestamptz,
    CONSTRAINT transfers_number_key UNIQUE (number),
    CONSTRAINT transfers_distinct_bodegas CHECK (from_bodega_id <> to_bodega_id),
    CONSTRAINT transfers_status CHECK (status IN ('despachado', 'recibido', 'anulado'))
);
CREATE INDEX transfers_from_idx ON transfers (from_bodega_id, dispatched_at DESC);
CREATE INDEX transfers_to_idx ON transfers (to_bodega_id, dispatched_at DESC);

CREATE TABLE transfer_lines (
    transfer_id uuid NOT NULL REFERENCES transfers (id),
    line_no     integer NOT NULL,
    variant_id  uuid NOT NULL REFERENCES variants (id),
    qty         numeric(14,3) NOT NULL CHECK (qty > 0),
    unit_cost   numeric(18,4) NOT NULL CHECK (unit_cost >= 0),
    PRIMARY KEY (transfer_id, line_no),
    CONSTRAINT transfer_lines_variant_key UNIQUE (transfer_id, variant_id)
);

-- +goose Down
DROP TABLE transfer_lines;
DROP TABLE transfers;
DROP TABLE adjustment_lines;
DROP TABLE adjustments;
DROP TRIGGER stock_movements_append_only ON stock_movements;
DROP FUNCTION stock_movements_reject_change();
DROP TABLE stock_movements;
DROP TABLE variant_costs;
DROP TABLE stock_balances;
