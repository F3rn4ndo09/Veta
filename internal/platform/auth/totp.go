package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"image/png"
	"strings"
	"time"

	"github.com/google/uuid"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/auth/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/crypto"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
	"github.com/f3rn4ndo09/veta/internal/platform/password"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

const (
	totpIssuer     = "Veta Supellex"
	totpPeriod     = 30
	totpSkew       = 1
	recoveryCount  = 10
	recoveryLength = 10
	// Crockford base32: no I, L, O or U, so printed codes are not ambiguous.
	recoveryAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
)

var (
	// ErrInvalidCode is returned for a wrong, expired or already used code.
	ErrInvalidCode = errors.New("auth: invalid mfa code")
	// ErrMFANotPending is returned by Verify for a session that has no
	// second factor outstanding.
	ErrMFANotPending = errors.New("auth: session is not waiting for mfa")
	// ErrAlreadyEnrolled is returned by BeginEnroll when 2FA is active; the
	// user must be disabled first.
	ErrAlreadyEnrolled = errors.New("auth: mfa already enrolled")
	// ErrNoEnrollment is returned by ConfirmEnroll without a pending secret.
	ErrNoEnrollment = errors.New("auth: no mfa enrollment in progress")
)

// MFA manages TOTP enrolment, verification and recovery codes.
type MFA struct {
	pool     *pgxpool.Pool
	users    *users.Service
	sessions *Sessions
	aead     *crypto.AEAD
	now      Clock
	// afterLookup, when set, runs between the session lookup and the
	// transaction of Verify (tests only).
	afterLookup func()
}

// NewMFA returns an MFA service. The TOTP secret is sealed with aead. A nil
// clock means time.Now.
func NewMFA(pool *pgxpool.Pool, us *users.Service, sessions *Sessions, aead *crypto.AEAD, clock Clock) *MFA {
	if clock == nil {
		clock = time.Now
	}
	return &MFA{pool: pool, users: us, sessions: sessions, aead: aead, now: clock}
}

func pgTime(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

// actorFor defaults the audit actor's user to userID.
func actorFor(ctx context.Context, userID uuid.UUID) context.Context {
	a := audit.ActorFrom(ctx)
	if a.UserID == nil {
		a.UserID = &userID
	}
	return audit.WithActor(ctx, a)
}

func auditUser(ctx context.Context, tx pgx.Tx, action string, id uuid.UUID, after map[string]any) error {
	return audit.Record(ctx, tx, audit.Entry{Action: action, Entity: "user", EntityID: id.String(), After: after})
}

// BeginEnroll creates a fresh TOTP secret, stores it sealed and inactive, and
// returns the otpauth:// URI for the authenticator app. A previous unconfirmed
// secret is overwritten; an already enrolled user must be disabled first.
func (m *MFA) BeginEnroll(ctx context.Context, userID uuid.UUID) (string, error) {
	ctx = actorFor(ctx, userID)
	var uri string
	err := db.InTx(ctx, m.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		row, err := q.LockUserByID(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return users.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("auth: lock user: %w", err)
		}
		if row.TotpEnabled {
			return ErrAlreadyEnrolled
		}
		key, err := totp.Generate(totp.GenerateOpts{
			Issuer: totpIssuer, AccountName: row.Email, Period: totpPeriod,
			Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
		})
		if err != nil {
			return fmt.Errorf("auth: generate totp: %w", err)
		}
		if err := q.SetTOTPPending(ctx, dbq.SetTOTPPendingParams{ID: userID, TotpSecret: m.aead.Seal([]byte(key.Secret())), UpdatedAt: pgTime(m.now())}); err != nil {
			return fmt.Errorf("auth: store totp secret: %w", err)
		}
		uri = key.URL()
		return auditUser(ctx, tx, "auth.mfa_enroll_started", userID, nil)
	})
	if err != nil {
		return "", err
	}
	return uri, nil
}

