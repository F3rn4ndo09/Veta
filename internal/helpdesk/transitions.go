package helpdesk

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/notify"
)

// who may make a transition.
type who int

const (
	attenderOnly who = iota
	requesterOrAttender
)

// transitions is the state machine: from → to → who. Anything missing is a
// conflict. resuelto → en_proceso is a reopening (within ReopenWindow).
var transitions = map[string]map[string]who{
	StatusOpen: {
		StatusWorking: attenderOnly, StatusWaiting: attenderOnly, StatusResolved: attenderOnly, StatusCanceled: requesterOrAttender,
	},
	StatusWorking: {
		StatusWaiting: attenderOnly, StatusResolved: attenderOnly, StatusCanceled: attenderOnly,
	},
	StatusWaiting: {
		StatusWorking: attenderOnly, StatusResolved: attenderOnly, StatusCanceled: attenderOnly,
	},
	StatusResolved: {
		StatusClosed: requesterOrAttender, StatusWorking: requesterOrAttender,
	},
}

var statusLabels = map[string]string{
	StatusOpen: "Abierto", StatusWorking: "En proceso", StatusWaiting: "En espera",
	StatusResolved: "Resuelto", StatusClosed: "Cerrado", StatusCanceled: "Cancelado",
}

// StatusInput is a status change; Solution is required to resolve and
// Reason to cancel.
type StatusInput struct {
	Status   string `json:"status"`
	Solution string `json:"solution"`
	Reason   string `json:"reason"`
}

// allowed checks whether v may move t to the status to, now.
func (s *Service) allowed(v Viewer, t Ticket, to string) error {
	w, ok := transitions[t.Status][to]
	if !ok {
		return ErrConflict
	}
	if w == attenderOnly && !v.Attender {
		return ErrForbidden
	}
	if w == requesterOrAttender && !v.Attender && v.ID != t.Requester.ID {
		return ErrForbidden
	}
	if t.Status == StatusResolved && to == StatusWorking && (t.ResolvedAt == nil || s.now().Sub(*t.ResolvedAt) > ReopenWindow) {
		return ErrConflict
	}
	return nil
}

// SetStatus moves the ticket to in.Status if the viewer may.
func (s *Service) SetStatus(ctx context.Context, v Viewer, code string, in StatusInput) error {
	if _, ok := statusLabels[in.Status]; !ok || in.Status == StatusOpen {
		return bad("status", "Estado inválido")
	}
	in.Solution, in.Reason = strings.TrimSpace(in.Solution), strings.TrimSpace(in.Reason)
	switch {
	case in.Status == StatusResolved && (in.Solution == "" || len([]rune(in.Solution)) > 5000):
		return bad("solution", "Describa la solución (máximo 5000 caracteres)")
	case in.Status == StatusCanceled && (in.Reason == "" || len([]rune(in.Reason)) > 500):
		return bad("reason", "Indique el motivo (máximo 500 caracteres)")
	}
	now := s.now()
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		t, err := s.lock(ctx, tx, v, code)
		if err != nil {
			return err
		}
		if err := s.allowed(v, t, in.Status); err != nil {
			return err
		}
		if err := applyStatus(ctx, tx, t, in, now); err != nil {
			return err
		}
		if err := firstResponse(ctx, tx, t, v.ID, now); err != nil {
			return err
		}
		reopen := t.Status == StatusResolved && in.Status == StatusWorking
		kind, note := "status", ""
		switch {
		case reopen:
			kind = "reopened"
		case in.Status == StatusResolved:
			note = in.Solution
		case in.Status == StatusCanceled:
			note = in.Reason
		}
		if err := event(ctx, tx, t.ID, &v.ID, now, kind, t.Status, in.Status, note); err != nil {
			return err
		}
		to := []uuid.UUID{t.Requester.ID}
		title := code + ": " + strings.ToLower(statusLabels[in.Status])
		if reopen {
			title = "Reabrieron " + code
			if t.Assignee != nil {
				to = []uuid.UUID{t.Assignee.ID}
			} else if to, err = attenderIDs(ctx, tx); err != nil {
				return err
			}
		}
		if err := notify.Send(ctx, tx, v.ID, to, notify.Notice{Kind: "helpdesk.status", Title: title, Body: t.Title, Link: link(code)}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "helpdesk.ticket.status", Entity: "helpdesk_ticket", EntityID: code,
			Before: map[string]any{"status": t.Status}, After: map[string]any{"status": in.Status, "solution": in.Solution, "reason": in.Reason}})
	})
}

// applyStatus writes the status and its timestamps. Leaving en_espera adds
// the paused time to paused_seconds and shifts the due dates by it.
func applyStatus(ctx context.Context, tx pgx.Tx, t Ticket, in StatusInput, now time.Time) error {
	var pausedSince *time.Time
	if err := tx.QueryRow(ctx, `SELECT paused_since FROM helpdesk_tickets WHERE id = $1`, t.ID).Scan(&pausedSince); err != nil {
		return fmt.Errorf("helpdesk: paused: %w", err)
	}
	if pausedSince != nil {
		secs := int(now.Sub(*pausedSince).Seconds())
		shift := fmt.Sprintf("%d seconds", secs)
		if _, err := tx.Exec(ctx, `UPDATE helpdesk_tickets SET paused_since = NULL, paused_seconds = paused_seconds + $2,
			response_due_at = response_due_at + $3::interval, resolution_due_at = resolution_due_at + $3::interval
			WHERE id = $1`, t.ID, secs, shift); err != nil {
			return fmt.Errorf("helpdesk: unpause: %w", err)
		}
	}
	var sql string
	args := []any{t.ID, in.Status, now}
	switch in.Status {
	case StatusWaiting:
		sql = `paused_since = $3`
	case StatusResolved:
		sql, args = `resolved_at = $3, solution = $4`, append(args, in.Solution)
	case StatusClosed:
		sql = `closed_at = $3`
	case StatusCanceled:
		sql, args = `canceled_at = $3, cancel_reason = $4`, append(args, in.Reason)
	case StatusWorking:
		sql = `resolved_at = NULL, reopen_count = reopen_count + CASE WHEN status = 'resuelto' THEN 1 ELSE 0 END`
	}
	if _, err := tx.Exec(ctx, `UPDATE helpdesk_tickets SET status = $2, updated_at = $3, `+sql+` WHERE id = $1`, args...); err != nil {
		return fmt.Errorf("helpdesk: status: %w", err)
	}
	return nil
}
