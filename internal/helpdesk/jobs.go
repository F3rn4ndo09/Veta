package helpdesk

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/notify"
)

// MarkOverdue notifies once about each ticket that just became overdue and
// records an "overdue" event. It returns how many tickets it marked.
func (s *Service) MarkOverdue(ctx context.Context) (int, error) {
	now := s.now()
	n := 0
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT t.id, t.code, t.title, t.assignee_id FROM helpdesk_tickets t
			WHERE t.overdue_notified_at IS NULL AND `+overdueSQL+` FOR UPDATE SKIP LOCKED`, now)
		if err != nil {
			return fmt.Errorf("helpdesk: overdue query: %w", err)
		}
		type due struct {
			id          uuid.UUID
			code, title string
			assignee    *uuid.UUID
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
			var d due
			return d, r.Scan(&d.id, &d.code, &d.title, &d.assignee)
		})
		if err != nil {
			return fmt.Errorf("helpdesk: overdue scan: %w", err)
		}
		attenders, err := attenderIDs(ctx, tx)
		if err != nil {
			return err
		}
		for _, d := range list {
			if _, err := tx.Exec(ctx, `UPDATE helpdesk_tickets SET overdue_notified_at = $2 WHERE id = $1`, d.id, now); err != nil {
				return fmt.Errorf("helpdesk: overdue mark: %w", err)
			}
			if err := event(ctx, tx, d.id, nil, now, "overdue", "", "", ""); err != nil {
				return err
			}
			to := attenders
			if d.assignee != nil {
				to = []uuid.UUID{*d.assignee}
			}
			if err := notify.Send(ctx, tx, uuid.Nil, to, notify.Notice{Kind: "helpdesk.overdue", Title: d.code + " está vencido", Body: d.title, Link: link(d.code)}); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// AutoClose closes the tickets resolved more than after ago.
func (s *Service) AutoClose(ctx context.Context, after time.Duration) (int, error) {
	now := s.now()
	n := 0
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE helpdesk_tickets SET status = 'cerrado', closed_at = $1, updated_at = $1
			WHERE status = 'resuelto' AND resolved_at < $2 RETURNING id, code, title, requester_id`, now, now.Add(-after))
		if err != nil {
			return fmt.Errorf("helpdesk: autoclose: %w", err)
		}
		type closed struct {
			id          uuid.UUID
			code, title string
			requester   uuid.UUID
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (closed, error) {
			var c closed
			return c, r.Scan(&c.id, &c.code, &c.title, &c.requester)
		})
		if err != nil {
			return fmt.Errorf("helpdesk: autoclose scan: %w", err)
		}
		for _, c := range list {
			if err := event(ctx, tx, c.id, nil, now, "status", StatusResolved, StatusClosed, "Cierre automático"); err != nil {
				return err
			}
			if err := notify.Send(ctx, tx, uuid.Nil, []uuid.UUID{c.requester}, notify.Notice{Kind: "helpdesk.status", Title: c.code + ": cerrado", Body: c.title, Link: link(c.code)}); err != nil {
				return err
			}
			if err := audit.Record(ctx, tx, audit.Entry{Action: "helpdesk.ticket.status", Entity: "helpdesk_ticket", EntityID: c.code,
				Before: map[string]any{"status": StatusResolved}, After: map[string]any{"status": StatusClosed, "auto": true}}); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}
