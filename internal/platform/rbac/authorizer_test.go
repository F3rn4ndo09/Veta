package rbac_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/rbac"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

func newUser(t *testing.T, us *users.Service, email string, roles ...users.AssignmentInput) users.User {
	t.Helper()
	ctx := context.Background()
	u, err := us.Create(ctx, users.CreateInput{Email: email, FullName: "Test", Password: "Correct-horse-battery-9"})
	if err != nil {
		t.Fatal(err)
	}
	if err := us.SetRoles(ctx, u.ID, roles); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestCan_SedeScoped(t *testing.T) {
	pool := testdb.New(t)
	us := users.NewService(pool)
	az := rbac.NewAuthorizer(pool)
	ctx := context.Background()
	baq, bog := testdb.SedeID(t, pool, "BAQ"), testdb.SedeID(t, pool, "BOG")

	asesor := newUser(t, us, "asesor@supellex.co", users.AssignmentInput{RoleKey: "asesor_comercial", SedeID: &baq})
	can := func(id uuid.UUID, p rbac.Permission, sede *uuid.UUID) bool {
		t.Helper()
		ok, err := az.Can(ctx, id, p, sede)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !can(asesor.ID, rbac.TercerosVer, &baq) {
		t.Error("asesor must see terceros in BAQ")
	}
	if can(asesor.ID, rbac.TercerosVer, &bog) {
		t.Error("asesor scoped to BAQ must not see terceros in BOG")
	}
	if !can(asesor.ID, rbac.TercerosVer, nil) {
		t.Error("nil scope means any assignment")
	}
	if can(asesor.ID, rbac.TercerosExportar, &baq) {
		t.Error("asesor has no export permission")
	}

	global := newUser(t, us, "global@supellex.co", users.AssignmentInput{RoleKey: "asesor_comercial"})
	if !can(global.ID, rbac.TercerosVer, &bog) || !can(global.ID, rbac.TercerosVer, &baq) {
		t.Error("global assignment covers every sede")
	}

	admin := newUser(t, us, "admin@supellex.co", users.AssignmentInput{RoleKey: "admin_sistema"})
	if !can(admin.ID, rbac.SedesCrear, &bog) {
		t.Error("admin_sistema holds every catalog permission")
	}
	if can(admin.ID, rbac.Permission("no.existe.ver"), nil) {
		t.Error("admin_sistema must not pass for keys outside the catalog")
	}

	if err := us.SetActive(ctx, asesor.ID, false); err != nil {
		t.Fatal(err)
	}
	if can(asesor.ID, rbac.TercerosVer, &baq) {
		t.Error("inactive users never pass")
	}
	if can(uuid.New(), rbac.TercerosVer, nil) {
		t.Error("unknown users never pass")
	}
}

func TestAccess_PermissionsAndSedes(t *testing.T) {
	pool := testdb.New(t)
	us := users.NewService(pool)
	az := rbac.NewAuthorizer(pool)
	baq := testdb.SedeID(t, pool, "BAQ")
	u := newUser(t, us, "a@supellex.co", users.AssignmentInput{RoleKey: "asesor_comercial", SedeID: &baq})
	acc, err := az.Access(context.Background(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if acc.AllSedes || len(acc.Sedes) != 1 || acc.Sedes[0] != baq {
		t.Fatalf("sedes: %+v", acc)
	}
	want := []string{"core.bodegas.ver", "core.sedes.ver", "core.terceros.crear", "core.terceros.editar", "core.terceros.ver", "operacion.catalogo.ver", "operacion.inventario.ver"}
	if len(acc.Permissions) != len(want) {
		t.Fatalf("permissions: %v", acc.Permissions)
	}
	for i, k := range want {
		if acc.Permissions[i] != k {
			t.Fatalf("permissions not sorted/complete: %v", acc.Permissions)
		}
	}
}

// Deactivating a sede revokes the access scoped to it; global assignments
// are unaffected.
func TestCan_InactiveSedeRevokesScopedAccess(t *testing.T) {
	pool := testdb.New(t)
	us := users.NewService(pool)
	az := rbac.NewAuthorizer(pool)
	ctx := context.Background()
	baq := testdb.SedeID(t, pool, "BAQ")
	scoped := newUser(t, us, "scoped@supellex.co", users.AssignmentInput{RoleKey: "asesor_comercial", SedeID: &baq})
	global := newUser(t, us, "glob@supellex.co", users.AssignmentInput{RoleKey: "asesor_comercial"})
	can := func(id uuid.UUID, sede *uuid.UUID) bool {
		ok, err := az.Can(ctx, id, rbac.TercerosVer, sede)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !can(scoped.ID, &baq) || !can(scoped.ID, nil) {
		t.Fatal("scoped user must see terceros in BAQ")
	}
	if _, err := pool.Exec(ctx, `UPDATE sedes SET active = false WHERE id = $1`, baq); err != nil {
		t.Fatal(err)
	}
	if can(scoped.ID, &baq) || can(scoped.ID, nil) {
		t.Error("inactive sede must revoke scoped access")
	}
	if !can(global.ID, &baq) || !can(global.ID, nil) {
		t.Error("global assignment unaffected")
	}
	acc, err := az.Access(ctx, scoped.ID)
	if err != nil || len(acc.Sedes) != 0 || len(acc.Permissions) != 0 {
		t.Fatalf("access: %+v %v", acc, err)
	}
}
