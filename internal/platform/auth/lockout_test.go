package auth_test

import (
	"context"
	"errors"
	"testing"

	"github.com/f3rn4ndo09/veta/internal/platform/auth"
)

func (e *env) failedLogins(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT failed_logins FROM users WHERE id=$1`, e.user.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Reviewer's C1 attack: a correct password must not reset the counter that
// second-factor failures share, so alternating Login and bad codes still locks.
func TestMFA_LoginDoesNotResetSecondFactorFailures(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	ctx := context.Background()
	e.enroll(t, m)

	failures, locked := 0, false
	for round := 0; round < 5 && !locked; round++ {
		res, err := e.auth.Login(ctx, "ana@supellex.co", goodPw, "ip", "ua")
		if errors.Is(err, auth.ErrLocked) {
			locked = true
			break
		}
		if err != nil {
			t.Fatalf("round %d login: %v", round, err)
		}
		for i := 0; i < 4; i++ {
			err := m.Verify(ctx, res.Token, "000000")
			if errors.Is(err, auth.ErrLocked) || errors.Is(err, auth.ErrSessionInvalid) {
				locked = true
				break
			}
			if !errors.Is(err, auth.ErrInvalidCode) {
				t.Fatalf("verify: %v", err)
			}
			failures++
		}
	}
	if !locked || failures > 5 {
		t.Fatalf("locked=%v after %d second-factor failures; want a lock within 5", locked, failures)
	}
	if _, err := e.auth.Login(ctx, "ana@supellex.co", goodPw, "ip", "ua"); !errors.Is(err, auth.ErrLocked) {
		t.Fatalf("login after the lock: %v", err)
	}
}

func TestMFA_CorrectPasswordKeepsMFAFailureCount(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	ctx := context.Background()
	secret, _ := e.enroll(t, m)
	tok := e.pendingToken(t)
	for i := 0; i < 4; i++ {
		_ = m.Verify(ctx, tok, "000000")
	}
	tok2 := e.pendingToken(t)
	if n := e.failedLogins(t); n != 4 {
		t.Fatalf("failed_logins after a correct password = %d, want 4", n)
	}
	// Only a successful second factor resets it.
	if err := m.Verify(ctx, tok2, e.code(t, secret)); err != nil {
		t.Fatal(err)
	}
	if n := e.failedLogins(t); n != 0 {
		t.Fatalf("failed_logins after mfa success = %d", n)
	}
}

func TestLogin_PasswordSuccessResetsCounterWithoutMFA(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		_, _ = e.auth.Login(ctx, "ana@supellex.co", "mala-clave", "ip", "ua")
	}
	if _, err := e.auth.Login(ctx, "ana@supellex.co", goodPw, "ip", "ua"); err != nil {
		t.Fatal(err)
	}
	if n := e.failedLogins(t); n != 0 {
		t.Fatalf("failed_logins = %d", n)
	}
}

func TestMFA_LockKillsEveryPendingSession(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	ctx := context.Background()
	e.enroll(t, m)
	tok1, tok2 := e.pendingToken(t), e.pendingToken(t)
	for i := 0; i < 5; i++ {
		_ = m.Verify(ctx, tok1, "000000")
	}
	for _, tok := range []string{tok1, tok2} {
		if _, err := e.sess.Lookup(ctx, tok); !errors.Is(err, auth.ErrSessionInvalid) {
			t.Fatalf("pending session survived the lock: %v", err)
		}
	}
	// Already locked: a verify attempt on another pending session ends it too.
	tok3 := e.pendingToken2(t)
	if err := m.Verify(ctx, tok3, "000000"); !errors.Is(err, auth.ErrLocked) {
		t.Fatalf("verify while locked: %v", err)
	}
	if _, err := e.sess.Lookup(ctx, tok3); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Fatalf("pending session survived a locked verify: %v", err)
	}
}

// T6: a session that vanishes between Lookup and the update must roll back,
// so neither a recovery code nor the TOTP step is consumed.
func TestMFA_VerifySessionGoneRollsBack(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	ctx := context.Background()
	secret, codes := e.enroll(t, m)
	var stepBefore *int64
	_ = e.pool.QueryRow(ctx, `SELECT totp_last_step FROM users WHERE id=$1`, e.user.ID).Scan(&stepBefore)

	for _, code := range []string{codes[0], e.code(t, secret)} {
		tok := e.pendingToken(t)
		auth.SetAfterLookupHook(m, func() { _ = e.sess.Revoke(ctx, tok) })
		if err := m.Verify(ctx, tok, code); !errors.Is(err, auth.ErrSessionInvalid) {
			t.Fatalf("verify on a vanished session: %v", err)
		}
	}
	auth.SetAfterLookupHook(m, nil)
	var unused int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM mfa_recovery_codes WHERE user_id=$1 AND used_at IS NULL`, e.user.ID).Scan(&unused)
	if unused != 10 {
		t.Fatalf("recovery code burnt: %d unused", unused)
	}
	var stepAfter *int64
	_ = e.pool.QueryRow(ctx, `SELECT totp_last_step FROM users WHERE id=$1`, e.user.ID).Scan(&stepAfter)
	if (stepBefore == nil) != (stepAfter == nil) || (stepBefore != nil && *stepBefore != *stepAfter) {
		t.Fatalf("totp_last_step advanced: %v -> %v", stepBefore, stepAfter)
	}
	// Both codes still work on a live session.
	if err := m.Verify(ctx, e.pendingToken(t), codes[0]); err != nil {
		t.Fatal(err)
	}
	if err := m.Verify(ctx, e.pendingToken(t), e.code(t, secret)); err != nil {
		t.Fatal(err)
	}
}
