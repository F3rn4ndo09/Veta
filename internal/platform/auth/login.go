package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/auth/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/password"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

const (
	maxFailedLogins = 5
	lockDuration    = 15 * time.Minute
	maxEmailAudit   = 254
)

var (
	// ErrInvalidCredentials is returned for an unknown email, a wrong
	// password or an inactive account; callers cannot tell them apart.
	ErrInvalidCredentials = errors.New("auth: invalid credentials")
	// ErrLocked is returned while the account is locked after repeated failures.
	ErrLocked = errors.New("auth: account locked")
)

// dummyHash lets unknown emails cost the same Argon2 work as real ones. It is
// computed with the current parameters once at start-up.
var dummyHash = func() string {
	h, err := password.HashPassword("veta-dummy-password-for-timing")
	if err != nil {
		panic(fmt.Sprintf("auth: dummy hash: %v", err))
	}
	return h
}()

// LoginResult is the outcome of a successful password check.
type LoginResult struct {
	Token       string
	MFARequired bool
	User        users.User
}

// Authenticator performs logins and logouts.
type Authenticator struct {
	pool     *pgxpool.Pool
	users    *users.Service
	sessions *Sessions
	now      Clock
	verify   func(pw, encoded string) (ok, needsRehash bool, err error)
}

// NewAuthenticator returns an Authenticator. A nil clock means time.Now.
func NewAuthenticator(pool *pgxpool.Pool, us *users.Service, sessions *Sessions, clock Clock) *Authenticator {
	if clock == nil {
		clock = time.Now
	}
	return &Authenticator{pool: pool, users: us, sessions: sessions, now: clock, verify: password.VerifyPassword}
}

// Login checks the credentials and, on success, opens a session. The user row
// is locked for the whole attempt so concurrent failures are counted exactly.
func (a *Authenticator) Login(ctx context.Context, email, pw, ip, ua string) (LoginResult, error) {
	email = users.NormalizeEmail(email)
	base := audit.ActorFrom(ctx)
	if base.IP == "" {
		base.IP = ip
	}
	if base.UserAgent == "" {
		base.UserAgent = ua
	}
	ctx = audit.WithActor(ctx, base)

	var (
		token       string
		userID      uuid.UUID
		mfaRequired bool
		outcome     error // returned after the transaction has committed
	)
	err := db.InTx(ctx, a.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		row, err := q.LockUserByEmail(ctx, email)
		if errors.Is(err, pgx.ErrNoRows) {
			_, _, _ = a.verify(pw, dummyHash)
			outcome = ErrInvalidCredentials
			return audit.Record(ctx, tx, audit.Entry{
				Action: "auth.login_failed", Entity: "user", EntityID: truncate(email, maxEmailAudit),
				After: map[string]any{"reason": "unknown_email"},
			})
		}
		if err != nil {
			return fmt.Errorf("auth: lock user: %w", err)
		}
		userID = row.ID
		actor := base
		actor.UserID = &row.ID
		actx := audit.WithActor(ctx, actor)
		id := row.ID.String()
		now := a.now()

		if row.LockedUntil.Valid && now.Before(row.LockedUntil.Time) {
			_, _, _ = a.verify(pw, dummyHash)
			outcome = ErrLocked
			// Insert only: the lock is not extended and nothing is counted.
			return audit.Record(actx, tx, audit.Entry{
				Action: "auth.login_failed", Entity: "user", EntityID: id, After: map[string]any{"reason": "locked"},
			})
		}

		ok, needsRehash, verr := a.verify(pw, row.PasswordHash)
		if verr != nil {
			return fmt.Errorf("auth: verify password: %w", verr)
		}
		if !ok || !row.Active {
			reason := "bad_password"
			if ok {
				reason = "inactive"
			}
			outcome = ErrInvalidCredentials
			if !ok {
				if err := audit.Record(actx, tx, audit.Entry{
					Action: "auth.login_failed", Entity: "user", EntityID: id, After: map[string]any{"reason": reason},
				}); err != nil {
					return err
				}
				return countFailure(actx, tx, q, row.ID, row.FailedLogins, now, "")
			}
			return audit.Record(actx, tx, audit.Entry{
				Action: "auth.login_failed", Entity: "user", EntityID: id, After: map[string]any{"reason": reason},
			})
		}

		// With 2FA enrolled the counter is shared with second-factor failures,
		// so a correct password alone must not reset it (otherwise alternating
		// logins and bad codes would never lock): only MFA.Verify does.
		if !row.TotpEnabled && (row.FailedLogins != 0 || row.LockedUntil.Valid) {
			if err := q.ClearLoginFailures(ctx, row.ID); err != nil {
				return fmt.Errorf("auth: clear failures: %w", err)
			}
		}
		if needsRehash {
			h, err := password.HashPassword(pw)
			if err != nil {
				return err
			}
			if err := q.SetPasswordHash(ctx, dbq.SetPasswordHashParams{ID: row.ID, PasswordHash: h, UpdatedAt: pgtype.Timestamptz{Time: now, Valid: true}}); err != nil {
				return fmt.Errorf("auth: rehash: %w", err)
			}
		}
		// With a second factor enrolled the session starts pending until
		// MFA.Verify clears it; the middleware refuses it everywhere else.
		mfaRequired = row.TotpEnabled
		if token, err = a.sessions.create(ctx, q, row.ID, ip, ua, mfaRequired); err != nil {
			return err
		}
		return audit.Record(actx, tx, audit.Entry{Action: "auth.login", Entity: "user", EntityID: id})
	})
	if err != nil {
		return LoginResult{}, err
	}
	if outcome != nil {
		return LoginResult{}, outcome
	}
	u, err := a.users.Get(ctx, userID)
	if err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Token: token, MFARequired: mfaRequired, User: u}, nil
}

// countFailure adds one failure to user id's lockout counter, shared by bad
// passwords and bad second-factor codes. When it reaches maxFailedLogins the
// account is locked, every session still waiting for its second factor is
// deleted and auth.locked is audited (with via, when not empty).
func countFailure(ctx context.Context, tx pgx.Tx, q *dbq.Queries, id uuid.UUID, failed int32, now time.Time, via string) error {
	failures := failed + 1
	var lockedUntil pgtype.Timestamptz
	if failures >= maxFailedLogins {
		lockedUntil = pgtype.Timestamptz{Time: now.Add(lockDuration), Valid: true}
		failures = 0 // the lock replaces the counter; it starts afresh afterwards
	}
	if err := q.SetLoginFailures(ctx, dbq.SetLoginFailuresParams{ID: id, FailedLogins: failures, LockedUntil: lockedUntil}); err != nil {
		return fmt.Errorf("auth: set failures: %w", err)
	}
	if !lockedUntil.Valid {
		return nil
	}
	if err := q.DeletePendingSessionsForUser(ctx, id); err != nil {
		return fmt.Errorf("auth: delete pending sessions: %w", err)
	}
	after := map[string]any{"locked_until": lockedUntil.Time}
	if via != "" {
		after["via"] = via
	}
	return audit.Record(ctx, tx, audit.Entry{Action: "auth.locked", Entity: "user", EntityID: id.String(), After: after})
}

// Logout revokes the session for token and audits it.
func (a *Authenticator) Logout(ctx context.Context, token string) error {
	return db.InTx(ctx, a.pool, func(tx pgx.Tx) error {
		uid, err := a.sessions.revoke(ctx, dbq.New(tx), token)
		if err != nil || uid == uuid.Nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "auth.logout", Entity: "user", EntityID: uid.String()})
	})
}
