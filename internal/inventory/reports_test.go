package inventory_test

import (
	"context"
	"encoding/csv"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/inventory"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

var bogota = func() *time.Location {
	l, err := time.LoadLocation("America/Bogota")
	if err != nil {
		panic(err)
	}
	return l
}()

func nov(d int) time.Time { return time.Date(2026, 11, d, 12, 0, 0, 0, bogota) }

func date(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }

func TestKardex_OpeningBalance(t *testing.T) {
	pool := testdb.New(t)
	svc := inventory.NewService(pool)
	v := product(t, pool, "Mesa Roble", "stock", "MESA-ROBLE").Variants[0].ID
	baq := bodegaID(t, pool, "BAQ-PPAL")
	mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteEntrada, Qty: dec("10"), UnitCost: decp("100"), At: nov(1)})
	mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteSalida, Qty: dec("3"), At: nov(10)})
	mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteEntrada, Qty: dec("5"), UnitCost: decp("130"), At: nov(20)})
	k, err := svc.Kardex(context.Background(), inventory.KardexQuery{VariantID: v, BodegaIDs: []uuid.UUID{baq}, From: date(5), To: date(15)})
	if err != nil {
		t.Fatal(err)
	}
	if k.Opening.StringFixed(3) != "10.000" || len(k.Rows) != 1 || k.Rows[0].Kind != "ajuste_salida" || k.Rows[0].Qty != "-3.000" || k.Rows[0].Balance != "7.000" || k.Closing.StringFixed(3) != "7.000" {
		t.Fatalf("kardex: %+v", k)
	}
	// The last day is inclusive, in Bogotá time.
	k, err = svc.Kardex(context.Background(), inventory.KardexQuery{VariantID: v, BodegaIDs: []uuid.UUID{baq}, From: date(10), To: date(20)})
	if err != nil || len(k.Rows) != 2 || k.Closing.StringFixed(3) != "12.000" {
		t.Fatalf("inclusive range: %+v %v", k, err)
	}
	if _, err := svc.Kardex(context.Background(), inventory.KardexQuery{VariantID: v, BodegaIDs: []uuid.UUID{baq}, From: date(15), To: date(5)}); err == nil {
		t.Fatal("inverted range accepted")
	}
}

func TestValuation_PastDate(t *testing.T) {
	pool := testdb.New(t)
	svc := inventory.NewService(pool)
	v := product(t, pool, "Mesa Roble", "stock", "MESA-ROBLE").Variants[0].ID
	baq, bog := bodegaID(t, pool, "BAQ-PPAL"), bodegaID(t, pool, "BOG-PPAL")
	mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteEntrada, Qty: dec("10"), UnitCost: decp("100"), At: nov(1)})
	mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteEntrada, Qty: dec("10"), UnitCost: decp("130"), At: nov(20)})
	all := []uuid.UUID{baq, bog}
	val, err := svc.Valuation(context.Background(), date(10), all)
	if err != nil {
		t.Fatal(err)
	}
	if val.Total != "1000.00" || len(val.ByBodega) != 1 || val.ByBodega[0].Code != "BAQ-PPAL" || len(val.ByCategory) != 1 || val.ByCategory[0].Code != "MCE" {
		t.Fatalf("day 10: %+v", val)
	}
	val, err = svc.Valuation(context.Background(), date(20), all)
	if err != nil || val.Total != "2300.00" {
		t.Fatalf("day 20: %+v %v", val, err)
	}
	// In transit stock is still owned: valued at the destination.
	_, as := newUser(t, pool)
	if _, err := svc.Dispatch(as, inventory.TransferInput{FromBodegaID: baq, ToBodegaID: bog, Lines: []inventory.TransferLineInput{{VariantID: v, Qty: dec("5")}}}); err != nil {
		t.Fatal(err)
	}
	val, err = svc.Valuation(context.Background(), time.Now(), all)
	if err != nil || val.Total != "2300.00" || val.InTransit != "575.00" {
		t.Fatalf("with transit: %+v %v", val, err)
	}
	val, err = svc.Valuation(context.Background(), time.Now(), []uuid.UUID{baq})
	if err != nil || val.Total != "1725.00" {
		t.Fatalf("BAQ only: %+v %v", val, err)
	}
}

func TestStock_ScopedBySede(t *testing.T) {
	e := newHTTP(t)
	p := product(t, e.pool, "Mesa Roble", "stock", "MESA-ROBLE")
	v := p.Variants[0].ID
	baq, bog := bodegaID(t, e.pool, "BAQ-PPAL"), bodegaID(t, e.pool, "BOG-PPAL")
	mustApply(t, e.pool, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteEntrada, Qty: dec("2"), UnitCost: decp("100")})
	mustApply(t, e.pool, inventory.Movement{BodegaID: bog, VariantID: v, Kind: inventory.AjusteEntrada, Qty: dec("7"), UnitCost: decp("100")})
	_, user := e.as(t)
	const ver = "operacion.inventario.ver"
	rec := e.jsonAs(user, "GET", "/api/v1/inventory/stock", "", ver+"@BAQ")
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "BAQ-PPAL") || strings.Contains(body, "BOG-PPAL") || strings.Contains(body, "avg_cost") {
		t.Fatalf("BAQ user: %d %s", rec.Code, body)
	}
	if rec := e.jsonAs(user, "GET", "/api/v1/inventory/stock?bodega=BOG-PPAL", "", ver+"@BAQ"); rec.Code != http.StatusForbidden {
		t.Fatalf("BOG for BAQ user: %d %s", rec.Code, rec.Body)
	}
	rec = e.jsonAs(user, "GET", "/api/v1/inventory/stock?q=roble", "", ver, "operacion.catalogo.costos")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"value":"700.00"`) || !strings.Contains(rec.Body.String(), `"total":2`) {
		t.Fatalf("costs: %d %s", rec.Code, rec.Body)
	}
	if rec := e.jsonAs(user, "GET", "/api/v1/inventory/kardex?variant_id="+v.String()+"&bodega_id="+bog.String()+"&from=2026-01-01&to=2030-01-01", "", ver+"@BAQ"); rec.Code != http.StatusForbidden {
		t.Fatalf("kardex BOG for BAQ user: %d %s", rec.Code, rec.Body)
	}
	rec = e.jsonAs(user, "GET", "/api/v1/inventory/kardex?variant_id="+v.String()+"&from=2026-01-01&to=2030-01-01", "", ver+"@BAQ")
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "BOG-PPAL") || strings.Contains(rec.Body.String(), "unit_cost") {
		t.Fatalf("kardex BAQ user: %d %s", rec.Code, rec.Body)
	}
	rec = e.jsonAs(user, "GET", "/api/v1/inventory/kardex.csv?variant_id="+v.String()+"&from=2026-01-01&to=2030-01-01", "", ver)
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(rec.Body.String(), "\xef\xbb\xbf"))).ReadAll()
	if rec.Code != 200 || err != nil || len(rows) != 5 || rows[0][0] != "fecha" {
		t.Fatalf("kardex csv: %d %q %v", rec.Code, rows, err)
	}
	if rec := e.jsonAs(user, "GET", "/api/v1/inventory/valuation?at=2030-01-01", "", ver); rec.Code != http.StatusForbidden {
		t.Fatalf("valuation without costos: %d", rec.Code)
	}
	rec = e.jsonAs(user, "GET", "/api/v1/inventory/valuation?at=2030-01-01", "", ver+"@BAQ", "operacion.catalogo.costos")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"total":"200.00"`) {
		t.Fatalf("valuation BAQ: %d %s", rec.Code, rec.Body)
	}
}
