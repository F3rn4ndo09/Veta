package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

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
