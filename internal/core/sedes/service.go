// Package sedes administers the company's sites (sedes). Every write is
// audited in the same transaction.
package sedes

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
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/core/sedes/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
)

var (
	ErrNotFound = errors.New("sedes: not found")
	// ErrCodeTaken is returned when the code is already registered.
	ErrCodeTaken = errors.New("sedes: code already registered")
)

// ValidationError names the offending field; Message is safe to show (Spanish).
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "sedes: invalid " + e.Field + ": " + e.Message }

var (
	codeRe  = regexp.MustCompile(`^[A-Z]{3}$`)
	daneRe  = regexp.MustCompile(`^[0-9]{5}$`)
	phoneRe = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
)

// Sede is a stored site.
type Sede struct {
	ID            uuid.UUID `json:"id"`
	Code          string    `json:"code"`
	Name          string    `json:"name"`
	MunicipioDane string    `json:"municipio_dane"`
	Address       string    `json:"address"`
	Phone         *string   `json:"phone"`
	Active        bool      `json:"active"`
}

// CreateInput holds the fields of a new sede. Phone is optional.
type CreateInput struct {
	Code          string
	Name          string
	MunicipioDane string
	Address       string
	Phone         string
}

// UpdateInput holds the fields to change; nil fields stay as they are. The
// code is immutable. An empty Phone clears it.
type UpdateInput struct {
	Name          *string
	MunicipioDane *string
	Address       *string
	Phone         *string
	Active        *bool
}

// Service reads and writes sedes.
type Service struct{ pool *pgxpool.Pool }

// NewService returns a Service backed by pool.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

func toSede(r dbq.Sede) Sede {
	s := Sede{ID: r.ID, Code: r.Code, Name: r.Name, MunicipioDane: r.MunicipioDane, Address: r.Address, Active: r.Active}
	if r.Phone.Valid {
		p := r.Phone.String
		s.Phone = &p
	}
	return s
}

func one(r dbq.Sede, err error) (Sede, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Sede{}, ErrNotFound
	}
	if err != nil {
		return Sede{}, fmt.Errorf("sedes: %w", err)
	}
	return toSede(r), nil
}

// List returns the sedes ordered by code; inactive ones only on request.
func (s *Service) List(ctx context.Context, includeInactive bool) ([]Sede, error) {
	rows, err := dbq.New(s.pool).ListSedes(ctx, includeInactive)
	if err != nil {
		return nil, fmt.Errorf("sedes: list: %w", err)
	}
	out := make([]Sede, len(rows))
	for i, r := range rows {
		out[i] = toSede(r)
	}
	return out, nil
}

// Get returns one sede, active or not.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Sede, error) {
	return one(dbq.New(s.pool).GetSede(ctx, id))
}

func bad(field, msg string) error { return &ValidationError{Field: field, Message: msg} }

func validName(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" || utf8.RuneCountInString(v) > 120 {
		return "", bad("name", "El nombre es obligatorio (máximo 120 caracteres)")
	}
	return v, nil
}

func validDane(v string) (string, error) {
	if !daneRe.MatchString(v) {
		return "", bad("municipio_dane", "El municipio DANE debe tener exactamente 5 dígitos")
	}
	return v, nil
}

func validAddress(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" || utf8.RuneCountInString(v) > 200 {
		return "", bad("address", "La dirección es obligatoria (máximo 200 caracteres)")
	}
	return v, nil
}

// validPhone returns the text to store; an empty phone is stored as NULL.
func validPhone(v string) (pgtype.Text, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return pgtype.Text{}, nil
	}
	if !phoneRe.MatchString(v) {
		return pgtype.Text{}, bad("phone", "El teléfono debe tener formato internacional, por ejemplo +573001234567")
	}
	return pgtype.Text{String: v, Valid: true}, nil
}

// Create validates and stores a sede.
func (s *Service) Create(ctx context.Context, in CreateInput) (Sede, error) {
	if !codeRe.MatchString(in.Code) {
		return Sede{}, bad("code", "El código debe tener exactamente 3 letras mayúsculas")
	}
	name, err := validName(in.Name)
	if err != nil {
		return Sede{}, err
	}
	dane, err := validDane(in.MunicipioDane)
	if err != nil {
		return Sede{}, err
	}
	addr, err := validAddress(in.Address)
	if err != nil {
		return Sede{}, err
	}
	phone, err := validPhone(in.Phone)
	if err != nil {
		return Sede{}, err
	}
	var out Sede
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		row, err := dbq.New(tx).InsertSede(ctx, dbq.InsertSedeParams{
			Code: in.Code, Name: name, MunicipioDane: dane, Address: addr, Phone: phone,
		})
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "sedes_code_key" {
				return ErrCodeTaken
			}
			return fmt.Errorf("sedes: insert: %w", err)
		}
		out = toSede(row)
		return audit.Record(ctx, tx, audit.Entry{
			Action: "sede.create", Entity: "sede", EntityID: out.ID.String(), After: out,
		})
	})
	if err != nil {
		return Sede{}, err
	}
	return out, nil
}

// Update applies the non-nil fields of in. A change that alters nothing is
// not written nor audited.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (Sede, error) {
	var out Sede
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cur, err := one(q.GetSedeForUpdate(ctx, id))
		if err != nil {
			return err
		}
		next := cur
		if in.Name != nil {
			if next.Name, err = validName(*in.Name); err != nil {
				return err
			}
		}
		if in.MunicipioDane != nil {
			if next.MunicipioDane, err = validDane(*in.MunicipioDane); err != nil {
				return err
			}
		}
		if in.Address != nil {
			if next.Address, err = validAddress(*in.Address); err != nil {
				return err
			}
		}
		if in.Phone != nil {
			p, err := validPhone(*in.Phone)
			if err != nil {
				return err
			}
			next.Phone = nil
			if p.Valid {
				next.Phone = &p.String
			}
		}
		if in.Active != nil {
			next.Active = *in.Active
		}
		if equal(cur, next) {
			out = cur
			return nil
		}
		var phone pgtype.Text
		if next.Phone != nil {
			phone = pgtype.Text{String: *next.Phone, Valid: true}
		}
		row, err := q.UpdateSede(ctx, dbq.UpdateSedeParams{
			ID: id, Name: next.Name, MunicipioDane: next.MunicipioDane, Address: next.Address, Phone: phone, Active: next.Active,
		})
		if err != nil {
			return fmt.Errorf("sedes: update: %w", err)
		}
		out = toSede(row)
		return audit.Record(ctx, tx, audit.Entry{
			Action: "sede.update", Entity: "sede", EntityID: id.String(), Before: cur, After: out,
		})
	})
	if err != nil {
		return Sede{}, err
	}
	return out, nil
}

func equal(a, b Sede) bool {
	if (a.Phone == nil) != (b.Phone == nil) || (a.Phone != nil && *a.Phone != *b.Phone) {
		return false
	}
	return a.Name == b.Name && a.MunicipioDane == b.MunicipioDane && a.Address == b.Address && a.Active == b.Active
}