// ConfirmEnroll activates 2FA when code is valid for the pending secret and
// returns ten single-use recovery codes. They are shown only here; only their
// Argon2id hashes are stored. Wrong codes count toward the account lockout.
func (m *MFA) ConfirmEnroll(ctx context.Context, userID uuid.UUID, code string) ([]string, error) {
	ctx = actorFor(ctx, userID)
	var (
		codes   []string
		outcome error
	)
	err := db.InTx(ctx, m.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		row, err := q.LockUserByID(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return users.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("auth: lock user: %w", err)
		}
		if row.TotpEnabled || len(row.TotpSecret) == 0 {
			outcome = ErrNoEnrollment
			return nil
		}
		now := m.now()
		if row.LockedUntil.Valid && now.Before(row.LockedUntil.Time) {
			outcome = ErrLocked
			return nil
		}
		secret, err := m.aead.Open(row.TotpSecret)
		if err != nil {
			return fmt.Errorf("auth: open totp secret: %w", err)
		}
		step, ok := matchStep(string(secret), code, now, nil)
		if !ok {
			outcome = ErrInvalidCode
			return m.recordFailure(ctx, tx, q, row, "auth.mfa_enroll_failed", "bad_code")
		}
		plain := make([]string, recoveryCount)
		if err := q.DeleteRecoveryCodes(ctx, userID); err != nil {
			return fmt.Errorf("auth: clear recovery codes: %w", err)
		}
		for i := range plain {
			if plain[i], err = newRecoveryCode(); err != nil {
				return err
			}
			h, err := password.HashPassword(plain[i])
			if err != nil {
				return err
			}
			if err := q.InsertRecoveryCode(ctx, dbq.InsertRecoveryCodeParams{UserID: userID, CodeHash: h}); err != nil {
				return fmt.Errorf("auth: store recovery code: %w", err)
			}
		}
		if err := q.EnableTOTP(ctx, dbq.EnableTOTPParams{ID: userID, TotpLastStep: pgtype.Int8{Int64: step, Valid: true}, UpdatedAt: pgTime(now)}); err != nil {
			return fmt.Errorf("auth: enable totp: %w", err)
		}
		if row.FailedLogins != 0 {
			if err := q.ClearLoginFailures(ctx, userID); err != nil {
				return fmt.Errorf("auth: clear failures: %w", err)
			}
		}
		codes = plain
		return auditUser(ctx, tx, "auth.mfa_enrolled", userID, map[string]any{"recovery_codes": recoveryCount})
	})
	if err != nil {
		return nil, err
	}
	if outcome != nil {
		return nil, outcome
	}
	return codes, nil
}

// Verify completes the second factor of the session identified by token. code
// is a current TOTP code (±1 step) not used before, or an unused recovery code
// (case, hyphens and spaces ignored). Failures count toward the same lockout
// as bad passwords; a lock also ends the pending session.
func (m *MFA) Verify(ctx context.Context, token, code string) error {
	sess, err := m.sessions.Lookup(ctx, token)
	if err != nil {
		return err
	}
	if !sess.MFAPending {
		return ErrMFANotPending
	}
	ctx = actorFor(ctx, sess.UserID)
	if m.afterLookup != nil {
		m.afterLookup()
	}
	var outcome error
	err = db.InTx(ctx, m.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		row, err := q.LockUserByID(ctx, sess.UserID)
		if errors.Is(err, pgx.ErrNoRows) {
			outcome = ErrInvalidCode
			return nil
		}
		if err != nil {
			return fmt.Errorf("auth: lock user: %w", err)
		}
		if !row.Active || !row.TotpEnabled {
			outcome = ErrInvalidCode
			return nil
		}
		now := m.now()
		if row.LockedUntil.Valid && now.Before(row.LockedUntil.Time) {
			outcome = ErrLocked
			if err := q.DeletePendingSessionsForUser(ctx, row.ID); err != nil {
				return fmt.Errorf("auth: delete pending sessions: %w", err)
			}
			return auditUser(ctx, tx, "auth.mfa_verify_failed", row.ID, map[string]any{"reason": "locked"})
		}
		method, ok, err := m.check(ctx, q, row, code, now)
		if err != nil {
			return err
		}
		if !ok {
			outcome = ErrInvalidCode
			return m.recordFailure(ctx, tx, q, row, "auth.mfa_verify_failed", "bad_code")
		}
		if row.FailedLogins != 0 || row.LockedUntil.Valid {
			if err := q.ClearLoginFailures(ctx, row.ID); err != nil {
				return fmt.Errorf("auth: clear failures: %w", err)
			}
		}
		n, err := q.ClearSessionMFAPending(ctx, sess.ID)
		if err != nil {
			return fmt.Errorf("auth: clear mfa pending: %w", err)
		}
		if n == 0 {
			// The session vanished after Lookup: roll back so neither the
			// recovery code nor the TOTP step is consumed.
			return errSessionGone
		}
		if method == "recovery" {
			if err := auditUser(ctx, tx, "auth.mfa_recovery_used", row.ID, nil); err != nil {
				return err
			}
		}
		return auditUser(ctx, tx, "auth.mfa_verified", row.ID, map[string]any{"method": method})
	})
	if errors.Is(err, errSessionGone) {
		return ErrSessionInvalid
	}
	if err != nil {
		return err
	}
	return outcome
}

