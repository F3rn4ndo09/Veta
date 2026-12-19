-- name: InsertTercero :one
INSERT INTO terceros (
    doc_type, doc_number, dv, person_type, first_name, middle_name, last_name, second_last_name,
    business_name, trade_name, tax_responsibilities, tax_regime, municipio_dane, address,
    email, invoice_email, phone, mobile, is_customer, is_supplier, is_employee
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)
RETURNING *;

-- name: GetTercero :one
SELECT * FROM terceros WHERE id = $1;

-- name: GetTerceroForUpdate :one
SELECT * FROM terceros WHERE id = $1 FOR UPDATE;

-- name: UpdateTercero :one
UPDATE terceros SET
    doc_type = $2, doc_number = $3, dv = $4, person_type = $5, first_name = $6, middle_name = $7,
    last_name = $8, second_last_name = $9, business_name = $10, trade_name = $11,
    tax_responsibilities = $12, tax_regime = $13, municipio_dane = $14, address = $15,
    email = $16, invoice_email = $17, phone = $18, mobile = $19, is_customer = $20,
    is_supplier = $21, is_employee = $22, active = $23, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: SearchTerceros :many
-- name_pattern is an already escaped LIKE pattern ('' = no text filter);
-- doc_prefix is a normalized document prefix ('' = none).
SELECT * FROM terceros
WHERE (active OR sqlc.arg('include_inactive')::boolean)
  AND (sqlc.narg('is_customer')::boolean IS NULL OR is_customer = sqlc.narg('is_customer'))
  AND (sqlc.narg('is_supplier')::boolean IS NULL OR is_supplier = sqlc.narg('is_supplier'))
  AND (sqlc.narg('is_employee')::boolean IS NULL OR is_employee = sqlc.narg('is_employee'))
  AND (sqlc.arg('name_pattern')::text = ''
       OR display_name ILIKE sqlc.arg('name_pattern')::text
       OR trade_name ILIKE sqlc.arg('name_pattern')::text
       OR (sqlc.arg('doc_prefix')::text <> '' AND doc_number LIKE sqlc.arg('doc_prefix')::text || '%'))
ORDER BY display_name, id
LIMIT sqlc.arg('lim') OFFSET sqlc.arg('off');

-- name: CountTerceros :one
SELECT count(*) FROM terceros
WHERE (active OR sqlc.arg('include_inactive')::boolean)
  AND (sqlc.narg('is_customer')::boolean IS NULL OR is_customer = sqlc.narg('is_customer'))
  AND (sqlc.narg('is_supplier')::boolean IS NULL OR is_supplier = sqlc.narg('is_supplier'))
  AND (sqlc.narg('is_employee')::boolean IS NULL OR is_employee = sqlc.narg('is_employee'))
  AND (sqlc.arg('name_pattern')::text = ''
       OR display_name ILIKE sqlc.arg('name_pattern')::text
       OR trade_name ILIKE sqlc.arg('name_pattern')::text
       OR (sqlc.arg('doc_prefix')::text <> '' AND doc_number LIKE sqlc.arg('doc_prefix')::text || '%'));

-- name: ExportTerceros :many
-- Keyset page for streaming exports, ordered like SearchTerceros.
SELECT * FROM terceros
WHERE (active OR sqlc.arg('include_inactive')::boolean)
  AND (sqlc.narg('is_customer')::boolean IS NULL OR is_customer = sqlc.narg('is_customer'))
  AND (sqlc.narg('is_supplier')::boolean IS NULL OR is_supplier = sqlc.narg('is_supplier'))
  AND (sqlc.narg('is_employee')::boolean IS NULL OR is_employee = sqlc.narg('is_employee'))
  AND (sqlc.arg('name_pattern')::text = ''
       OR display_name ILIKE sqlc.arg('name_pattern')::text
       OR trade_name ILIKE sqlc.arg('name_pattern')::text
       OR (sqlc.arg('doc_prefix')::text <> '' AND doc_number LIKE sqlc.arg('doc_prefix')::text || '%'))
  AND (display_name, id) > (sqlc.arg('after_name')::text, sqlc.arg('after_id')::uuid)
ORDER BY display_name, id
LIMIT sqlc.arg('lim');
