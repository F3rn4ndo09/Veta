package rbac_test

import (
	"context"
	"testing"

	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/rbac"
)

var phase1Keys = []string{
	"operacion.catalogo.ver", "operacion.catalogo.crear", "operacion.catalogo.editar",
	"operacion.catalogo.precios", "operacion.catalogo.publicar", "operacion.catalogo.costos",
	"operacion.inventario.ver", "operacion.inventario.ajustar", "operacion.inventario.aprobar",
	"operacion.inventario.trasladar", "core.bodegas.ver", "core.bodegas.editar",
	"sistema.integraciones.ver", "sistema.integraciones.editar",
}

func TestCatalog_Phase1Keys(t *testing.T) {
	for _, k := range phase1Keys {
		if !rbac.Valid(k) {
			t.Errorf("%s not in catalog", k)
		}
	}
}

func TestRoleGrants_Phase1(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	has := func(role, perm string) bool {
		var ok bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM role_permissions rp JOIN roles r ON r.id = rp.role_id
			WHERE r.key = $1 AND rp.permission = $2)`, role, perm).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !has("produccion_bodega", "operacion.inventario.ajustar") {
		t.Error("produccion_bodega lacks inventario.ajustar")
	}
	if has("produccion_bodega", "operacion.inventario.aprobar") {
		t.Error("produccion_bodega must not approve adjustments")
	}
	if has("disenador", "operacion.inventario.ver") {
		t.Error("disenador must not see inventory")
	}
	if !has("disenador", "operacion.catalogo.ver") {
		t.Error("disenador lacks catalogo.ver")
	}
	if has("gerencia", "sistema.integraciones.editar") || !has("gerencia", "operacion.inventario.aprobar") {
		t.Error("gerencia grants wrong")
	}
}
