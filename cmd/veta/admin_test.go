package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/f3rn4ndo09/veta/internal/platform/apitokens"
	"github.com/f3rn4ndo09/veta/internal/platform/auth"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/password"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

func TestAdminCreateUser_CLI(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	const pw = "Correct-horse-battery-9"
	var out, errb bytes.Buffer
	code := adminCreateUser(ctx, pool, " Root@Supellex.co ", "Root Admin", "admin_sistema", strings.NewReader(pw+"\n"), &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	us := users.NewService(pool)
	u, err := us.GetByEmail(ctx, "root@supellex.co")
	if err != nil {
		t.Fatal(err)
	}
	if ok, _, err := password.VerifyPassword(pw, u.PasswordHash); err != nil || !ok {
		t.Fatalf("stored password does not verify: %v", err)
	}
	roles, err := us.Roles(ctx, u.ID)
	if err != nil || len(roles) != 1 || roles[0].RoleKey != "admin_sistema" || roles[0].SedeID != nil {
		t.Fatalf("roles: %+v %v", roles, err)
	}
	var agent string
	var userID *string
	if err := pool.QueryRow(ctx, `SELECT user_agent, user_id::text FROM audit_log WHERE action='user.create'`).Scan(&agent, &userID); err != nil {
		t.Fatal(err)
	}
	if agent != "cli" || userID != nil {
		t.Fatalf("audit actor: agent=%q user=%v", agent, userID)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action='user.set_roles'`).Scan(&n)
	if n != 1 {
		t.Fatalf("role assignment audited %d times", n)
	}

	// Same email again: clear error, non-zero exit, nothing changes.
	errb.Reset()
	if code := adminCreateUser(ctx, pool, "root@supellex.co", "Otro", "admin_sistema", strings.NewReader(pw+"\n"), &out, &errb); code == 0 || !strings.Contains(errb.String(), "ya existe") {
		t.Fatalf("duplicate: exit %d %q", code, errb.String())
	}
	// Weak password and unknown role fail without creating anything.
	errb.Reset()
	if code := adminCreateUser(ctx, pool, "otro@supellex.co", "Otro", "admin_sistema", strings.NewReader("corta\n"), &out, &errb); code == 0 {
		t.Fatal("weak password accepted")
	}
	if code := adminCreateUser(ctx, pool, "otro@supellex.co", "Otro", "no_existe", strings.NewReader(pw+"\n"), &out, &errb); code == 0 {
		t.Fatal("unknown role accepted")
	}
	if _, err := us.GetByEmail(ctx, "otro@supellex.co"); err == nil {
		t.Fatal("failed attempts must not leave a user behind")
	}
}

func TestAdminResetPasswordAndMFA_CLI(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	const pw, pw2 = "Correct-horse-battery-9", "Otra-Clave-Distinta-27"
	var out, errb bytes.Buffer
	if code := adminCreateUser(ctx, pool, "root@supellex.co", "Root", "admin_sistema", strings.NewReader(pw+"\n"), &out, &errb); code != 0 {
		t.Fatalf("create: %s", errb.String())
	}
	us := users.NewService(pool)
	u, _ := us.GetByEmail(ctx, "root@supellex.co")
	if _, err := pool.Exec(ctx, `UPDATE users SET failed_logins=0, locked_until=now()+interval '1 hour', totp_enabled=true, totp_secret='\x01' WHERE id=$1`, u.ID); err != nil {
		t.Fatal(err)
	}
	sessions := auth.NewSessions(pool, time.Hour, time.Hour, nil)
	tok, err := sessions.Create(ctx, u.ID, "ip", "ua", false)
	if err != nil {
		t.Fatal(err)
	}

	if code := adminResetPassword(ctx, pool, "nadie@supellex.co", strings.NewReader(pw2+"\n"), &out, &errb); code == 0 || !strings.Contains(errb.String(), "no existe") {
		t.Fatalf("unknown email: %d %q", code, errb.String())
	}
	if code := adminResetPassword(ctx, pool, "root@supellex.co", strings.NewReader("corta\n"), &out, &errb); code == 0 {
		t.Fatal("weak password accepted")
	}
	errb.Reset()
	if code := adminResetPassword(ctx, pool, " ROOT@supellex.co", strings.NewReader(pw2+"\n"), &out, &errb); code != 0 {
		t.Fatalf("reset-password: %d %s", code, errb.String())
	}
	got, _ := us.Get(ctx, u.ID)
	if ok, _, _ := password.VerifyPassword(pw2, got.PasswordHash); !ok || got.LockedUntil != nil {
		t.Fatalf("password not reset or still locked: %v", got.LockedUntil)
	}
	if _, err := sessions.Lookup(ctx, tok); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Fatalf("sessions must be revoked: %v", err)
	}

	tok, _ = sessions.Create(ctx, u.ID, "ip", "ua", false)
	if code := adminResetMFA(ctx, pool, "root@supellex.co", &out, &errb); code != 0 {
		t.Fatalf("reset-mfa: %d %s", code, errb.String())
	}
	if got, _ := us.Get(ctx, u.ID); got.TOTPEnabled || len(got.TOTPSecret) != 0 {
		t.Fatal("mfa still enabled")
	}
	if _, err := sessions.Lookup(ctx, tok); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Fatalf("sessions must be revoked: %v", err)
	}
	for _, action := range []string{"user.password_reset", "auth.mfa_disabled"} {
		var agent, rid string
		var uid *string
		if err := pool.QueryRow(ctx, `SELECT user_agent, request_id, user_id::text FROM audit_log WHERE action=$1`, action).Scan(&agent, &rid, &uid); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if agent != "cli" || rid != "cli" || uid != nil {
			t.Fatalf("%s actor: %q %q %v", action, agent, rid, uid)
		}
	}
}

func TestAdminIssueToken_CLI(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	var out, errb bytes.Buffer
	if code := adminIssueToken(ctx, pool, "smoke", []string{"catalog:read"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	plain := strings.TrimSpace(out.String())
	if strings.Count(out.String(), "\n") != 1 || !strings.HasPrefix(plain, "vt_") {
		t.Fatalf("stdout must hold only the token line, got %q", out.String())
	}
	tok, err := apitokens.NewService(pool).Verify(ctx, plain)
	if err != nil || tok.Name != "smoke" || len(tok.Scopes) != 1 || tok.Scopes[0] != apitokens.ScopeCatalogRead {
		t.Fatalf("verify: %+v %v", tok, err)
	}
	var agent string
	if err := pool.QueryRow(ctx, `SELECT user_agent FROM audit_log WHERE action='api_token.issue'`).Scan(&agent); err != nil || agent != "cli" {
		t.Fatalf("audit actor %q: %v", agent, err)
	}
	out.Reset()
	errb.Reset()
	if code := adminIssueToken(ctx, pool, "otro", []string{"catalog:write"}, &out, &errb); code == 0 || out.Len() != 0 || errb.Len() == 0 {
		t.Fatalf("unknown scope: exit %d out %q err %q", code, out.String(), errb.String())
	}
}
