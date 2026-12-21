package auth_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/f3rn4ndo09/veta/internal/platform/auth"
)

func TestSessions_ListRevokeByIDAndOthers(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	tok1, err := e.sess.Create(ctx, e.user.ID, "10.0.0.1", "Mozilla/5.0 (Windows NT 10.0) Chrome/130", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.sess.Create(ctx, e.user.ID, "10.0.0.2", "Mozilla/5.0 (iPhone) Safari", false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.sess.Create(ctx, e.user.ID, "10.0.0.3", "curl/8", false); err != nil {
		t.Fatal(err)
	}
	list, err := e.sess.ListForUser(ctx, e.user.ID)
	if err != nil || len(list) != 3 || list[0].IP == "" {
		t.Fatalf("list = %+v %v", list, err)
	}
	cur, _ := e.sess.Lookup(ctx, tok1)
	stranger := testdbUser(t, e)
	if err := e.sess.RevokeByID(ctx, stranger, list[1].ID); !errors.Is(err, auth.ErrSessionNotFound) {
		t.Fatalf("revoke other user's session err = %v", err)
	}
	var target = list[0].ID
	if target == cur.ID {
		target = list[1].ID
	}
	if err := e.sess.RevokeByID(ctx, e.user.ID, target); err != nil {
		t.Fatal(err)
	}
	n, err := e.sess.RevokeOthers(ctx, e.user.ID, cur.ID)
	if err != nil || n != 1 {
		t.Fatalf("revoke others = %d %v", n, err)
	}
	list, _ = e.sess.ListForUser(ctx, e.user.ID)
	if len(list) != 1 || list[0].ID != cur.ID {
		t.Fatalf("remaining = %+v", list)
	}
}

func testdbUser(t *testing.T, e *env) (id [16]byte) {
	t.Helper()
	if err := e.pool.QueryRow(context.Background(),
		`INSERT INTO users (email, full_name, password_hash) VALUES ('x@y.co', 'X', 'x') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestMFA_DisableSelf(t *testing.T) {
	e := newEnv(t)
	m := e.newMFA(t)
	secret, _ := e.enroll(t, m)
	ctx := context.Background()
	if err := m.DisableSelf(ctx, e.user.ID, "wrong password", e.code(t, secret)); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("bad password err = %v", err)
	}
	if err := m.DisableSelf(ctx, e.user.ID, goodPw, "000000"); !errors.Is(err, auth.ErrInvalidCode) {
		t.Fatalf("bad code err = %v", err)
	}
	if err := m.DisableSelf(ctx, e.user.ID, goodPw, e.code(t, secret)); err != nil {
		t.Fatal(err)
	}
	u, _ := e.users.Get(ctx, e.user.ID)
	if u.TOTPEnabled || e.auditCount(t, "auth.mfa_disabled") != 1 {
		t.Fatalf("still enabled or not audited: %+v", u)
	}
}

func TestQRDataURI(t *testing.T) {
	e := newEnv(t)
	uri, err := e.newMFA(t).BeginEnroll(context.Background(), e.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	qr, err := auth.QRDataURI(uri)
	if err != nil || !strings.HasPrefix(qr, "data:image/png;base64,") || len(qr) < 200 {
		t.Fatalf("qr = %.40s… %v", qr, err)
	}
	if _, err := auth.QRDataURI("https://evil.example"); err == nil {
		t.Fatal("non-otpauth URI accepted")
	}
}
