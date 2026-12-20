-- name: VariantItemType :one
SELECT p.item_type FROM variants v JOIN products p ON p.id = v.product_id WHERE v.id = $1;

-- name: EnsureBalance :exec
INSERT INTO stock_balances (bodega_id, variant_id) VALUES ($1, $2)
ON CONFLICT (bodega_id, variant_id) DO NOTHING;

-- name: LockBalance :one
SELECT * FROM stock_balances WHERE bodega_id = $1 AND variant_id = $2 FOR UPDATE;

-- name: SetBalance :exec
UPDATE stock_balances SET on_hand = $3, in_transit = $4 WHERE bodega_id = $1 AND variant_id = $2;

-- name: EnsureCost :exec
INSERT INTO variant_costs (variant_id) VALUES ($1) ON CONFLICT (variant_id) DO NOTHING;

-- name: LockCost :one
SELECT * FROM variant_costs WHERE variant_id = $1 FOR UPDATE;

-- name: SetCost :exec
UPDATE variant_costs SET avg_cost = $2, qty_total = $3 WHERE variant_id = $1;

-- name: InsertMovement :one
INSERT INTO stock_movements (at, bodega_id, variant_id, kind, qty, unit_cost, balance_after, avg_cost_after, ref_type, ref_id, user_id)
VALUES (COALESCE(sqlc.narg('at')::timestamptz, now()), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING id;

-- name: BodegaHasStock :one
SELECT EXISTS (SELECT 1 FROM stock_balances WHERE bodega_id = $1 AND (on_hand > 0 OR in_transit > 0));

-- name: ProductHasMovements :one
SELECT EXISTS (SELECT 1 FROM stock_movements m JOIN variants v ON v.id = m.variant_id WHERE v.product_id = $1);

-- name: VariantHasMovements :one
SELECT EXISTS (SELECT 1 FROM stock_movements WHERE variant_id = $1);

-- name: VariantBySKU :one
SELECT v.id, p.item_type FROM variants v JOIN products p ON p.id = v.product_id WHERE v.sku = $1;

-- name: BodegaByCode :one
SELECT id, sede_id, active FROM bodegas WHERE code = $1;

-- name: VariantCosts :many
SELECT * FROM variant_costs WHERE variant_id = ANY(sqlc.arg('ids')::uuid[]);

-- name: GetBodega :one
SELECT id, code, name, sede_id, active FROM bodegas WHERE id = $1;

-- name: ListBodegaScopes :many
SELECT id, code, sede_id FROM bodegas ORDER BY code;

-- name: InsertAdjustment :one
INSERT INTO adjustments (bodega_id, reason, created_by) VALUES ($1, $2, $3) RETURNING id;

-- name: InsertAdjustmentLine :exec
INSERT INTO adjustment_lines (adjustment_id, line_no, variant_id, direction, qty, unit_cost)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetAdjustment :one
SELECT a.*, b.code AS bodega_code, b.sede_id
FROM adjustments a JOIN bodegas b ON b.id = a.bodega_id
WHERE a.id = $1;

-- name: LockAdjustment :one
SELECT status, created_by, bodega_id FROM adjustments WHERE id = $1 FOR UPDATE;

-- name: AdjustmentLines :many
SELECT l.*, v.sku, p.name AS product_name
FROM adjustment_lines l
JOIN variants v ON v.id = l.variant_id
JOIN products p ON p.id = v.product_id
WHERE l.adjustment_id = $1
ORDER BY l.line_no;

-- name: DecideAdjustment :exec
UPDATE adjustments SET status = $2, decided_by = $3, decided_at = now(), decision_note = $4
WHERE id = $1;

-- name: ListAdjustments :many
SELECT a.id, a.number, a.bodega_id, b.code AS bodega_code, a.reason, a.status, a.created_by, a.created_at,
       a.decided_by, a.decided_at,
       (SELECT count(*) FROM adjustment_lines l WHERE l.adjustment_id = a.id)::integer AS line_count
FROM adjustments a JOIN bodegas b ON b.id = a.bodega_id
WHERE a.bodega_id = ANY(sqlc.arg('bodega_ids')::uuid[])
  AND (sqlc.narg('status')::text IS NULL OR a.status = sqlc.narg('status'))
ORDER BY a.number DESC
LIMIT sqlc.arg('lim') OFFSET sqlc.arg('off');

-- name: CountAdjustments :one
SELECT count(*) FROM adjustments a
WHERE a.bodega_id = ANY(sqlc.arg('bodega_ids')::uuid[])
  AND (sqlc.narg('status')::text IS NULL OR a.status = sqlc.narg('status'));
