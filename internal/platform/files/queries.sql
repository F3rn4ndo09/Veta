-- name: GetFile :one
SELECT * FROM files WHERE sha256 = $1;

-- name: InsertFile :one
INSERT INTO files (sha256, content_type, size, original_name, width, height, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (sha256) DO UPDATE SET sha256 = EXCLUDED.sha256
RETURNING *;
