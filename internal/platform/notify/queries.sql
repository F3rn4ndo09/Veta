-- name: InsertNotification :exec
INSERT INTO notifications (user_id, kind, title, body, link) VALUES ($1, $2, $3, $4, $5);

-- name: ListNotifications :many
SELECT id, kind, title, body, link, read_at, created_at
FROM notifications
WHERE user_id = $1 AND (NOT sqlc.arg(unread_only)::boolean OR read_at IS NULL)
ORDER BY created_at DESC, id DESC
LIMIT $2;

-- name: CountUnread :one
SELECT count(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL;

-- name: MarkRead :execrows
UPDATE notifications SET read_at = coalesce(read_at, now()) WHERE id = $1 AND user_id = $2;

-- name: MarkAllRead :exec
UPDATE notifications SET read_at = now() WHERE user_id = $1 AND read_at IS NULL;

-- name: PurgeRead :execrows
DELETE FROM notifications WHERE read_at IS NOT NULL AND read_at < $1;
