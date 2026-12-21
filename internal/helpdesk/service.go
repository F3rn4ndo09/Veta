package helpdesk

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/settings"
)

// Permission keys (kept in sync with the rbac catalog by a test in cmd/veta).
const (
	PermAtender    = "servicio.mesa.atender"
	PermConfigurar = "servicio.mesa.configurar"
)

// Statuses and priorities.
const (
	StatusOpen     = "abierto"
	StatusWorking  = "en_proceso"
	StatusWaiting  = "en_espera"
	StatusResolved = "resuelto"
	StatusClosed   = "cerrado"
	StatusCanceled = "cancelado"
)

// Priorities in ascending order.
var Priorities = []string{"baja", "media", "alta", "critica"}

// ReopenWindow is how long after resolution the requester may reopen, and
// after which the worker closes the ticket.
const ReopenWindow = 7 * 24 * time.Hour

// MaxAttachments is the most images per ticket or comment.
const MaxAttachments = 5

// Errors returned by the service.
var (
	ErrNotFound  = errors.New("helpdesk: not found")
	ErrForbidden = errors.New("helpdesk: forbidden")
	ErrConflict  = errors.New("helpdesk: not allowed in the current state")
)

// ValidationError reports an invalid field.
type ValidationError struct{ Field, Message string }

func (e *ValidationError) Error() string { return "helpdesk: invalid " + e.Field + ": " + e.Message }

func bad(field, msg string) error { return &ValidationError{Field: field, Message: msg} }

// Viewer is who acts or reads: Attender holds servicio.mesa.atender.
type Viewer struct {
	ID       uuid.UUID
	Attender bool
}

// Person is a user reference.
type Person struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// Ref is a named reference (category, sede).
type Ref struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// Category is a ticket category.
type Category struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Active      bool       `json:"active"`
	Sort        int        `json:"sort"`
	OwnerRoleID *uuid.UUID `json:"owner_role_id"`
}

// SLA is the response and resolution time of a priority.
type SLA struct {
	Priority          string `json:"priority"`
	ResponseMinutes   int    `json:"response_minutes"`
	ResolutionMinutes int    `json:"resolution_minutes"`
	Always            bool   `json:"always"`
}

// Service is the help desk.
type Service struct {
	pool     *pgxpool.Pool
	settings *settings.Service
	now      func() time.Time
}

// NewService returns the help desk service.
func NewService(pool *pgxpool.Pool, s *settings.Service) *Service {
	return &Service{pool: pool, settings: s, now: time.Now}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func validPriority(p string) bool {
	for _, v := range Priorities {
		if v == p {
			return true
		}
	}
	return false
}

// Categories lists the categories by sort order.
func (s *Service) Categories(ctx context.Context, includeInactive bool) ([]Category, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, active, sort, owner_role_id FROM helpdesk_categories
		WHERE active OR $1 ORDER BY sort, name`, includeInactive)
	if err != nil {
		return nil, fmt.Errorf("helpdesk: categories: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Category, error) {
		var c Category
		return c, r.Scan(&c.ID, &c.Name, &c.Active, &c.Sort, &c.OwnerRoleID)
	})
}

// SaveCategory creates (zero ID) or updates a category.
func (s *Service) SaveCategory(ctx context.Context, c Category) (Category, error) {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || len([]rune(c.Name)) > 80 {
		return c, bad("name", "El nombre es obligatorio (máximo 80 caracteres)")
	}
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var before *Category
		if c.ID == uuid.Nil {
			err := tx.QueryRow(ctx, `INSERT INTO helpdesk_categories (name, active, sort, owner_role_id)
				VALUES ($1, $2, $3, $4) RETURNING id`, c.Name, c.Active, c.Sort, c.OwnerRoleID).Scan(&c.ID)
			if err != nil {
				return err
			}
		} else {
			var b Category
			err := tx.QueryRow(ctx, `SELECT id, name, active, sort, owner_role_id FROM helpdesk_categories WHERE id = $1 FOR UPDATE`, c.ID).
				Scan(&b.ID, &b.Name, &b.Active, &b.Sort, &b.OwnerRoleID)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			before = &b
			if _, err := tx.Exec(ctx, `UPDATE helpdesk_categories SET name = $2, active = $3, sort = $4, owner_role_id = $5 WHERE id = $1`,
				c.ID, c.Name, c.Active, c.Sort, c.OwnerRoleID); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "helpdesk.category.saved", Entity: "helpdesk_category", EntityID: c.ID.String(), Before: before, After: c})
	})
	if isUnique(err) {
		return c, bad("name", "Ya existe una categoría activa con ese nombre")
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		err = fmt.Errorf("helpdesk: save category: %w", err)
	}
	return c, err
}

// SLAs returns the SLA of every priority in ascending order.
func (s *Service) SLAs(ctx context.Context) ([]SLA, error) {
	rows, err := s.pool.Query(ctx, `SELECT priority, response_minutes, resolution_minutes, always FROM helpdesk_sla
		ORDER BY array_position(ARRAY['baja','media','alta','critica'], priority)`)
	if err != nil {
		return nil, fmt.Errorf("helpdesk: sla: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (SLA, error) {
		var v SLA
		return v, r.Scan(&v.Priority, &v.ResponseMinutes, &v.ResolutionMinutes, &v.Always)
	})
}

// PutSLA changes the SLA of one priority; open tickets keep their due dates.
func (s *Service) PutSLA(ctx context.Context, v SLA) error {
	if !validPriority(v.Priority) {
		return ErrNotFound
	}
	if v.ResponseMinutes < 1 || v.ResolutionMinutes < v.ResponseMinutes || v.ResolutionMinutes > 60*24*90 {
		return bad("minutes", "La respuesta debe ser mayor que cero y no superar la solución (máximo 90 días)")
	}
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var b SLA
		if err := tx.QueryRow(ctx, `SELECT priority, response_minutes, resolution_minutes, always FROM helpdesk_sla WHERE priority = $1 FOR UPDATE`, v.Priority).
			Scan(&b.Priority, &b.ResponseMinutes, &b.ResolutionMinutes, &b.Always); err != nil {
			return fmt.Errorf("helpdesk: get sla: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE helpdesk_sla SET response_minutes = $2, resolution_minutes = $3, always = $4 WHERE priority = $1`,
			v.Priority, v.ResponseMinutes, v.ResolutionMinutes, v.Always); err != nil {
			return fmt.Errorf("helpdesk: put sla: %w", err)
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "helpdesk.sla.updated", Entity: "helpdesk_sla", EntityID: v.Priority, Before: b, After: v})
	})
}

