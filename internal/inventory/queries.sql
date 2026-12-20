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

-- name: AddInTransit :exec
UPDATE stock_balances SET in_transit = in_transit + sqlc.arg('delta')::numeric
WHERE bodega_id = $1 AND variant_id = $2;

-- name: InsertTransfer :one
INSERT INTO transfers (from_bodega_id, to_bodega_id, note, dispatched_by) VALUES ($1, $2, $3, $4) RETURNING id;

-- name: InsertTransferLine :exec
INSERT INTO transfer_lines (transfer_id, line_no, variant_id, qty, unit_cost) VALUES ($1, $2, $3, $4, $5);

-- name: GetTransfer :one
SELECT t.*, bf.code AS from_code, bf.sede_id AS from_sede_id, bt.code AS to_code, bt.sede_id AS to_sede_id
FROM transfers t
JOIN bodegas bf ON bf.id = t.from_bodega_id
JOIN bodegas bt ON bt.id = t.to_bodega_id
WHERE t.id = $1;

-- name: LockTransfer :one
SELECT status, from_bodega_id, to_bodega_id FROM transfers WHERE id = $1 FOR UPDATE;

-- name: TransferLines :many
SELECT l.*, v.sku, p.name AS product_name
FROM transfer_lines l
JOIN variants v ON v.id = l.variant_id
JOIN products p ON p.id = v.product_id
WHERE l.transfer_id = $1
ORDER BY l.line_no;

-- name: ReceiveTransfer :exec
UPDATE transfers SET status = 'recibido', received_by = $2, received_at = now() WHERE id = $1;

-- name: CancelTransfer :exec
UPDATE transfers SET status = 'anulado', cancelled_by = $2, cancelled_at = now() WHERE id = $1;

-- name: ListTransfers :many
SELECT t.id, t.number, t.from_bodega_id, bf.code AS from_code, t.to_bodega_id, bt.code AS to_code,
       t.status, t.note, t.dispatched_by, t.dispatched_at, t.received_at,
       (SELECT count(*) FROM transfer_lines l WHERE l.transfer_id = t.id)::integer AS line_count
FROM transfers t
JOIN bodegas bf ON bf.id = t.from_bodega_id
JOIN bodegas bt ON bt.id = t.to_bodega_id
WHERE (t.from_bodega_id = ANY(sqlc.arg('bodega_ids')::uuid[]) OR t.to_bodega_id = ANY(sqlc.arg('bodega_ids')::uuid[]))
  AND (sqlc.narg('status')::text IS NULL OR t.status = sqlc.narg('status'))
ORDER BY t.number DESC
LIMIT sqlc.arg('lim') OFFSET sqlc.arg('off');

-- name: CountTransfers :one
SELECT count(*) FROM transfers t
WHERE (t.from_bodega_id = ANY(sqlc.arg('bodega_ids')::uuid[]) OR t.to_bodega_id = ANY(sqlc.arg('bodega_ids')::uuid[]))
  AND (sqlc.narg('status')::text IS NULL OR t.status = sqlc.narg('status'));

-- name: StockRows :many
SELECT sb.bodega_id, b.code AS bodega_code, sb.variant_id, v.sku, p.name AS product_name,
       sb.on_hand, sb.in_transit, COALESCE(vc.avg_cost, 0)::numeric(18,4) AS avg_cost
FROM stock_balances sb
JOIN bodegas b ON b.id = sb.bodega_id
JOIN variants v ON v.id = sb.variant_id
JOIN products p ON p.id = v.product_id
LEFT JOIN variant_costs vc ON vc.variant_id = sb.variant_id
WHERE sb.bodega_id = ANY(sqlc.arg('bodega_ids')::uuid[])
  AND (NOT sqlc.arg('only_with_stock')::boolean OR sb.on_hand > 0 OR sb.in_transit > 0)
  AND (sqlc.arg('pattern')::text = '' OR v.sku ILIKE sqlc.arg('pattern')::text OR p.name ILIKE sqlc.arg('pattern')::text)
ORDER BY p.name, v.sku, b.code
LIMIT sqlc.arg('lim') OFFSET sqlc.arg('off');

-- name: CountStockRows :one
SELECT count(*) FROM stock_balances sb
JOIN variants v ON v.id = sb.variant_id
JOIN products p ON p.id = v.product_id
WHERE sb.bodega_id = ANY(sqlc.arg('bodega_ids')::uuid[])
  AND (NOT sqlc.arg('only_with_stock')::boolean OR sb.on_hand > 0 OR sb.in_transit > 0)
  AND (sqlc.arg('pattern')::text = '' OR v.sku ILIKE sqlc.arg('pattern')::text OR p.name ILIKE sqlc.arg('pattern')::text);

-- name: KardexOpening :one
SELECT COALESCE(sum(qty), 0)::numeric(14,3) FROM stock_movements
WHERE variant_id = $1 AND bodega_id = ANY(sqlc.arg('bodega_ids')::uuid[]) AND at < sqlc.arg('since')::timestamptz;

-- name: KardexRows :many
SELECT m.id, m.at, m.kind, m.bodega_id, b.code AS bodega_code, m.qty, m.unit_cost, m.ref_type, m.ref_id, m.user_id
FROM stock_movements m JOIN bodegas b ON b.id = m.bodega_id
WHERE m.variant_id = $1 AND m.bodega_id = ANY(sqlc.arg('bodega_ids')::uuid[])
  AND m.at >= sqlc.arg('since')::timestamptz AND m.at < sqlc.arg('until')::timestamptz
ORDER BY m.at, m.id
LIMIT sqlc.arg('lim');

-- name: ValuationRows :many
-- Stock and cost reconstructed from the ledger as of a cutoff instant.
-- In-transit quantities belong to the destination of their transfer.
WITH m AS (
    SELECT * FROM stock_movements WHERE at < sqlc.arg('cutoff')::timestamptz
), cost AS (
    SELECT DISTINCT ON (variant_id) variant_id, avg_cost_after FROM m ORDER BY variant_id, at DESC, id DESC
), onhand AS (
    SELECT bodega_id, variant_id, sum(qty) AS qty FROM m GROUP BY bodega_id, variant_id
), transit AS (
    SELECT t.to_bodega_id AS bodega_id, m.variant_id, -sum(m.qty) AS qty
    FROM m JOIN transfers t ON t.id = m.ref_id
    WHERE m.ref_type = 'traslado'
    GROUP BY t.to_bodega_id, m.variant_id
), k AS (
    SELECT bodega_id, variant_id FROM onhand UNION SELECT bodega_id, variant_id FROM transit
)
SELECT k.bodega_id, b.code AS bodega_code, c.code AS category_code, c.name AS category_name,
       COALESCE(o.qty, 0)::numeric(14,3) AS on_hand, COALESCE(tr.qty, 0)::numeric(14,3) AS in_transit,
       COALESCE(cost.avg_cost_after, 0)::numeric(18,4) AS avg_cost
FROM k
JOIN bodegas b ON b.id = k.bodega_id
JOIN variants v ON v.id = k.variant_id
JOIN products p ON p.id = v.product_id
JOIN categories c ON c.id = p.category_id
LEFT JOIN onhand o ON o.bodega_id = k.bodega_id AND o.variant_id = k.variant_id
LEFT JOIN transit tr ON tr.bodega_id = k.bodega_id AND tr.variant_id = k.variant_id
LEFT JOIN cost ON cost.variant_id = k.variant_id
WHERE k.bodega_id = ANY(sqlc.arg('bodega_ids')::uuid[]);
