package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/auth"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

const baseURL = "https://veta.supellex.test"

func (e *env) handler() http.Handler {
	h := auth.NewHandler(e.auth, e.sess, e.users, auth.HandlerConfig{BaseURL: baseURL})
	mux := http.NewServeMux()
	h.Register(mux)
	// A protected probe that reports who the audit actor is.
	mux.Handle("GET /api/v1/probe", h.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := audit.ActorFrom(r.Context())
		if a.UserID == nil || a.IP == "" || a.RequestID == "" {
			http.Error(w, "no actor", 500)
			return
		}
		w.WriteHeader(204)
	})))
	return httpx.RequestID(auth.CSRFGuard(baseURL)(mux))
}

func do(h http.Handler, method, path, body, origin string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "192.0.2.9:1234"
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func (e *env) login(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	rec := do(h, "POST", "/api/v1/auth/login", `{"email":" Ana@Supellex.co ","password":"`+goodPw+`"}`, baseURL)
	if rec.Code != 200 {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "veta_session" {
			return c
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func TestHTTP_CookieFlags(t *testing.T) {
	e := newEnv(t)
	rec := do(e.handler(), "POST", "/api/v1/auth/login", `{"email":"ana@supellex.co","password":"`+goodPw+`"}`, baseURL)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	sc := rec.Header().Get("Set-Cookie")
	for _, want := range []string{"veta_session=", "HttpOnly", "Secure", "SameSite=Strict", "Path=/"} {
		if !strings.Contains(sc, want) {
			t.Errorf("Set-Cookie %q lacks %q", sc, want)
		}
	}
	if !strings.Contains(rec.Body.String(), `"mfa_required":false`) || strings.Contains(rec.Body.String(), "password") {
		t.Fatalf("body: %s", rec.Body)
	}
}

func TestHTTP_LoginErrors(t *testing.T) {
	e := newEnv(t)
	h := e.handler()
	rec := do(h, "POST", "/api/v1/auth/login", `{"email":"nadie@x.co","password":"abc"}`, baseURL)
	if rec.Code != 401 || !strings.Contains(rec.Body.String(), "Correo o contraseña incorrectos") {
		t.Fatalf("invalid: %d %s", rec.Code, rec.Body)
	}
	if rec = do(h, "POST", "/api/v1/auth/login", `{not json`, baseURL); rec.Code != 400 {
		t.Fatalf("bad json: %d", rec.Code)
	}
	big := `{"email":"a@b.co","password":"` + strings.Repeat("x", 20000) + `"}`
	if rec = do(h, "POST", "/api/v1/auth/login", big, baseURL); rec.Code != 400 && rec.Code != 413 {
		t.Fatalf("oversize body: %d", rec.Code)
	}
	for i := 0; i < 5; i++ {
		do(h, "POST", "/api/v1/auth/login", `{"email":"ana@supellex.co","password":"mala-clave-larga"}`, baseURL)
	}
	rec = do(h, "POST", "/api/v1/auth/login", `{"email":"ana@supellex.co","password":"`+goodPw+`"}`, baseURL)
	if rec.Code != 429 || !strings.Contains(rec.Body.String(), "Cuenta bloqueada temporalmente. Intente más tarde.") {
		t.Fatalf("locked: %d %s", rec.Code, rec.Body)
	}
}

func TestCSRF_ForeignOriginRejected(t *testing.T) {
	e := newEnv(t)
	h := e.handler()
	body := `{"email":"ana@supellex.co","password":"` + goodPw + `"}`
	for _, origin := range []string{"https://evil.example", "null", "", "http://veta.supellex.test", "https://veta.supellex.test.evil.example"} {
		if rec := do(h, "POST", "/api/v1/auth/login", body, origin); rec.Code != 403 {
			t.Errorf("origin %q: got %d, want 403", origin, rec.Code)
		}
	}
	if rec := do(h, "POST", "/api/v1/auth/login", body, "HTTPS://Veta.Supellex.test"); rec.Code != 200 {
		t.Errorf("same origin in other case: %d", rec.Code)
	}
	ck := e.login(t, h)
	if rec := do(h, "POST", "/api/v1/auth/logout", "", "https://evil.example", ck); rec.Code != 403 {
		t.Errorf("logout with foreign origin: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/v1/auth/me", "", "https://evil.example", ck); rec.Code != 200 {
		t.Errorf("GET is not subject to the guard: %d", rec.Code)
	}
}

func TestMiddleware_InactiveUserRejected(t *testing.T) {
	e := newEnv(t)
	h := e.handler()
	ck := e.login(t, h)
	if rec := do(h, "GET", "/api/v1/probe", "", "", ck); rec.Code != 204 {
		t.Fatalf("active user (actor must be set): %d %s", rec.Code, rec.Body)
	}
	if err := e.users.SetActive(context.Background(), e.user.ID, false); err != nil {
		t.Fatal(err)
	}
	if rec := do(h, "GET", "/api/v1/probe", "", "", ck); rec.Code != 401 {
		t.Fatalf("inactive user: %d", rec.Code)
	}
}

func TestMiddleware_NoCookieAndMFAPending(t *testing.T) {
	e := newEnv(t)
	h := e.handler()
	if rec := do(h, "GET", "/api/v1/auth/me", "", ""); rec.Code != 401 {
		t.Fatalf("no cookie: %d", rec.Code)
	}
	tok, err := e.sess.Create(context.Background(), e.user.ID, "192.0.2.9", "ua", true)
	if err != nil {
		t.Fatal(err)
	}
	ck := &http.Cookie{Name: "veta_session", Value: tok}
	if rec := do(h, "GET", "/api/v1/auth/me", "", "", ck); rec.Code != 401 {
		t.Fatalf("mfa pending on /me: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/v1/auth/logout", "", baseURL, ck); rec.Code != 204 {
		t.Fatalf("logout while mfa pending: %d", rec.Code)
	}
}

func TestHTTP_LogoutRevokesAndAudits(t *testing.T) {
	e := newEnv(t)
	h := e.handler()
	ck := e.login(t, h)
	rec := do(h, "POST", "/api/v1/auth/logout", "", baseURL, ck)
	if rec.Code != 204 || !strings.Contains(rec.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("logout: %d %q", rec.Code, rec.Header().Get("Set-Cookie"))
	}
	if rec := do(h, "GET", "/api/v1/auth/me", "", "", ck); rec.Code != 401 {
		t.Fatalf("session still valid: %d", rec.Code)
	}
	if e.auditCount(t, "auth.logout") != 1 {
		t.Fatal("auth.logout not audited")
	}
}

func TestHTTP_MeReturnsUserWithoutSecrets(t *testing.T) {
	e := newEnv(t)
	h := e.handler()
	ck := e.login(t, h)
	rec := do(h, "GET", "/api/v1/auth/me", "", "", ck)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "ana@supellex.co") {
		t.Fatalf("me: %d %s", rec.Code, rec.Body)
	}
	for _, bad := range []string{"password", "argon2", "totp_secret"} {
		if strings.Contains(rec.Body.String(), bad) {
			t.Fatalf("leaks %q: %s", bad, rec.Body)
		}
	}
}
