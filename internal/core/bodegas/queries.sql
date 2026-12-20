-- name: ListBodegas :many
SELECT b.*, s.code AS sede_code
FROM bodegas b JOIN sedes s ON s.id = b.sede_id
WHERE b.active OR sqlc.arg('include_inactive')::boolean
ORDER BY b.code;

-- name: GetBodega :one
SELECT b.*, s.code AS sede_code
FROM bodegas b JOIN sedes s ON s.id = b.sede_id
WHERE b.id = $1;

-- name: LockBodega :one
SELECT id FROM bodegas WHERE id = $1 FOR UPDATE;

-- name: GetSedeActive :one
SELECT active FROM sedes WHERE id = $1;

-- name: InsertBodega :one
INSERT INTO bodegas (code, name, sede_id)
VALUES ($1, $2, $3)
RETURNING id;

-- name: UpdateBodega :exec
UPDATE bodegas SET name = $2, active = $3 WHERE id = $1;