// errSessionGone aborts Verify's transaction when the session disappeared
// between the lookup and the update.
var errSessionGone = errors.New("auth: session gone during verify")

// check validates code against the user's TOTP secret (recording the accepted
// step for replay protection) or recovery codes (marking one used).
func (m *MFA) check(ctx context.Context, q *dbq.Queries, row dbq.User, code string, now time.Time) (method string, ok bool, err error) {
	clean := stripCode(code)
	if len(clean) == 6 && isDigits(clean) {
		secret, err := m.aead.Open(row.TotpSecret)
		if err != nil {
			return "", false, fmt.Errorf("auth: open totp secret: %w", err)
		}
		step, ok := matchStep(string(secret), clean, now, lastStep(row.TotpLastStep))
		if !ok {
			return "", false, nil
		}
		if err := q.SetTOTPLastStep(ctx, dbq.SetTOTPLastStepParams{ID: row.ID, TotpLastStep: pgtype.Int8{Int64: step, Valid: true}}); err != nil {
			return "", false, fmt.Errorf("auth: record totp step: %w", err)
		}
		return "totp", true, nil
	}
	norm, valid := normalizeRecovery(clean)
	if !valid {
		return "", false, nil
	}
	// Cost: up to ten Argon2id verifications per attempt. Attempts are bounded
	// by the 5-failure lockout, so this is not a practical DoS vector.
	unused, err := q.ListUnusedRecoveryCodes(ctx, row.ID)
	if err != nil {
		return "", false, fmt.Errorf("auth: list recovery codes: %w", err)
	}
	for _, c := range unused {
		match, _, verr := password.VerifyPassword(norm, c.CodeHash)
		if verr != nil {
			return "", false, fmt.Errorf("auth: verify recovery code: %w", verr)
		}
		if !match {
			continue
		}
		n, err := q.UseRecoveryCode(ctx, dbq.UseRecoveryCodeParams{ID: c.ID, UsedAt: pgTime(now)})
		if err != nil {
			return "", false, fmt.Errorf("auth: use recovery code: %w", err)
		}
		return "recovery", n == 1, nil
	}
	return "", false, nil
}

// recordFailure audits a failed second-factor attempt and counts it on the
// shared lockout counter (see countFailure).
func (m *MFA) recordFailure(ctx context.Context, tx pgx.Tx, q *dbq.Queries, row dbq.User, action, reason string) error {
	if err := auditUser(ctx, tx, action, row.ID, map[string]any{"reason": reason}); err != nil {
		return err
	}
	return countFailure(ctx, tx, q, row.ID, row.FailedLogins, m.now(), "mfa")
}

// Disable turns 2FA off for userID, discarding the secret and recovery codes,
// and ends the user's sessions that were still waiting for the second factor.
func (m *MFA) Disable(ctx context.Context, userID uuid.UUID) error {
	return db.InTx(ctx, m.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		row, err := q.LockUserByID(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return users.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("auth: lock user: %w", err)
		}
		if err := q.DisableTOTP(ctx, dbq.DisableTOTPParams{ID: userID, UpdatedAt: pgTime(m.now())}); err != nil {
			return fmt.Errorf("auth: disable totp: %w", err)
		}
		if err := q.DeleteRecoveryCodes(ctx, userID); err != nil {
			return fmt.Errorf("auth: delete recovery codes: %w", err)
		}
		if err := q.DeletePendingSessionsForUser(ctx, userID); err != nil {
			return fmt.Errorf("auth: delete pending sessions: %w", err)
		}
		return auditUser(ctx, tx, "auth.mfa_disabled", userID, map[string]any{"was_enabled": row.TotpEnabled})
	})
}

