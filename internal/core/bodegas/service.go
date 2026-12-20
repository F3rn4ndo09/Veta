// Package bodegas administers the warehouses of each sede. Every write is
// audited in the same transaction.
package bodegas

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/core/bodegas/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
)

var (
	ErrNotFound = errors.New("bodegas: not found")
	// ErrCodeTaken is returned when the code is already registered.
	ErrCodeTaken = errors.New("bodegas: code already registered")
)

// ValidationError names the offending field; Message is safe to show (Spanish).
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "bodegas: invalid " + e.Field + ": " + e.Message }

var codeRe = regexp.MustCompile(`^[A-Z]{3}-[A-Z0-9]{2,10}$`)

// Bodega is a stored warehouse with the code of its sede.
type Bodega struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	SedeID   uuid.UUID `json:"sede_id"`
	SedeCode string    `json:"sede_code"`
	Active   bool      `json:"active"`
}

// CreateInput holds the fields of a new bodega.
type CreateInput struct {
	Code   string
	Name   string
	SedeID uuid.UUID
}

// UpdateInput holds the fields to change; nil fields stay as they are. The
// code and the sede are immutable: stock and its history belong to them.
type UpdateInput struct {
	Name   *string
	Active *bool
}

// StockChecker reports whether a bodega still holds stock, inside tx. The
// inventory package provides it; bodegas cannot import inventory.
type StockChecker interface {
	HasStock(ctx context.Context, tx pgx.Tx, bodegaID uuid.UUID) (bool, error)
}

// ErrHasStock is returned when deactivating a bodega that holds stock.
var ErrHasStock = errors.New("bodegas: bodega holds stock")

// Service reads and writes bodegas.
type Service struct {
	pool  *pgxpool.Pool
	stock StockChecker
}

// NewService returns a Service backed by pool.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// WithStockChecker makes deactivation refuse bodegas that hold stock.
func (s *Service) WithStockChecker(c StockChecker) *Service { s.stock = c; return s }

func bad(field, msg string) error { return &ValidationError{Field: field, Message: msg} }

// List returns the bodegas ordered by code; inactive ones only on request.
func (s *Service) List(ctx context.Context, includeInactive bool) ([]Bodega, error) {
	rows, err := dbq.New(s.pool).ListBodegas(ctx, includeInactive)
	if err != nil {
		return nil, fmt.Errorf("bodegas: list: %w", err)
	}
	out := make([]Bodega, len(rows))
	for i, r := range rows {
		out[i] = Bodega{ID: r.ID, Code: r.Code, Name: r.Name, SedeID: r.SedeID, SedeCode: r.SedeCode, Active: r.Active}
	}
	return out, nil
}

// Get returns one bodega, active or not.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Bodega, error) {
	return get(ctx, dbq.New(s.pool), id)
}

func get(ctx context.Context, q *dbq.Queries, id uuid.UUID) (Bodega, error) {
	r, err := q.GetBodega(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Bodega{}, ErrNotFound
	}
	if err != nil {
		return Bodega{}, fmt.Errorf("bodegas: get: %w", err)
	}
	return Bodega{ID: r.ID, Code: r.Code, Name: r.Name, SedeID: r.SedeID, SedeCode: r.SedeCode, Active: r.Active}, nil
}

func validName(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" || utf8.RuneCountInString(v) > 120 {
		return "", bad("name", "El nombre es obligatorio (máximo 120 caracteres)")
	}
	return v, nil
}

// Create validates and stores a bodega in an active sede.
func (s *Service) Create(ctx context.Context, in CreateInput) (Bodega, error) {
	if !codeRe.MatchString(in.Code) {
		return Bodega{}, bad("code", "El código debe tener la forma SED-XXXX: 3 letras de la sede, guion y de 2 a 10 letras o dígitos en mayúscula")
	}
	name, err := validName(in.Name)
	if err != nil {
		return Bodega{}, err
	}
	var out Bodega
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		active, err := q.GetSedeActive(ctx, in.SedeID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
			return bad("sede_id", "La sede no existe o está inactiva")
		}
		if err != nil {
			return fmt.Errorf("bodegas: sede: %w", err)
		}
		id, err := q.InsertBodega(ctx, dbq.InsertBodegaParams{Code: in.Code, Name: name, SedeID: in.SedeID})
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "bodegas_code_key" {
				return ErrCodeTaken
			}
			return fmt.Errorf("bodegas: insert: %w", err)
		}
		if out, err = get(ctx, q, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Action: "bodega.create", Entity: "bodega", EntityID: out.ID.String(), After: out,
		})
	})
	if err != nil {
		return Bodega{}, err
	}
	return out, nil
}

// Update applies the non-nil fields of in. A change that alters nothing is
// not written nor audited.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (Bodega, error) {
	var out Bodega
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if _, err := q.LockBodega(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("bodegas: lock: %w", err)
		}
		cur, err := get(ctx, q, id)
		if err != nil {
			return err
		}
		next := cur
		if in.Name != nil {
			if next.Name, err = validName(*in.Name); err != nil {
				return err
			}
		}
		if in.Active != nil {
			next.Active = *in.Active
		}
		if next == cur {
			out = cur
			return nil
		}
		if cur.Active && !next.Active && s.stock != nil {
			has, err := s.stock.HasStock(ctx, tx, id)
			if err != nil {
				return fmt.Errorf("bodegas: stock check: %w", err)
			}
			if has {
				return ErrHasStock
			}
		}
		if err := q.UpdateBodega(ctx, dbq.UpdateBodegaParams{ID: id, Name: next.Name, Active: next.Active}); err != nil {
			return fmt.Errorf("bodegas: update: %w", err)
		}
		out = next
		return audit.Record(ctx, tx, audit.Entry{
			Action: "bodega.update", Entity: "bodega", EntityID: id.String(), Before: cur, After: out,
		})
	})
	if err != nil {
		return Bodega{}, err
	}
	return out, nil
}