func (s *Service) sla(ctx context.Context, q db.Conn, priority string) (SLA, error) {
	var v SLA
	err := q.QueryRow(ctx, `SELECT priority, response_minutes, resolution_minutes, always FROM helpdesk_sla WHERE priority = $1`, priority).
		Scan(&v.Priority, &v.ResponseMinutes, &v.ResolutionMinutes, &v.Always)
	if err != nil {
		return v, fmt.Errorf("helpdesk: sla %s: %w", priority, err)
	}
	return v, nil
}

// dues computes the response and resolution due dates from start. The
// schedule is read by the caller before its transaction (reading it inside
// would take a second pool connection per transaction).
func (s *Service) dues(ctx context.Context, q db.Conn, priority string, start time.Time, sched settings.Schedule) (time.Time, time.Time, error) {
	v, err := s.sla(ctx, q, priority)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return Due(start, v.ResponseMinutes, v.Always, sched), Due(start, v.ResolutionMinutes, v.Always, sched), nil
}

const attendersSQL = `
	SELECT DISTINCT u.id FROM users u
	JOIN user_roles ur ON ur.user_id = u.id
	JOIN roles r ON r.id = ur.role_id
	LEFT JOIN role_permissions rp ON rp.role_id = r.id AND rp.permission = 'servicio.mesa.atender'
	WHERE u.active AND (r.key = 'admin_sistema' OR rp.permission IS NOT NULL)`

// Attenders lists the active users who can attend tickets.
func (s *Service) Attenders(ctx context.Context) ([]Person, error) {
	rows, err := s.pool.Query(ctx, `SELECT u.id, u.full_name FROM users u WHERE u.id IN (`+attendersSQL+`) ORDER BY u.full_name`)
	if err != nil {
		return nil, fmt.Errorf("helpdesk: attenders: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Person, error) {
		var p Person
		return p, r.Scan(&p.ID, &p.Name)
	})
}

func attenderIDs(ctx context.Context, q db.Conn) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, attendersSQL)
	if err != nil {
		return nil, fmt.Errorf("helpdesk: attender ids: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// IsAttender reports whether user is an active attender.
func (s *Service) IsAttender(ctx context.Context, user uuid.UUID) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (`+attendersSQL+` AND u.id = $1)`, user).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("helpdesk: is attender: %w", err)
	}
	return ok, nil
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func isFK(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23503"
}
