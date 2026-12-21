package auth_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/argon2"

	"github.com/f3rn4ndo09/veta/internal/platform/auth"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

const goodPw = "Clave-Segura-2026!"

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *fakeClock { return &fakeClock{t: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)} }
func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}
func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type env struct {
	pool  *pgxpool.Pool
	users *users.Service
	sess  *auth.Sessions
	auth  *auth.Authenticator
	clk   *fakeClock
	user  users.User
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.New(t)
	clk := newClock()
	us := users.NewService(pool)
	u, err := us.Create(context.Background(), users.CreateInput{Email: "Ana@Supellex.co", FullName: "Ana", Password: goodPw})
	if err != nil {
		t.Fatal(err)
	}
	sess := auth.NewSessions(pool, 30*time.Minute, 12*time.Hour, clk.Now)
	return &env{pool: pool, users: us, sess: sess, auth: auth.NewAuthenticator(pool, us, sess, clk.Now), clk: clk, user: u}
}

func (e *env) auditCount(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action=$1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestLogin_EmailNormalized(t *testing.T) {
	e := newEnv(t)
	res, err := e.auth.Login(context.Background(), "  ANA@supellex.co", goodPw, "10.0.0.1", "ua")
	if err != nil {
		t.Fatal(err)
	}
	if res.User.ID != e.user.ID || res.Token == "" || res.MFARequired {
		t.Fatalf("unexpected result %+v", res)
	}
	if e.auditCount(t, "auth.login") != 1 {
		t.Fatal("auth.login not audited")
	}
	// Only the hash of the token is stored.
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM sessions WHERE token_hash = sha256($1::bytea)`, []byte(res.Token)).Scan(&n); err != nil || n != 1 {
		t.Fatalf("session by token hash: n=%d err=%v", n, err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(res.Token)
	if len(raw) != 32 {
		t.Fatalf("token should be 32 random bytes, got %d", len(raw))
	}
}

func TestLogin_UnknownEmailSameError(t *testing.T) {
	e := newEnv(t)
	_, errUnknown := e.auth.Login(context.Background(), "nadie@supellex.co", goodPw, "10.0.0.1", "ua")
	_, errBad := e.auth.Login(context.Background(), "ana@supellex.co", "otra-clave-mala", "10.0.0.1", "ua")
	if !errors.Is(errUnknown, auth.ErrInvalidCredentials) || !errors.Is(errBad, auth.ErrInvalidCredentials) {
		t.Fatalf("unknown=%v bad=%v", errUnknown, errBad)
	}
	if errUnknown.Error() != errBad.Error() {
		t.Fatal("errors must be indistinguishable")
	}
	var entityID string
	err := e.pool.QueryRow(context.Background(), `SELECT entity_id FROM audit_log WHERE action='auth.login_failed' AND user_id IS NULL`).Scan(&entityID)
	if err != nil || entityID != "nadie@supellex.co" {
		t.Fatalf("unknown email audit: %q %v", entityID, err)
	}
	if e.auditCount(t, "auth.login_failed") != 2 {
		t.Fatal("both failures must be audited")
	}
}

func TestLogin_LockoutAfterFive(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if _, err := e.auth.Login(ctx, "ana@supellex.co", "mala-clave-"+fmt.Sprint(i), "ip", "ua"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if _, err := e.auth.Login(ctx, "ana@supellex.co", goodPw, "ip", "ua"); !errors.Is(err, auth.ErrLocked) {
		t.Fatalf("correct password while locked: %v", err)
	}
	if e.auditCount(t, "auth.locked") != 1 {
		t.Fatalf("auth.locked audits = %d", e.auditCount(t, "auth.locked"))
	}
	e.clk.Add(14 * time.Minute)
	if _, err := e.auth.Login(ctx, "ana@supellex.co", goodPw, "ip", "ua"); !errors.Is(err, auth.ErrLocked) {
		t.Fatalf("still locked at 14m: %v", err)
	}
	e.clk.Add(2 * time.Minute) // 16 min after the lock
	if _, err := e.auth.Login(ctx, "ana@supellex.co", goodPw, "ip", "ua"); err != nil {
		t.Fatalf("after lock expiry: %v", err)
	}
}

func TestLogin_SuccessResetsCounter(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for i := 0; i < 4; i++ {
		_, _ = e.auth.Login(ctx, "ana@supellex.co", "mala-clave-larga", "ip", "ua")
	}
	if _, err := e.auth.Login(ctx, "ana@supellex.co", goodPw, "ip", "ua"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		_, _ = e.auth.Login(ctx, "ana@supellex.co", "mala-clave-larga", "ip", "ua")
	}
	if _, err := e.auth.Login(ctx, "ana@supellex.co", goodPw, "ip", "ua"); err != nil {
		t.Fatalf("counter should have been reset by the success: %v", err)
	}
}

func (e *env) auditReasonCount(t *testing.T, reason string) int {
	t.Helper()
	var n int
	err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action='auth.login_failed' AND after->>'reason'=$1`, reason).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestLogin_ConcurrentFailuresCountExactly(t *testing.T) {
	e := newEnv(t)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = e.auth.Login(context.Background(), "ana@supellex.co", "mala-clave-larga", "ip", "ua")
		}()
	}
	wg.Wait()
	// Exactly five attempts count; the other seven hit the lock and are still audited.
	if n := e.auditReasonCount(t, "bad_password"); n != 5 {
		t.Fatalf("counted failures = %d, want 5", n)
	}
	if n := e.auditReasonCount(t, "locked"); n != 7 {
		t.Fatalf("locked attempts audited = %d, want 7", n)
	}
	if n := e.auditCount(t, "auth.locked"); n != 1 {
		t.Fatalf("locks = %d, want 1", n)
	}
}

