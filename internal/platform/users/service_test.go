package users_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/password"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

const goodPw = "Muebles-Barranquilla-76"

func newSvc(t *testing.T) (*users.Service, context.Context) {
	t.Helper()
	pool := testdb.New(t)
	actor := uuid.New()
	ctx := audit.WithActor(context.Background(), audit.Actor{UserID: &actor, IP: "10.0.0.9"})
	return users.NewService(pool), ctx
}

func TestCreate_NormalizesEmailAndAudits(t *testing.T) {
	svc, ctx := newSvc(t)
	u, err := svc.Create(ctx, users.CreateInput{Email: "  Ana@Supellex.co ", FullName: "Ana Pérez", Password: goodPw})
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "ana@supellex.co" || !u.Active {
		t.Fatalf("user = %+v", u)
	}
	got, err := svc.GetByEmail(ctx, "ANA@supellex.co")
	if err != nil || got.ID != u.ID {
		t.Fatalf("GetByEmail = %+v, %v", got, err)
	}
	ok, _, err := password.VerifyPassword(goodPw, got.PasswordHash)
	if err != nil || !ok {
		t.Fatalf("stored hash does not verify: %v", err)
	}

	b, _ := json.Marshal(u)
	if strings.Contains(string(b), "password") || strings.Contains(string(b), "totp_secret") || strings.Contains(string(b), "argon2") {
		t.Errorf("JSON leaks secrets: %s", b)
	}

	evs, total, err := audit.List(ctx, svc.Pool(), audit.Filter{Entity: "user", EntityID: u.ID.String()})
	if err != nil || total != 1 {
		t.Fatalf("audit = %v, %d, %v", evs, total, err)
	}
	if evs[0].Action != "user.create" || evs[0].UserID == nil {
		t.Errorf("event = %+v", evs[0])
	}
	if s := string(evs[0].After); strings.Contains(s, "argon2") || strings.Contains(s, "password_hash") || !strings.Contains(s, "ana@supellex.co") {
		t.Errorf("after = %s", s)
	}
}

func TestCreate_DuplicateEmail(t *testing.T) {
	svc, ctx := newSvc(t)
	if _, err := svc.Create(ctx, users.CreateInput{Email: "ana@supellex.co", FullName: "Ana", Password: goodPw}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Create(ctx, users.CreateInput{Email: " ANA@Supellex.CO", FullName: "Otra", Password: goodPw})
	if !errors.Is(err, users.ErrEmailTaken) {
		t.Fatalf("err = %v, want ErrEmailTaken", err)
	}
	_, total, _ := audit.List(ctx, svc.Pool(), audit.Filter{Entity: "user"})
	if total != 1 {
		t.Errorf("failed create left %d audit rows, want 1", total)
	}
}

func TestCreate_Validation(t *testing.T) {
	svc, ctx := newSvc(t)
	for name, in := range map[string]users.CreateInput{
		"weak password": {Email: "a@b.co", FullName: "A", Password: "corta"},
		"pw has email":  {Email: "ana@supellex.co", FullName: "A", Password: "x-ana@supellex.co-x"},
		"empty name":    {Email: "a@b.co", FullName: " ", Password: goodPw},
		"bad email":     {Email: "no-es-correo", FullName: "A", Password: goodPw},
	} {
		if _, err := svc.Create(ctx, in); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestGetListSetActiveSetPassword(t *testing.T) {
	svc, ctx := newSvc(t)
	if _, err := svc.Get(ctx, uuid.New()); !errors.Is(err, users.ErrNotFound) {
		t.Errorf("Get missing = %v", err)
	}
	if _, err := svc.GetByEmail(ctx, "nadie@x.co"); !errors.Is(err, users.ErrNotFound) {
		t.Errorf("GetByEmail missing = %v", err)
	}
	a, _ := svc.Create(ctx, users.CreateInput{Email: "ana@supellex.co", FullName: "Ana", Password: goodPw})
	_, _ = svc.Create(ctx, users.CreateInput{Email: "luis@supellex.co", FullName: "Luis", Password: goodPw})

	list, total, err := svc.List(ctx, "ana", 10, 0)
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != a.ID {
		t.Fatalf("List = %v, %d, %v", list, total, err)
	}
	if _, total, _ = svc.List(ctx, "", 1, 0); total != 2 {
		t.Errorf("total = %d, want 2", total)
	}

	if err := svc.SetActive(ctx, a.ID, false); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.Get(ctx, a.ID)
	if got.Active || !got.UpdatedAt.After(a.UpdatedAt) {
		t.Errorf("after SetActive: %+v (created updated_at %v)", got, a.UpdatedAt)
	}
	if err := svc.SetActive(ctx, uuid.New(), false); !errors.Is(err, users.ErrNotFound) {
		t.Errorf("SetActive missing = %v", err)
	}

	if err := svc.SetPassword(ctx, a.ID, "short"); err == nil {
		t.Error("weak password accepted")
	}
	if err := svc.SetPassword(ctx, a.ID, "Otra-Clave-Larga-99"); err != nil {
		t.Fatal(err)
	}
	got, _ = svc.Get(ctx, a.ID)
	if ok, _, _ := password.VerifyPassword("Otra-Clave-Larga-99", got.PasswordHash); !ok {
		t.Error("new password does not verify")
	}

	evs, _, _ := audit.List(ctx, svc.Pool(), audit.Filter{Entity: "user", EntityID: a.ID.String()})
	actions := map[string]bool{}
	for _, e := range evs {
		actions[e.Action] = true
		if strings.Contains(string(e.Before), "argon2") || strings.Contains(string(e.After), "argon2") {
			t.Errorf("hash leaked in audit: %+v", e)
		}
	}
	for _, want := range []string{"user.create", "user.set_active", "user.password_reset"} {
		if !actions[want] {
			t.Errorf("missing audit action %s (have %v)", want, actions)
		}
	}
}
