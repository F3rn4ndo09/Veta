// Package users administers user accounts. Every write is audited in the same
// transaction.
package users

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/password"
	"github.com/f3rn4ndo09/veta/internal/platform/users/dbq"
)

var (
	ErrNotFound   = errors.New("users: not found")
	ErrEmailTaken = errors.New("users: email already registered")
)

// User is a stored account. Secret fields never reach JSON or the audit log.
type User struct {
	ID           uuid.UUID  `json:"id"`
	Email        string     `json:"email"`
	FullName     string     `json:"full_name"`
	PasswordHash string     `json:"-" audit:"-"`
	Active       bool       `json:"active"`
	TOTPSecret   []byte     `json:"-" audit:"-"`
	TOTPEnabled  bool       `json:"totp_enabled"`
	FailedLogins int        `json:"failed_logins"`
	LockedUntil  *time.Time `json:"locked_until"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// CreateInput is the data needed to create a user; Password is plaintext.
type CreateInput struct {
	Email    string
	FullName string
	Password string
}

// NormalizeEmail trims spaces and lowercases s.
func NormalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// Service implements user administration.
type Service struct{ pool *pgxpool.Pool }

// NewService returns a Service backed by pool.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Pool returns the underlying pool.
func (s *Service) Pool() *pgxpool.Pool { return s.pool }

func fromRow(r dbq.User) User {
	u := User{
		ID: r.ID, Email: r.Email, FullName: r.FullName, PasswordHash: r.PasswordHash,
		Active: r.Active, TOTPSecret: r.TotpSecret, TOTPEnabled: r.TotpEnabled,
		FailedLogins: int(r.FailedLogins), CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if r.LockedUntil.Valid {
		t := r.LockedUntil.Time
		u.LockedUntil = &t
	}
	return u
}

// Create validates the input, hashes the password and inserts the user.
func (s *Service) Create(ctx context.Context, in CreateInput) (User, error) {
	email := NormalizeEmail(in.Email)
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
		return User{}, errors.New("correo inválido")
	}
	name := strings.TrimSpace(in.FullName)
	if name == "" {
		return User{}, errors.New("el nombre es obligatorio")
	}
	if err := password.ValidatePasswordPolicy(in.Password, email); err != nil {
		return User{}, err
	}
	hash, err := password.HashPassword(in.Password)
	if err != nil {
		return User{}, err
	}
	var out User
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		row, err := dbq.New(tx).CreateUser(ctx, dbq.CreateUserParams{Email: email, FullName: name, PasswordHash: hash})
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "users_email_key" {
				return ErrEmailTaken
			}
			return fmt.Errorf("users: create: %w", err)
		}
		out = fromRow(row)
		return audit.Record(ctx, tx, audit.Entry{Action: "user.create", Entity: "user", EntityID: out.ID.String(), After: out})
	})
	if err != nil {
		return User{}, err
	}
	return out, nil
}

// Get returns the user with the given id.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (User, error) {
	row, err := dbq.New(s.pool).GetUser(ctx, id)
	return one(row, err)
}

// GetByEmail returns the user whose (normalized) email matches.
func (s *Service) GetByEmail(ctx context.Context, email string) (User, error) {
	row, err := dbq.New(s.pool).GetUserByEmail(ctx, NormalizeEmail(email))
	return one(row, err)
}

func one(row dbq.User, err error) (User, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("users: query: %w", err)
	}
	return fromRow(row), nil
}

// List returns users matching q (email or name substring), plus the total
// match count. limit defaults to 50 and is capped at 200.
func (s *Service) List(ctx context.Context, q string, limit, offset int) ([]User, int, error) {
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)
	offset = max(offset, 0)
	q = strings.TrimSpace(q)
	qr := dbq.New(s.pool)
	total, err := qr.CountUsers(ctx, q)
	if err != nil {
		return nil, 0, fmt.Errorf("users: count: %w", err)
	}
	rows, err := qr.ListUsers(ctx, dbq.ListUsersParams{Q: q, Lim: int32(limit), Off: int32(offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("users: list: %w", err)
	}
	out := make([]User, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, int(total), nil
}

// SetActive activates or deactivates a user.
func (s *Service) SetActive(ctx context.Context, id uuid.UUID, active bool) error {
	return s.update(ctx, id, "user.set_active", func(q *dbq.Queries) (dbq.User, error) {
		return q.SetUserActive(ctx, dbq.SetUserActiveParams{ID: id, Active: active})
	})
}

// SetPassword validates and replaces the user's password, clearing any lockout.
func (s *Service) SetPassword(ctx context.Context, id uuid.UUID, pw string) error {
	cur, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := password.ValidatePasswordPolicy(pw, cur.Email); err != nil {
		return err
	}
	hash, err := password.HashPassword(pw)
	if err != nil {
		return err
	}
	return s.update(ctx, id, "user.set_password", func(q *dbq.Queries) (dbq.User, error) {
		return q.SetUserPassword(ctx, dbq.SetUserPasswordParams{ID: id, PasswordHash: hash})
	})
}

// update locks the row, applies fn and audits the before/after states.
func (s *Service) update(ctx context.Context, id uuid.UUID, action string, fn func(*dbq.Queries) (dbq.User, error)) error {
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		before, err := q.GetUserForUpdate(ctx, id)
		if err != nil {
			_, err = one(before, err)
			return err
		}
		after, err := fn(q)
		if err != nil {
			return fmt.Errorf("users: %s: %w", action, err)
		}
		return audit.Record(ctx, tx, audit.Entry{
			Action: action, Entity: "user", EntityID: id.String(), Before: fromRow(before), After: fromRow(after),
		})
	})
}
