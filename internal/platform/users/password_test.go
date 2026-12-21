package users_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/password"
)

const newPw = "Nueva-Clave-Larga-2027"

func TestResetPassword_Admin(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	admin := s.user("admin_sistema")
	target := s.user("asesor_comercial")
	ack, tck := s.login(admin), s.loginRaw(target)
	// A locked target is unlocked by the reset.
	if _, err := s.pool.Exec(ctx, `UPDATE users SET failed_logins=3, locked_until=$2 WHERE id=$1`, target.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/users/" + target.ID.String() + "/password"
	if rec := s.do("POST", path, `{"password":"corta"}`, ack); rec.Code != 400 || code(t, rec) != "invalid_request" {
		t.Fatalf("weak password: %d %s", rec.Code, rec.Body)
	}
	if rec := s.do("POST", path, `{"password":"`+newPw+`"}`, ack); rec.Code != 204 {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	got, _ := s.us.Get(ctx, target.ID)
	if ok, _, _ := password.VerifyPassword(newPw, got.PasswordHash); !ok {
		t.Fatal("password not replaced")
	}
	if got.FailedLogins != 0 || got.LockedUntil != nil {
		t.Fatalf("lockout not cleared: %d %v", got.FailedLogins, got.LockedUntil)
	}
	if rec := s.do("GET", "/api/v1/auth/me", "", tck); rec.Code != 401 {
		t.Fatalf("target sessions must be revoked: %d", rec.Code)
	}
	if s.auditCount("user.password_reset") != 1 {
		t.Fatal("reset not audited")
	}
	var after string
	_ = s.pool.QueryRow(ctx, `SELECT coalesce(before::text,'')||coalesce(after::text,'') FROM audit_log WHERE action='user.password_reset'`).Scan(&after)
	if strings.Contains(after, "argon2") || strings.Contains(after, newPw) || strings.Contains(after, "password_hash") {
		t.Fatalf("password data in audit: %s", after)
	}
	if rec := s.do("POST", "/api/v1/users/"+uuid.NewString()+"/password", `{"password":"`+newPw+`"}`, ack); rec.Code != 404 {
		t.Fatalf("unknown user: %d", rec.Code)
	}
	// Own password: only through the self-service route (current password).
	if rec := s.do("POST", "/api/v1/users/"+admin.ID.String()+"/password", `{"password":"`+newPw+`"}`, ack); rec.Code != 400 {
		t.Fatalf("self reset: %d %s", rec.Code, rec.Body)
	}
}

func TestResetPassword_PrivilegeRules(t *testing.T) {
	s := newStack(t)
	ack := s.login(s.user("admin_sistema"))
	s.grant(ack, "compras", `"sistema.usuarios.editar","core.terceros.ver"`)
	s.grant(ack, "disenador", `"core.terceros.ver"`)
	ock := s.login(s.user("compras"))
	otherAdmin := s.user("admin_sistema")
	broad := s.user("asesor_comercial")
	small := s.user("disenador")
	body := `{"password":"` + newPw + `"}`
	for _, target := range []uuid.UUID{otherAdmin.ID, broad.ID} {
		rec := s.do("POST", "/api/v1/users/"+target.String()+"/password", body, ock)
		if rec.Code != 403 || code(t, rec) != "insufficient_privilege" {
			t.Fatalf("reset of an uncovered user: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := s.do("POST", "/api/v1/users/"+small.ID.String()+"/password", body, ock); rec.Code != 204 {
		t.Fatalf("reset of a covered user: %d %s", rec.Code, rec.Body)
	}
	// Without sistema.usuarios.editar.
	if rec := s.do("POST", "/api/v1/users/"+small.ID.String()+"/password", body, s.loginRaw(broad)); rec.Code != 403 {
		t.Fatalf("asesor resetting a password: %d", rec.Code)
	}
}

func TestUsersList_OffsetBounds(t *testing.T) {
	s := newStack(t)
	ack := s.login(s.user("admin_sistema"))
	for q, want := range map[string]int{
		"offset=1000000": 200, "offset=1000001": 400, "offset=4294967296": 400, "limit=4294967296": 200,
	} {
		if rec := s.do("GET", "/api/v1/users?"+q, "", ack); rec.Code != want {
			t.Errorf("%s: %d %s", q, rec.Code, rec.Body)
		}
	}
	if _, _, err := s.us.List(context.Background(), "", 1<<40, 1<<40); err != nil {
		t.Fatal(err)
	}
}
