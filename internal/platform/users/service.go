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
	// ErrLastAdmin is returned when a change would leave no active user
	// holding the admin_sistema role.
	ErrLastAdmin = errors.New("users: last active administrator")
	// ErrUnknownRole is returned for a role reference that does not exist.
	ErrUnknownRole = errors.New("users: unknown role")
	// ErrInvalidInput marks validation failures whose message is safe to show
	// to the user (Spanish).
	ErrInvalidInput = errors.New("users: invalid input")
	// ErrInsufficientPrivilege is returned when the caller may not make the
	// change (privilege escalation rules).
	ErrInsufficientPrivilege = errors.New("users: insufficient privilege")
)

// User is a stored account. Secret fields never reach JSON or the audit log.
type User struct {
	ID           uuid.UUID  `json:"id"`
	Email        string     `json:"email"`
	FullName     string     `json:"full_name"`
	Phone        string     `json:"phone"`
	JobTitle     string     `json:"job_title"`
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
	// RoleKeys are global role assignments made in the same transaction
	// (used by the bootstrap CLI). Unknown keys fail with ErrUnknownRole.
	RoleKeys []string
}

// invalidError is a user-facing validation failure; errors.Is(err, ErrInvalidInput).
type invalidError struct{ msg string }

func (e invalidError) Error() string        { return e.msg }
func (e invalidError) Is(target error) bool { return target == ErrInvalidInput }

func invalid(msg string) error { return invalidError{msg} }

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
		ID: r.ID, Email: r.Email, FullName: r.FullName, Phone: r.Phone, JobTitle: r.JobTitle, PasswordHash: r.PasswordHash,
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
		return User{}, invalid("correo inválido")
	}
	name := strings.TrimSpace(in.FullName)
	if name == "" {
		return User{}, invalid("el nombre es obligatorio")
	}
	if err := password.ValidatePasswordPolicy(in.Password, email); err != nil {
		return User{}, invalid(err.Error())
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
		if err := audit.Record(ctx, tx, audit.Entry{Action: "user.create", Entity: "user", EntityID: out.ID.String(), After: out}); err != nil {
			return err
		}
		if len(in.RoleKeys) == 0 {
			return nil
		}
		assignments := make([]AssignmentInput, len(in.RoleKeys))
		for i, k := range in.RoleKeys {
			assignments[i] = AssignmentInput{RoleKey: k}
		}
		after, err := resolveRoles(ctx, dbq.New(tx), assignments)
		if err != nil {
			return err
		}
		return applyRoles(ctx, tx, out.ID, nil, after)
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

// MaxOffset bounds paging offsets (the handler rejects larger ones, List
// clamps them) so the int32 query parameter cannot overflow.
const MaxOffset = 1_000_000

// List returns users matching q (email or name substring), plus the total
// match count. limit defaults to 50 and is capped at 200.
func (s *Service) List(ctx context.Context, q string, limit, offset int) ([]User, int, error) {
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)
	offset = min(max(offset, 0), MaxOffset)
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

// SetActive activates or deactivates a user. Deactivating the last active
// administrator fails with ErrLastAdmin. Trusted (no privilege check).
func (s *Service) SetActive(ctx context.Context, id uuid.UUID, active bool) error {
	_, _, err := s.Patch(ctx, nil, id, PatchInput{Active: &active})
	return err
}

// PatchInput lists the fields to change; nil fields stay as they are.
type PatchInput struct {
	Email    *string
	FullName *string
	Phone    *string
	JobTitle *string
	Active   *bool
}

// Patch applies profile and active changes in ONE transaction, so a failing
// guard (e.g. ErrLastAdmin) leaves nothing changed. With a non-nil caller,
// only an administrator may patch a user holding admin_sistema
// (ErrInsufficientPrivilege). It returns the resulting user and whether the
// active flag changed.
func (s *Service) Patch(ctx context.Context, caller *uuid.UUID, id uuid.UUID, in PatchInput) (User, bool, error) {
	var email, name string
	if in.Email != nil {
		email = NormalizeEmail(*in.Email)
		if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
			return User{}, false, invalid("correo inválido")
		}
	}
	if in.FullName != nil {
		name = strings.TrimSpace(*in.FullName)
		if name == "" || len([]rune(name)) > 150 {
			return User{}, false, invalid("el nombre es obligatorio (máximo 150 caracteres)")
		}
	}
	var phone, jobTitle string
	if in.Phone != nil {
		phone = strings.TrimSpace(*in.Phone)
		if len(phone) > 30 {
			return User{}, false, invalid("celular demasiado largo")
		}
	}
	if in.JobTitle != nil {
		jobTitle = strings.TrimSpace(*in.JobTitle)
		if len([]rune(jobTitle)) > 100 {
			return User{}, false, invalid("cargo demasiado largo (máximo 100 caracteres)")
		}
	}
	var out User
	activeChanged := false
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if in.Active != nil && !*in.Active {
			// Lock the admin set first (statement 1), count afterwards (statement 2).
			if _, err := q.LockAdminCandidates(ctx, id); err != nil {
				return fmt.Errorf("users: lock admins: %w", err)
			}
		}
		before, err := q.GetUserForUpdate(ctx, id)
		if err != nil {
			_, err = one(before, err)
			return err
		}
		if caller != nil {
			if err := requireAdminForAdminTarget(ctx, q, *caller, id); err != nil {
				return err
			}
		}
		wasAdmin, err := q.IsActiveAdmin(ctx, id)
		if err != nil {
			return fmt.Errorf("users: admin check: %w", err)
		}
		cur := before
		if in.Email != nil || in.FullName != nil || in.Phone != nil || in.JobTitle != nil {
			e, n, ph, jt := cur.Email, cur.FullName, cur.Phone, cur.JobTitle
			if in.Email != nil {
				e = email
			}
			if in.FullName != nil {
				n = name
			}
			if in.Phone != nil {
				ph = phone
			}
			if in.JobTitle != nil {
				jt = jobTitle
			}
			after, err := q.UpdateUserProfile(ctx, dbq.UpdateUserProfileParams{ID: id, Email: e, FullName: n, Phone: ph, JobTitle: jt})
			if err != nil {
				var pgErr *pgconn.PgError
				if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "users_email_key" {
					return ErrEmailTaken
				}
				return fmt.Errorf("users: update profile: %w", err)
			}
			if err := audit.Record(ctx, tx, audit.Entry{
				Action: "user.update", Entity: "user", EntityID: id.String(), Before: fromRow(cur), After: fromRow(after),
			}); err != nil {
				return err
			}
			cur = after
		}
		if in.Active != nil && (*in.Active != cur.Active || caller == nil) {
			after, err := q.SetUserActive(ctx, dbq.SetUserActiveParams{ID: id, Active: *in.Active})
			if err != nil {
				return fmt.Errorf("users: user.set_active: %w", err)
			}
			if err := guardLastAdmin(ctx, q, wasAdmin && !*in.Active); err != nil {
				return err
			}
			if err := audit.Record(ctx, tx, audit.Entry{
				Action: "user.set_active", Entity: "user", EntityID: id.String(), Before: fromRow(cur), After: fromRow(after),
			}); err != nil {
				return err
			}
			activeChanged = *in.Active != cur.Active
			cur = after
		}
		out = fromRow(cur)
		return nil
	})
	return out, activeChanged, err
}

