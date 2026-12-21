package inventory_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/inventory"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

var userCount int

// newUser creates a user and returns a context acting as that user.
func newUser(t *testing.T, pool *pgxpool.Pool) (uuid.UUID, context.Context) {
	t.Helper()
	userCount++
	u, err := users.NewService(pool).Create(context.Background(), users.CreateInput{
		Email: fmt.Sprintf("inv%d@supellex.co", userCount), FullName: "Usuario", Password: "Correct-horse-battery-9",
	})
	if err != nil {
		t.Fatal(err)
	}
	id := u.ID
	return id, audit.WithActor(context.Background(), audit.Actor{UserID: &id})
}

func TestApprove_AppliesAllOrNothing(t *testing.T) {
	pool := testdb.New(t)
	svc := inventory.NewService(pool)
	_, asCreator := newUser(t, pool)
	_, asApprover := newUser(t, pool)
	baq := bodegaID(t, pool, "BAQ-PPAL")
	p := product(t, pool, "Mesa Roble", "stock", "MESA-ROBLE", "MESA-PINO")
	mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: p.Variants[1].ID, Kind: inventory.AjusteEntrada, Qty: dec("1"), UnitCost: decp("10")})
	adj, err := svc.CreateAdjustment(asCreator, inventory.AdjustmentInput{BodegaID: baq, Reason: "Conteo físico", Lines: []inventory.AdjustmentLineInput{
		{VariantID: p.Variants[0].ID, Direction: inventory.Entrada, Qty: dec("5"), UnitCost: decp("100")},
		{VariantID: p.Variants[1].ID, Direction: inventory.Salida, Qty: dec("2")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if adj.Status != "borrador" || adj.Number < 1 || len(adj.Lines) != 2 {
		t.Fatalf("created: %+v", adj)
	}
	if _, err := svc.ApproveAdjustment(asApprover, adj.ID, ""); !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("approve err = %v", err)
	}
	if got := onHand(t, pool, baq, p.Variants[0].ID); got != "0.000" {
		t.Fatalf("entry applied: %s", got)
	}
	if got := onHand(t, pool, baq, p.Variants[1].ID); got != "1.000" {
		t.Fatalf("exit applied: %s", got)
	}
	again, err := svc.GetAdjustment(context.Background(), adj.ID)
	if err != nil || again.Status != "borrador" {
		t.Fatalf("status: %+v %v", again, err)
	}
	mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: p.Variants[1].ID, Kind: inventory.AjusteEntrada, Qty: dec("1"), UnitCost: decp("10")})
	done, err := svc.ApproveAdjustment(asApprover, adj.ID, "ok")
	if err != nil || done.Status != "aprobado" || done.DecidedBy == nil || done.DecisionNote != "ok" {
		t.Fatalf("approve: %+v %v", done, err)
	}
	if onHand(t, pool, baq, p.Variants[0].ID) != "5.000" || onHand(t, pool, baq, p.Variants[1].ID) != "0.000" {
		t.Fatal("balances after approval")
	}
	if _, err := svc.ApproveAdjustment(asApprover, adj.ID, ""); !errors.Is(err, inventory.ErrInvalidStatus) {
		t.Fatalf("second approve: %v", err)
	}
	var refs int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM stock_movements WHERE ref_type = 'ajuste' AND ref_id = $1`, adj.ID).Scan(&refs); err != nil || refs != 2 {
		t.Fatalf("movements = %d %v", refs, err)
	}
}

func TestSelfApproval(t *testing.T) {
	pool := testdb.New(t)
	svc := inventory.NewService(pool)
	_, asCreator := newUser(t, pool)
	p := product(t, pool, "Mesa Roble", "stock", "MESA-ROBLE")
	adj, err := svc.CreateAdjustment(asCreator, inventory.AdjustmentInput{BodegaID: bodegaID(t, pool, "BAQ-PPAL"), Reason: "Conteo", Lines: []inventory.AdjustmentLineInput{
		{VariantID: p.Variants[0].ID, Direction: inventory.Entrada, Qty: dec("1"), UnitCost: decp("1")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveAdjustment(asCreator, adj.ID, ""); !errors.Is(err, inventory.ErrSelfApproval) {
		t.Fatalf("err = %v", err)
	}
	rej, err := svc.RejectAdjustment(asCreator, adj.ID, "error de digitación")
	if err != nil || rej.Status != "rechazado" {
		t.Fatalf("reject: %+v %v", rej, err)
	}
}

func TestAdjustment_Validation(t *testing.T) {
	pool := testdb.New(t)
	svc := inventory.NewService(pool)
	_, as := newUser(t, pool)
	bp := product(t, pool, "Sofá a medida", "bajo_pedido", "SOFA-MEDIDA")
	baq := bodegaID(t, pool, "BAQ-PPAL")
	_, err := svc.CreateAdjustment(as, inventory.AdjustmentInput{BodegaID: baq, Reason: "x", Lines: []inventory.AdjustmentLineInput{
		{VariantID: bp.Variants[0].ID, Direction: inventory.Entrada, Qty: dec("1"), UnitCost: decp("1")},
	}})
	var ve *inventory.ValidationError
	if !errors.As(err, &ve) || ve.Field != "lines[0].variant_id" {
		t.Fatalf("not stockable: %v", err)
	}
	_, err = svc.CreateAdjustment(as, inventory.AdjustmentInput{BodegaID: baq, Reason: "Conteo"})
	if !errors.As(err, &ve) || ve.Field != "lines" {
		t.Fatalf("no lines: %v", err)
	}
}

func (e *httpEnv) as(t *testing.T) (uuid.UUID, string) {
	t.Helper()
	id, _ := newUser(t, e.pool)
	return id, id.String()
}

func TestEntradaRequiresCost(t *testing.T) {
	e := newHTTP(t)
	p := product(t, e.pool, "Mesa Roble", "stock", "MESA-ROBLE")
	_, user := e.as(t)
	body := `{"bodega_id":"` + bodegaID(t, e.pool, "BAQ-PPAL").String() + `","reason":"Conteo","lines":[{"variant_id":"` + p.Variants[0].ID.String() + `","direction":"entrada","qty":"2"}]}`
	rec := e.jsonAs(user, "POST", "/api/v1/inventory/adjustments", body, "operacion.inventario.ajustar")
	if rec.Code != http.StatusUnprocessableEntity || errCode(t, rec.Body.Bytes()) != "lines[0].unit_cost" {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	for _, q := range []string{`"1.234,50"`, `"-3"`, `"1e3"`, `"0.0001"`, `""`, `3`} {
		bad := strings.Replace(body, `"qty":"2"`, `"qty":`+q+`,"unit_cost":"10"`, 1)
		rec := e.jsonAs(user, "POST", "/api/v1/inventory/adjustments", bad, "operacion.inventario.ajustar")
		if rec.Code != http.StatusUnprocessableEntity || errCode(t, rec.Body.Bytes()) != "lines[0].qty" {
			t.Fatalf("qty %s: %d %s", q, rec.Code, rec.Body)
		}
	}
}

func errCode(t *testing.T, body []byte) string {
	t.Helper()
	var b struct{ Error struct{ Code string } }
	if err := json.Unmarshal(body, &b); err != nil {
		t.Fatalf("error body %q: %v", body, err)
	}
	return b.Error.Code
}

func TestSedeScope(t *testing.T) {
	e := newHTTP(t)
	p := product(t, e.pool, "Mesa Roble", "stock", "MESA-ROBLE")
	_, creator := e.as(t)
	_, approver := e.as(t)
	body := func(bodega string) string {
		return `{"bodega_id":"` + bodegaID(t, e.pool, bodega).String() + `","reason":"Conteo","lines":[{"variant_id":"` + p.Variants[0].ID.String() + `","direction":"entrada","qty":"2","unit_cost":"10"}]}`
	}
	if rec := e.jsonAs(creator, "POST", "/api/v1/inventory/adjustments", body("BOG-PPAL"), "operacion.inventario.ajustar@BAQ"); rec.Code != http.StatusForbidden {
		t.Fatalf("create in BOG: %d %s", rec.Code, rec.Body)
	}
	rec := e.jsonAs(creator, "POST", "/api/v1/inventory/adjustments", body("BOG-PPAL"), "operacion.inventario.ajustar@BOG")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var adj struct{ ID string }
	_ = json.Unmarshal(rec.Body.Bytes(), &adj)
	if rec := e.jsonAs(approver, "POST", "/api/v1/inventory/adjustments/"+adj.ID+"/approve", `{}`, "operacion.inventario.aprobar@BAQ"); rec.Code != http.StatusForbidden {
		t.Fatalf("approve from BAQ: %d %s", rec.Code, rec.Body)
	}
	if rec := e.jsonAs(creator, "POST", "/api/v1/inventory/adjustments/"+adj.ID+"/approve", `{}`, "operacion.inventario.aprobar"); rec.Code != http.StatusForbidden || errCode(t, rec.Body.Bytes()) != "self_approval" {
		t.Fatalf("self approval: %d %s", rec.Code, rec.Body)
	}
	if rec := e.jsonAs(approver, "GET", "/api/v1/inventory/adjustments?bodega=BOG-PPAL", "", "operacion.inventario.ver@BAQ"); rec.Code != http.StatusForbidden {
		t.Fatalf("list BOG from BAQ: %d %s", rec.Code, rec.Body)
	}
	if rec := e.jsonAs(approver, "GET", "/api/v1/inventory/adjustments/"+adj.ID, "", "operacion.inventario.ver@BAQ"); rec.Code != http.StatusForbidden {
		t.Fatalf("get BOG from BAQ: %d %s", rec.Code, rec.Body)
	}
	rec = e.jsonAs(approver, "GET", "/api/v1/inventory/adjustments", "", "operacion.inventario.ver@BAQ")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), adj.ID) {
		t.Fatalf("list from BAQ: %d %s", rec.Code, rec.Body)
	}
	if rec := e.jsonAs(approver, "POST", "/api/v1/inventory/adjustments/"+adj.ID+"/approve", `{"note":"ok"}`, "operacion.inventario.aprobar@BOG"); rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body)
	}
	rec = e.jsonAs(approver, "GET", "/api/v1/inventory/adjustments?bodega=BOG-PPAL", "", "operacion.inventario.ver@BOG")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"aprobado"`) {
		t.Fatalf("list BOG: %d %s", rec.Code, rec.Body)
	}
}
