package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/f3rn4ndo09/veta/internal/platform/auth/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/password"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

// PolicyError is a new password rejected by the password policy; its message
// is user-facing (Spanish).
type PolicyError struct{ Msg string }

func (e PolicyError) Error() string { return e.Msg }

// ChangePassword replaces userID's password after checking the current one.
// A wrong current password counts toward the account lockout like a failed
// login (ErrInvalidCredentials); a locked account gets ErrLocked. On success
// every other session of the user is ended; keepSession (the caller's) stays.
// Nothing about either password reaches the audit log.
func (a *Authenticator) ChangePassword(ctx context.Context, userID, keepSession uuid.UUID, current, next string) error {
	ctx = actorFor(ctx, userID)
	var outcome error
	err := db.InTx(ctx, a.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		row, err := q.LockUserByID(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return users.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("auth: lock user: %w", err)
		}
		now := a.now()
		if row.LockedUntil.Valid && now.Before(row.LockedUntil.Time) {
			_, _, _ = a.verify(current, dummyHash)
			outcome = ErrLocked
			return auditUser(ctx, tx, "auth.password_change_failed", userID, map[string]any{"reason": "locked"})
		}
		ok, _, verr := a.verify(current, row.PasswordHash)
		if verr != nil {
			return fmt.Errorf("auth: verify password: %w", verr)
		}
		if !ok {
			outcome = ErrInvalidCredentials
			if err := auditUser(ctx, tx, "auth.password_change_failed", userID, map[string]any{"reason": "bad_password"}); err != nil {
				return err
			}
			return countFailure(ctx, tx, q, userID, row.FailedLogins, now, "password_change")
		}
		if err := password.ValidatePasswordPolicy(next, row.Email); err != nil {
			outcome = PolicyError{Msg: err.Error()}
			return nil
		}
		h, err := password.HashPassword(next)
		if err != nil {
			return err
		}
		if err := q.SetPasswordHash(ctx, dbq.SetPasswordHashParams{ID: userID, PasswordHash: h, UpdatedAt: pgtype.Timestamptz{Time: now, Valid: true}}); err != nil {
			return fmt.Errorf("auth: set password: %w", err)
		}
		// The caller holds a fully verified session (2FA included), so the
		// counter can be cleared here.
		if row.FailedLogins != 0 || row.LockedUntil.Valid {
			if err := q.ClearLoginFailures(ctx, userID); err != nil {
				return fmt.Errorf("auth: clear failures: %w", err)
			}
		}
		if err := q.DeleteOtherSessionsForUser(ctx, dbq.DeleteOtherSessionsForUserParams{UserID: userID, ID: keepSession}); err != nil {
			return fmt.Errorf("auth: revoke other sessions: %w", err)
		}
		return auditUser(ctx, tx, "auth.password_changed", userID, map[string]any{"other_sessions_revoked": true})
	})
	if err != nil {
		return err
	}
	return outcome
}