// AuthorizeTarget fails with ErrInsufficientPrivilege when target holds
// admin_sistema and caller is not an active administrator.
func (s *Service) AuthorizeTarget(ctx context.Context, caller, target uuid.UUID) error {
	return requireAdminForAdminTarget(ctx, dbq.New(s.pool), caller, target)
}

// SetPassword validates and replaces the user's password, clearing any
// lockout. Trusted (no privilege check); see ResetPassword.
func (s *Service) SetPassword(ctx context.Context, id uuid.UUID, pw string) error {
	return s.ResetPassword(ctx, nil, id, pw)
}

// ResetPassword replaces id's password without knowing the current one (an
// administrator's reset, or the CLI with a nil caller) and clears any lockout.
// With a caller, the target rules of AuthorizeTarget apply and callers cannot
// reset their own password this way (they must prove the current one through
// the self-service route). Audited as user.password_reset; the hash is
// redacted. The caller is expected to end the target's sessions afterwards.
func (s *Service) ResetPassword(ctx context.Context, caller *uuid.UUID, id uuid.UUID, pw string) error {
	if caller != nil && *caller == id {
		return invalid("use «Cambiar contraseña» para su propia cuenta")
	}
	cur, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := password.ValidatePasswordPolicy(pw, cur.Email); err != nil {
		return invalid(err.Error())
	}
	hash, err := password.HashPassword(pw)
	if err != nil {
		return err
	}
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		before, err := q.GetUserForUpdate(ctx, id)
		if err != nil {
			_, err = one(before, err)
			return err
		}
		if caller != nil {
			if err := requireAdminForAdminTarget(ctx, q, *caller, id); err != nil {
				return err
			}
		}
		after, err := q.SetUserPassword(ctx, dbq.SetUserPasswordParams{ID: id, PasswordHash: hash})
		if err != nil {
			return fmt.Errorf("users: reset password: %w", err)
		}
		return audit.Record(ctx, tx, audit.Entry{
			Action: "user.password_reset", Entity: "user", EntityID: id.String(), Before: fromRow(before), After: fromRow(after),
		})
	})
}
