package auth_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/f3rn4ndo09/veta/internal/platform/auth"
	"github.com/f3rn4ndo09/veta/internal/platform/password"
)

const otherPw = "Otra-Clave-Segura-2027"

func TestChangePassword_HTTP(t *testing.T) {
	e := newEnv(t)
	h := e.handler()
	ck, other := e.login(t, h), e.login(t, h)
	ctx := context.Background()

	for _, tc := range []struct{ body, code string }{
		{`{"current_password":"mala","new_password":"` + otherPw + `"}`, "invalid_current_password"},
		{`{"current_password":"` + goodPw + `","new_password":"corta"}`, "invalid_request"},
		{`{"current_password":"` + goodPw + `"}`, "bad_request"},
	} {
		rec := do(h, "POST", "/api/v1/auth/password", tc.body, baseURL, ck)
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"`+tc.code+`"`) {
			t.Fatalf("%s: %d %s", tc.body, rec.Code, rec.Body)
		}
	}
	if rec := do(h, "POST", "/api/v1/auth/password", `{"current_password":"`+goodPw+`","new_password":"`+otherPw+`"}`, baseURL); rec.Code != 401 {
		t.Fatalf("without a session: %d", rec.Code)
	}
	rec := do(h, "POST", "/api/v1/auth/password", `{"current_password":"`+goodPw+`","new_password":"`+otherPw+`"}`, baseURL, ck)
	if rec.Code != 204 {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	u, _ := e.users.Get(ctx, e.user.ID)
	if ok, _, _ := password.VerifyPassword(otherPw, u.PasswordHash); !ok {
		t.Fatal("password not changed")
	}
	if rec := do(h, "GET", "/api/v1/auth/me", "", "", ck); rec.Code != 200 {
		t.Fatalf("current session must survive: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/v1/auth/me", "", "", other); rec.Code != 401 {
		t.Fatalf("other sessions must be revoked: %d", rec.Code)
	}
	if e.auditCount(t, "auth.password_changed") != 1 || e.auditCount(t, "auth.password_change_failed") != 1 {
		t.Fatalf("audit: changed=%d failed=%d", e.auditCount(t, "auth.password_changed"), e.auditCount(t, "auth.password_change_failed"))
	}
	rows, _ := e.pool.Query(ctx, `SELECT coalesce(before::text,'')||coalesce(after::text,'') FROM audit_log`)
	defer rows.Close()
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		if strings.Contains(s, otherPw) || strings.Contains(s, goodPw) || strings.Contains(s, "argon2") || strings.Contains(s, "mala") {
			t.Fatalf("password data in audit: %s", s)
		}
	}
}

func TestChangePassword_WrongCurrentCountsTowardLockout(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	res, err := e.auth.Login(ctx, "ana@supellex.co", goodPw, "ip", "ua")
	if err != nil {
		t.Fatal(err)
	}
	s, _ := e.sess.Lookup(ctx, res.Token)
	for i := 0; i < 5; i++ {
		if err := e.auth.ChangePassword(ctx, e.user.ID, s.ID, "mala-clave", otherPw); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if err := e.auth.ChangePassword(ctx, e.user.ID, s.ID, goodPw, otherPw); !errors.Is(err, auth.ErrLocked) {
		t.Fatalf("right password while locked: %v", err)
	}
}