// The dummy verify is what equalizes timing for unknown emails and locked
// accounts; count verifier calls instead of measuring time.
func TestLogin_VerifierRunsOncePerAttempt(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	calls := 0
	e.auth.SetVerifier(func(pw, enc string) (bool, bool, error) {
		calls++
		return false, false, nil
	})
	check := func(name, email string, want error) {
		t.Helper()
		calls = 0
		if _, err := e.auth.Login(ctx, email, "cualquier-clave-larga", "ip", "ua"); !errors.Is(err, want) {
			t.Fatalf("%s: %v", name, err)
		}
		if calls != 1 {
			t.Fatalf("%s: verifier called %d times, want 1", name, calls)
		}
	}
	check("unknown email", "nadie@supellex.co", auth.ErrInvalidCredentials)
	check("wrong password", "ana@supellex.co", auth.ErrInvalidCredentials)
	for i := 0; i < 4; i++ { // plus the wrong-password check above = 5
		_, _ = e.auth.Login(ctx, "ana@supellex.co", "x-clave-larga-123", "ip", "ua")
	}
	check("locked account", "ana@supellex.co", auth.ErrLocked)
}

func TestLogin_InactiveUserRejected(t *testing.T) {
	e := newEnv(t)
	if err := e.users.SetActive(context.Background(), e.user.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.auth.Login(context.Background(), "ana@supellex.co", goodPw, "ip", "ua"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("inactive: %v", err)
	}
}

func TestLogin_RehashesWeakHash(t *testing.T) {
	e := newEnv(t)
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key := argon2.IDKey([]byte(goodPw), salt, 1, 32*1024, 1, 32)
	enc := base64.RawStdEncoding
	weak := fmt.Sprintf("$argon2id$v=19$m=32768,t=1,p=1$%s$%s", enc.EncodeToString(salt), enc.EncodeToString(key))
	if _, err := e.pool.Exec(context.Background(), `UPDATE users SET password_hash=$1 WHERE id=$2`, weak, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.auth.Login(context.Background(), "ana@supellex.co", goodPw, "ip", "ua"); err != nil {
		t.Fatal(err)
	}
	var h string
	_ = e.pool.QueryRow(context.Background(), `SELECT password_hash FROM users WHERE id=$1`, e.user.ID).Scan(&h)
	if h == weak {
		t.Fatal("weak hash was not upgraded")
	}
	if _, err := e.auth.Login(context.Background(), "ana@supellex.co", goodPw, "ip", "ua"); err != nil {
		t.Fatalf("login with upgraded hash: %v", err)
	}
}

func TestSession_IdleAndAbsoluteExpiry(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	tok, err := e.sess.Create(ctx, e.user.ID, "10.0.0.1", "ua", false)
	if err != nil {
		t.Fatal(err)
	}
	e.clk.Add(31 * time.Minute)
	if _, err := e.sess.Lookup(ctx, tok); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Fatalf("idle expiry: %v", err)
	}

	tok, _ = e.sess.Create(ctx, e.user.ID, "10.0.0.1", "ua", false)
	for elapsed := 10 * time.Minute; elapsed < 12*time.Hour; elapsed += 10 * time.Minute {
		e.clk.Add(10 * time.Minute)
		if _, err := e.sess.Lookup(ctx, tok); err != nil {
			t.Fatalf("active session invalid at %v: %v", elapsed, err)
		}
	}
	e.clk.Add(10 * time.Minute) // 12h in total
	e.clk.Add(1 * time.Minute)
	if _, err := e.sess.Lookup(ctx, tok); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Fatalf("absolute expiry: %v", err)
	}
}

func TestSession_RevokeAndGarbageToken(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	tok, _ := e.sess.Create(ctx, e.user.ID, "10.0.0.1", "ua", false)
	other, _ := e.sess.Create(ctx, e.user.ID, "10.0.0.1", "ua", false)
	if err := e.sess.Revoke(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if _, err := e.sess.Lookup(ctx, tok); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Fatalf("revoked: %v", err)
	}
	if _, err := e.sess.Lookup(ctx, "no-es-un-token"); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Fatalf("garbage: %v", err)
	}
	if err := e.sess.RevokeAllForUser(ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.sess.Lookup(ctx, other); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Fatalf("revoke all: %v", err)
	}
}
