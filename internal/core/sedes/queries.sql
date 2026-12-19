-- name: ListSedes :many
SELECT * FROM sedes
WHERE active OR sqlc.arg('include_inactive')::boolean
ORDER BY code;

-- name: GetSede :one
SELECT * FROM sedes WHERE id = $1;

-- name: GetSedeForUpdate :one
SELECT * FROM sedes WHERE id = $1 FOR UPDATE;

-- name: InsertSede :one
INSERT INTO sedes (code, name, municipio_dane, address, phone)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: UpdateSede :one
UPDATE sedes
SET name = $2, municipio_dane = $3, address = $4, phone = $5, active = $6
WHERE id = $1
RETURNING *;
