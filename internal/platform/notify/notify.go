// Package notify stores the in-portal notices shown in the header bell.
// Notices are written inside the transaction of the change that causes
// them, so they commit or roll back with it.
package notify

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/notify/dbq"
)

// ErrNotFound is returned for a notification that is not the user's.
var ErrNotFound = errors.New("notify: not found")

// Notice is the content of a notification.
type Notice struct {
	Kind, Title, Body string
	// Link is an internal route such as /mesa-de-ayuda/TIC-2026-0001.
	Link string
}

// Notification is a stored notice of one user.
type Notification struct {
	ID        int64      `json:"id"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Link      string     `json:"link"`
	ReadAt    *time.Time `json:"read_at"`
	CreatedAt time.Time  `json:"created_at"`
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// Send notifies each recipient once, skipping the actor of the change.
func Send(ctx context.Context, tx pgx.Tx, actor uuid.UUID, to []uuid.UUID, n Notice) error {
	if !strings.HasPrefix(n.Link, "/") || strings.HasPrefix(n.Link, "//") {
		return fmt.Errorf("notify: link %q is not an internal route", n.Link)
	}
	q := dbq.New(tx)
	seen := map[uuid.UUID]bool{actor: true, uuid.Nil: true}
	for _, u := range to {
		if seen[u] {
			continue
		}
		seen[u] = true
		if err := q.InsertNotification(ctx, dbq.InsertNotificationParams{
			UserID: u, Kind: n.Kind, Title: clip(n.Title, 150), Body: clip(n.Body, 300), Link: n.Link,
		}); err != nil {
			return fmt.Errorf("notify: insert: %w", err)
		}
	}
	return nil
}

// Service reads and updates a user's notifications.
type Service struct{ pool *pgxpool.Pool }

// NewService returns the notifications service.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

func ts(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

// List returns the latest notifications of user (at most limit, 1–50) and
// the number of unread ones.
func (s *Service) List(ctx context.Context, user uuid.UUID, unreadOnly bool, limit int) ([]Notification, int, error) {
	limit = min(max(limit, 1), 50)
	q := dbq.New(s.pool)
	rows, err := q.ListNotifications(ctx, dbq.ListNotificationsParams{UserID: user, Limit: int32(limit), UnreadOnly: unreadOnly})
	if err != nil {
		return nil, 0, fmt.Errorf("notify: list: %w", err)
	}
	unread, err := q.CountUnread(ctx, user)
	if err != nil {
		return nil, 0, fmt.Errorf("notify: count: %w", err)
	}
	out := make([]Notification, len(rows))
	for i, r := range rows {
		out[i] = Notification{ID: r.ID, Kind: r.Kind, Title: r.Title, Body: r.Body, Link: r.Link, ReadAt: ts(r.ReadAt), CreatedAt: r.CreatedAt.Time}
	}
	return out, int(unread), nil
}

// MarkRead marks one of user's notifications as read.
func (s *Service) MarkRead(ctx context.Context, user uuid.UUID, id int64) error {
	n, err := dbq.New(s.pool).MarkRead(ctx, dbq.MarkReadParams{ID: id, UserID: user})
	if err != nil {
		return fmt.Errorf("notify: mark read: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkAllRead marks every unread notification of user as read.
func (s *Service) MarkAllRead(ctx context.Context, user uuid.UUID) error {
	if err := dbq.New(s.pool).MarkAllRead(ctx, user); err != nil {
		return fmt.Errorf("notify: mark all read: %w", err)
	}
	return nil
}

// Purge deletes notifications read before the given time.
func (s *Service) Purge(ctx context.Context, before time.Time) (int64, error) {
	n, err := dbq.New(s.pool).PurgeRead(ctx, pgtype.Timestamptz{Time: before, Valid: true})
	if err != nil {
		return 0, fmt.Errorf("notify: purge: %w", err)
	}
	return n, nil
}

func parseID(s string) (int64, bool) {
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0
}
