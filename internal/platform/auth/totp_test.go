package auth_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"github.com/f3rn4ndo09/veta/internal/platform/auth"
	"github.com/f3rn4ndo09/veta/internal/platform/crypto"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

func (e *env) newMFA(t *testing.T) *auth.MFA {
	t.Helper()
	aead, err := crypto.NewAEAD([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	return auth.NewMFA(e.pool, e.users, e.sess, aead, e.clk.Now)
}

func secretOf(t *testing.T, uri string) string {
	t.Helper()
	k, err := otp.NewKeyFromURL(uri)
	if err != nil {
		t.Fatal(err)
	}
	return k.Secret()
}

func (e *env) code(t *testing.T, secret string) string {
	t.Helper()
	c, err := totp.GenerateCode(secret, e.clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// enroll enrols the test user and returns the secret and recovery codes. The
// clock moves one step afterwards so the confirm code is not the next code.
func (e *env) enroll(t *testing.T, m *auth.MFA) (string, []string) {
	t.Helper()
	ctx := context.Background()
	uri, err := m.BeginEnroll(ctx, e.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	secret := secretOf(t, uri)
	codes, err := m.ConfirmEnroll(ctx, e.user.ID, e.code(t, secret))
	if err != nil {
		t.Fatal(err)
	}
	e.clk.Add(30 * time.Second)
	return secret, codes
}

func (e *env) pendingToken(t *testing.T) string {
	t.Helper()
	res, err := e.auth.Login(context.Background(), "ana@supellex.co", goodPw, "ip", "ua")
	if err != nil {
		t.Fatal(err)
	}
	if !res.MFARequired {
		t.Fatal("expected MFARequired")
	}
	return res.Token
}

func TestMFA_EnrollConfirmVerify(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	ctx := context.Background()

	uri, err := m.BeginEnroll(ctx, e.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	k, _ := otp.NewKeyFromURL(uri)
	if k.Issuer() != "Veta Supellex" || k.AccountName() != "ana@supellex.co" || k.Period() != 30 || k.Digits() != otp.DigitsSix || k.Algorithm() != otp.AlgorithmSHA1 {
		t.Fatalf("bad key params: %s", uri)
	}
	if u, _ := e.users.Get(ctx, e.user.ID); u.TOTPEnabled {
		t.Fatal("must not be enabled before confirm")
	}
	if _, err := m.ConfirmEnroll(ctx, e.user.ID, "000000"); !errors.Is(err, auth.ErrInvalidCode) {
		t.Fatalf("wrong confirm code: %v", err)
	}
	codes, err := m.ConfirmEnroll(ctx, e.user.ID, e.code(t, k.Secret()))
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 10 {
		t.Fatalf("got %d recovery codes", len(codes))
	}
	seen := map[string]bool{}
	for _, c := range codes {
		if len(c) != 10 || strings.ContainsAny(c, "ILOUilou") || seen[c] {
			t.Fatalf("bad recovery code %q", c)
		}
		seen[c] = true
	}
	if u, _ := e.users.Get(ctx, e.user.ID); !u.TOTPEnabled {
		t.Fatal("must be enabled after confirm")
	}
	var hashes int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM mfa_recovery_codes WHERE user_id=$1 AND code_hash LIKE '$argon2id$%' AND used_at IS NULL`, e.user.ID).Scan(&hashes); err != nil || hashes != 10 {
		t.Fatalf("argon2id hashes stored: %d %v", hashes, err)
	}

	e.clk.Add(30 * time.Second)
	token := e.pendingToken(t)
	if s, _ := e.sess.Lookup(ctx, token); !s.MFAPending {
		t.Fatal("session must be pending")
	}
	if err := m.Verify(ctx, token, e.code(t, k.Secret())); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.sess.Lookup(ctx, token); s.MFAPending {
		t.Fatal("session should be usable after verify")
	}
	if err := m.Verify(ctx, token, e.code(t, k.Secret())); !errors.Is(err, auth.ErrMFANotPending) {
		t.Fatalf("verify on a non-pending session: %v", err)
	}
	for _, a := range []string{"auth.mfa_enroll_started", "auth.mfa_enrolled", "auth.mfa_verified"} {
		if e.auditCount(t, a) != 1 {
			t.Errorf("%s audits = %d", a, e.auditCount(t, a))
		}
	}
}

func TestMFA_WindowAndReplay(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	ctx := context.Background()
	secret, _ := e.enroll(t, m)

	// Previous step (-1) is inside the window... but the confirm consumed it.
	prev, _ := totp.GenerateCode(secret, e.clk.Now().Add(-30*time.Second))
	if err := m.Verify(ctx, e.pendingToken(t), prev); !errors.Is(err, auth.ErrInvalidCode) {
		t.Fatalf("code of the already-consumed step: %v", err)
	}
	// Far past / far future codes are rejected.
	old, _ := totp.GenerateCode(secret, e.clk.Now().Add(-5*time.Minute))
	fut, _ := totp.GenerateCode(secret, e.clk.Now().Add(5*time.Minute))
	for _, c := range []string{old, fut} {
		if err := m.Verify(ctx, e.pendingToken(t), c); !errors.Is(err, auth.ErrInvalidCode) {
			t.Fatalf("out-of-window code %s: %v", c, err)
		}
	}
	// Next step (+1) is accepted; then the same code is a replay.
	next, _ := totp.GenerateCode(secret, e.clk.Now().Add(30*time.Second))
	if err := m.Verify(ctx, e.pendingToken(t), next); err != nil {
		t.Fatalf("+1 step: %v", err)
	}
	if err := m.Verify(ctx, e.pendingToken(t), next); !errors.Is(err, auth.ErrInvalidCode) {
		t.Fatalf("replay: %v", err)
	}
	// The current step is now older than the last accepted one: also rejected.
	if err := m.Verify(ctx, e.pendingToken(t), e.code(t, secret)); !errors.Is(err, auth.ErrInvalidCode) {
		t.Fatalf("older step after a newer one: %v", err)
	}
}

func TestMFA_ReplayRejected(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	ctx := context.Background()
	secret, _ := e.enroll(t, m)
	c := e.code(t, secret)
	if err := m.Verify(ctx, e.pendingToken(t), c); err != nil {
		t.Fatal(err)
	}
	if err := m.Verify(ctx, e.pendingToken(t), c); !errors.Is(err, auth.ErrInvalidCode) {
		t.Fatalf("second use of the same code: %v", err)
	}
}

func TestMFA_RecoveryCodeSingleUse(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	ctx := context.Background()
	_, codes := e.enroll(t, m)

	typed := strings.ToLower(codes[3][:5]) + "-" + codes[3][5:] // case, hyphen
	t1 := e.pendingToken(t)
	if err := m.Verify(ctx, t1, " "+typed+" "); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.sess.Lookup(ctx, t1); s.MFAPending {
		t.Fatal("recovery code should clear mfa_pending")
	}
	if err := m.Verify(ctx, e.pendingToken(t), codes[3]); !errors.Is(err, auth.ErrInvalidCode) {
		t.Fatalf("second use: %v", err)
	}
	if err := m.Verify(ctx, e.pendingToken(t), codes[4]); err != nil {
		t.Fatalf("other code still works: %v", err)
	}
	if e.auditCount(t, "auth.mfa_recovery_used") != 2 {
		t.Fatal("recovery use not audited")
	}
}

func TestMFA_VerifyFailuresLockAccount(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	ctx := context.Background()
	secret, _ := e.enroll(t, m)
	token := e.pendingToken(t)
	for i := 0; i < 5; i++ {
		if err := m.Verify(ctx, token, "000000"); !errors.Is(err, auth.ErrInvalidCode) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if e.auditCount(t, "auth.mfa_verify_failed") != 5 || e.auditCount(t, "auth.locked") != 1 {
		t.Fatal("failures/lock not audited")
	}
	// The pending session was ended by the lock.
	if _, err := e.sess.Lookup(ctx, token); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Fatalf("locked session should be gone: %v", err)
	}
	// Locked: even the right code is refused, and the password login is locked too.
	if err := m.Verify(ctx, e.pendingToken2(t), e.code(t, secret)); !errors.Is(err, auth.ErrLocked) {
		t.Fatalf("right code while locked: %v", err)
	}
	if _, err := e.auth.Login(ctx, "ana@supellex.co", goodPw, "ip", "ua"); !errors.Is(err, auth.ErrLocked) {
		t.Fatalf("login after mfa lock: %v", err)
	}
	e.clk.Add(16 * time.Minute)
	tok := e.pendingToken(t)
	if err := m.Verify(ctx, tok, e.code(t, secret)); err != nil {
		t.Fatalf("after lock expiry: %v", err)
	}
}

// pendingToken2 opens a pending session bypassing the (locked) login.
func (e *env) pendingToken2(t *testing.T) string {
	t.Helper()
	tok, err := e.sess.Create(context.Background(), e.user.ID, "ip", "ua", true)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestMFA_LockedVerifyRefusesRightCode(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	ctx := context.Background()
	secret, _ := e.enroll(t, m)
	tok := e.pendingToken2(t)
	for i := 0; i < 5; i++ {
		_ = m.Verify(ctx, tok, "000000")
	}
	tok2 := e.pendingToken2(t)
	if err := m.Verify(ctx, tok2, e.code(t, secret)); !errors.Is(err, auth.ErrLocked) {
		t.Fatalf("right code while locked: %v", err)
	}
}

func TestMFA_SecretEncryptedAtRest(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	ctx := context.Background()
	uri, err := m.BeginEnroll(ctx, e.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	secret := secretOf(t, uri)
	var raw []byte
	if err := e.pool.QueryRow(ctx, `SELECT totp_secret FROM users WHERE id=$1`, e.user.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) == 0 || strings.Contains(string(raw), secret) {
		t.Fatal("secret must be stored encrypted")
	}
	// Re-enrolling before confirmation overwrites the unconfirmed secret.
	uri2, err := m.BeginEnroll(ctx, e.user.ID)
	if err != nil || secretOf(t, uri2) == secret {
		t.Fatalf("overwrite: %v", err)
	}
	if _, err := m.ConfirmEnroll(ctx, e.user.ID, e.code(t, secret)); !errors.Is(err, auth.ErrInvalidCode) {
		t.Fatalf("old secret must not confirm: %v", err)
	}
}

func TestMFA_EnrollStateErrors(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	ctx := context.Background()
	if _, err := m.ConfirmEnroll(ctx, e.user.ID, "123456"); !errors.Is(err, auth.ErrNoEnrollment) {
		t.Fatalf("confirm without begin: %v", err)
	}
	e.enroll(t, m)
	if _, err := m.BeginEnroll(ctx, e.user.ID); !errors.Is(err, auth.ErrAlreadyEnrolled) {
		t.Fatalf("begin when enabled: %v", err)
	}
	if _, err := m.ConfirmEnroll(ctx, e.user.ID, "123456"); !errors.Is(err, auth.ErrNoEnrollment) {
		t.Fatalf("confirm when enabled: %v", err)
	}
}

func TestMFA_Disable(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	ctx := context.Background()
	e.enroll(t, m)
	if err := m.Disable(ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	u, _ := e.users.Get(ctx, e.user.ID)
	var n int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM mfa_recovery_codes WHERE user_id=$1`, e.user.ID).Scan(&n)
	if u.TOTPEnabled || len(u.TOTPSecret) != 0 || n != 0 {
		t.Fatalf("disable left state: %+v codes=%d", u.TOTPEnabled, n)
	}
	if e.auditCount(t, "auth.mfa_disabled") != 1 {
		t.Fatal("disable not audited")
	}
	res, err := e.auth.Login(ctx, "ana@supellex.co", goodPw, "ip", "ua")
	if err != nil || res.MFARequired {
		t.Fatalf("login after disable: %+v %v", res, err)
	}
	// Can enrol again.
	if _, err := m.BeginEnroll(ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
}

func TestMFA_AuditHasNoSecrets(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	ctx := context.Background()
	secret, codes := e.enroll(t, m)
	_ = m.Verify(ctx, e.pendingToken(t), "999999")
	_ = m.Verify(ctx, e.pendingToken(t), codes[0])
	_ = m.Disable(ctx, e.user.ID)
	rows, err := e.pool.Query(ctx, `SELECT coalesce(before::text,'')||coalesce(after::text,'')||entity_id FROM audit_log`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		if strings.Contains(s, secret) || strings.Contains(s, codes[0]) || strings.Contains(s, "999999") || strings.Contains(s, "argon2id") {
			t.Fatalf("secret material in audit row: %s", s)
		}
	}
}

func TestLogin_TOTPEnabledCreatesPendingSession(t *testing.T) {
	e := newEnv(t)
	e.enroll(t, e.newMFA(t))
	ctx := context.Background()
	res, err := e.auth.Login(ctx, "ana@supellex.co", goodPw, "ip", "ua")
	if err != nil || !res.MFARequired {
		t.Fatalf("%+v %v", res, err)
	}
	s, err := e.sess.Lookup(ctx, res.Token)
	if err != nil || !s.MFAPending {
		t.Fatalf("session pending=%v err=%v", s.MFAPending, err)
	}
}

func TestMFAEnrollmentGate(t *testing.T) {
	e := newEnv(t)
	h := auth.NewHandler(e.auth, e.sess, e.users, auth.HandlerConfig{BaseURL: baseURL})
	mux := http.NewServeMux()
	h.Register(mux)
	requires := true
	gate := auth.MFAEnrollmentGate(func(context.Context, uuid.UUID) (bool, error) { return requires, nil })
	mux.Handle("GET /api/v1/things", h.Middleware()(gate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))))
	hh := httpx.RequestID(auth.CSRFGuard(baseURL)(mux))
	ck := e.login(t, hh)

	rec := do(hh, "GET", "/api/v1/things", "", "", ck)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"mfa_enrollment_required"`) {
		t.Fatalf("not enrolled: %d %s", rec.Code, rec.Body)
	}
	if rec := do(hh, "GET", "/api/v1/auth/me", "", "", ck); rec.Code != 200 {
		t.Fatalf("auth/me must pass the gate: %d", rec.Code)
	}
	requires = false
	if rec := do(hh, "GET", "/api/v1/things", "", "", ck); rec.Code != 204 {
		t.Fatalf("requires=false: %d", rec.Code)
	}
	// Enrolled users pass even when MFA is required.
	requires = true
	e.enroll(t, e.newMFA(t))
	ck2 := e.verifiedCookie(t, hh)
	if rec := do(hh, "GET", "/api/v1/things", "", "", ck2); rec.Code != 204 {
		t.Fatalf("enrolled user: %d %s", rec.Code, rec.Body)
	}
}

func (e *env) verifiedCookie(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	tok := e.pendingToken(t)
	m := e.newMFA(t)
	secret := e.secretOf(t, m)
	if err := m.Verify(context.Background(), tok, e.code(t, secret)); err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: "veta_session", Value: tok}
}

func (e *env) secretOf(t *testing.T, m *auth.MFA) string {
	t.Helper()
	s, err := auth.SecretForTest(context.Background(), m, e.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMFA_HTTPFlow(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	h := auth.NewHandler(e.auth, e.sess, e.users, auth.HandlerConfig{BaseURL: baseURL})
	mux := http.NewServeMux()
	h.Register(mux)
	auth.NewMFAHandler(m, h.Middleware()).Register(mux)
	hh := httpx.RequestID(auth.CSRFGuard(baseURL)(mux))
	ck := e.login(t, hh)

	rec := do(hh, "POST", "/api/v1/auth/mfa/enroll", "", baseURL, ck)
	var enr struct {
		SecretURI string `json:"secret_uri"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &enr) != nil || !strings.HasPrefix(enr.SecretURI, "otpauth://totp/") {
		t.Fatalf("enroll: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("enroll response must not be cached")
	}
	secret := secretOf(t, enr.SecretURI)
	if rec := do(hh, "POST", "/api/v1/auth/mfa/confirm", `{"code":"000000"}`, baseURL, ck); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"invalid_code"`) {
		t.Fatalf("bad confirm: %d %s", rec.Code, rec.Body)
	}
	rec = do(hh, "POST", "/api/v1/auth/mfa/confirm", `{"code":"`+e.code(t, secret)+`"}`, baseURL, ck)
	var conf struct {
		Codes []string `json:"recovery_codes"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &conf) != nil || len(conf.Codes) != 10 {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body)
	}
	e.clk.Add(30 * time.Second)

	rec = do(hh, "POST", "/api/v1/auth/login", `{"email":"ana@supellex.co","password":"`+goodPw+`"}`, baseURL)
	var pend *http.Cookie
	for _, c := range rec.Result().Cookies() {
		pend = c
	}
	if pend == nil || !strings.Contains(rec.Body.String(), `"mfa_required":true`) {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	if rec := do(hh, "GET", "/api/v1/auth/me", "", "", pend); rec.Code != 401 {
		t.Fatalf("pending session reached /me: %d", rec.Code)
	}
	if rec := do(hh, "POST", "/api/v1/auth/mfa/verify", `{"code":"123456"}`, baseURL, pend); rec.Code != 401 || !strings.Contains(rec.Body.String(), `"invalid_code"`) {
		t.Fatalf("bad verify: %d %s", rec.Code, rec.Body)
	}
	if rec := do(hh, "POST", "/api/v1/auth/mfa/verify", `{"code":"`+e.code(t, secret)+`"}`, baseURL, pend); rec.Code != 204 {
		t.Fatalf("verify: %d %s", rec.Code, rec.Body)
	}
	if rec := do(hh, "GET", "/api/v1/auth/me", "", "", pend); rec.Code != 200 {
		t.Fatalf("/me after verify: %d", rec.Code)
	}
}

func TestMFA_ConcurrentSameCodeAcceptedOnce(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	secret, _ := e.enroll(t, m)
	c := e.code(t, secret)
	toks := []string{e.pendingToken(t), e.pendingToken(t), e.pendingToken(t), e.pendingToken(t)}
	errs := make(chan error, len(toks))
	for _, tok := range toks {
		go func() { errs <- m.Verify(context.Background(), tok, c) }()
	}
	okN := 0
	for range toks {
		if err := <-errs; err == nil {
			okN++
		}
	}
	if okN != 1 {
		t.Fatalf("accepted %d times, want 1", okN)
	}
}