// DisableSelf turns 2FA off at the user's own request, after checking the
// current password and a valid code (TOTP or recovery). A wrong password
// gives ErrInvalidCredentials and a wrong code ErrInvalidCode; both count
// toward the lockout. Whether a role requires 2FA is checked by the caller.
func (m *MFA) DisableSelf(ctx context.Context, userID uuid.UUID, pw, code string) error {
	var outcome error
	err := db.InTx(ctx, m.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		row, err := q.LockUserByID(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return users.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("auth: lock user: %w", err)
		}
		now := m.now()
		if row.LockedUntil.Valid && now.Before(row.LockedUntil.Time) {
			outcome = ErrLocked
			return nil
		}
		if !row.TotpEnabled {
			outcome = ErrNoEnrollment
			return nil
		}
		ok, _, verr := password.VerifyPassword(pw, row.PasswordHash)
		if verr != nil {
			return fmt.Errorf("auth: verify password: %w", verr)
		}
		if !ok {
			outcome = ErrInvalidCredentials
			return m.recordFailure(ctx, tx, q, row, "auth.mfa_disable_failed", "password")
		}
		if _, ok, err := m.check(ctx, q, row, code, now); err != nil {
			return err
		} else if !ok {
			outcome = ErrInvalidCode
			return m.recordFailure(ctx, tx, q, row, "auth.mfa_disable_failed", "code")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if outcome != nil {
		return outcome
	}
	return m.Disable(ctx, userID)
}

// QRDataURI renders an otpauth:// URI as a PNG QR code data URI, so the
// browser can show it under the CSP (img-src data:).
func QRDataURI(uri string) (string, error) {
	if !strings.HasPrefix(uri, "otpauth://") {
		return "", fmt.Errorf("auth: not an otpauth uri")
	}
	key, err := otp.NewKeyFromURL(uri)
	if err != nil {
		return "", fmt.Errorf("auth: parse otpauth uri: %w", err)
	}
	img, err := key.Image(240, 240)
	if err != nil {
		return "", fmt.Errorf("auth: qr image: %w", err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", fmt.Errorf("auth: qr png: %w", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// matchStep returns the TOTP step whose code equals code within ±totpSkew of
// now and strictly after *last. Every candidate is compared in constant time.
func matchStep(secret, code string, now time.Time, last *int64) (int64, bool) {
	cur := now.Unix() / totpPeriod
	var (
		found int64
		ok    bool
	)
	for s := cur - totpSkew; s <= cur+totpSkew; s++ {
		want, err := totp.GenerateCodeCustom(secret, time.Unix(s*totpPeriod, 0), totp.ValidateOpts{
			Period: totpPeriod, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
		})
		if err != nil {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(stripCode(code))) == 1 && (last == nil || s > *last) {
			found, ok = s, true
		}
	}
	return found, ok
}

func stripCode(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '\t' {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// normalizeRecovery uppercases, applies Crockford's confusable mappings
// (O→0, I/L→1) and checks length and alphabet.
func normalizeRecovery(s string) (string, bool) {
	s = strings.NewReplacer("O", "0", "I", "1", "L", "1").Replace(strings.ToUpper(s))
	if len(s) != recoveryLength {
		return "", false
	}
	for _, r := range s {
		if !strings.ContainsRune(recoveryAlphabet, r) {
			return "", false
		}
	}
	return s, true
}

func newRecoveryCode() (string, error) {
	b := make([]byte, recoveryLength)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("auth: recovery code: %w", err)
	}
	for i := range b {
		b[i] = recoveryAlphabet[b[i]&31] // 32 symbols: no modulo bias
	}
	return string(b), nil
}

// MFAEnrollmentGate answers 403 mfa_enrollment_required to users who must use
// 2FA (per requires) but have not enrolled, for every path outside
// /api/v1/auth/. It must run behind the authentication middleware.
func MFAEnrollmentGate(requires func(ctx context.Context, userID uuid.UUID) (bool, error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, authPrefix) {
				next.ServeHTTP(w, r)
				return
			}
			u, ok := CurrentUser(r.Context())
			if !ok {
				unauthorized(w)
				return
			}
			if u.TOTPEnabled {
				next.ServeHTTP(w, r)
				return
			}
			need, err := requires(r.Context(), u.ID)
			if err != nil {
				internalError(w, r, err)
				return
			}
			if need {
				httpx.WriteError(w, http.StatusForbidden, "mfa_enrollment_required", msgMFAEnroll)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func lastStep(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}
