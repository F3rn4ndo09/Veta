package inventory_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/catalog"
	"github.com/f3rn4ndo09/veta/internal/core/bodegas"
	"github.com/f3rn4ndo09/veta/internal/inventory"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func decp(s string) *decimal.Decimal { d := dec(s); return &d }

func bodegaID(t *testing.T, pool *pgxpool.Pool, code string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(context.Background(), `SELECT id FROM bodegas WHERE code = $1`, code).Scan(&id); err != nil {
		t.Fatalf("bodega %s: %v", code, err)
	}
	return id
}

// product creates a product of the given item type with one variant per sku.
func product(t *testing.T, pool *pgxpool.Pool, name, itemType string, skus ...string) catalog.Product {
	t.Helper()
	var cat uuid.UUID
	if err := pool.QueryRow(context.Background(), `SELECT id FROM categories WHERE code = 'MCE'`).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	in := catalog.ProductInput{CategoryID: cat, Name: name, ItemType: itemType}
	for _, s := range skus {
		in.Variants = append(in.Variants, catalog.VariantInput{SKU: s})
	}
	p, err := catalog.NewService(pool).CreateProduct(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func apply(t *testing.T, pool *pgxpool.Pool, m inventory.Movement) (inventory.MovementResult, error) {
	t.Helper()
	var res inventory.MovementResult
	err := db.InTx(context.Background(), pool, func(tx pgx.Tx) (err error) {
		res, err = inventory.Ledger{}.Apply(context.Background(), tx, m)
		return err
	})
	return res, err
}

func mustApply(t *testing.T, pool *pgxpool.Pool, m inventory.Movement) inventory.MovementResult {
	t.Helper()
	res, err := apply(t, pool, m)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func onHand(t *testing.T, pool *pgxpool.Pool, bodega, variant uuid.UUID) string {
	t.Helper()
	var q decimal.Decimal
	err := pool.QueryRow(context.Background(), `SELECT on_hand FROM stock_balances WHERE bodega_id = $1 AND variant_id = $2`, bodega, variant).Scan(&q)
	if errors.Is(err, pgx.ErrNoRows) {
		return "0.000"
	}
	if err != nil {
		t.Fatal(err)
	}
	return q.StringFixed(3)
}

func TestAverageCost(t *testing.T) {
	pool := testdb.New(t)
	v := product(t, pool, "Mesa Roble", "stock", "MESA-ROBLE").Variants[0].ID
	baq := bodegaID(t, pool, "BAQ-PPAL")
	r := mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteEntrada, Qty: dec("10"), UnitCost: decp("100")})
	if r.AvgCostAfter.StringFixed(4) != "100.0000" {
		t.Fatalf("avg after first entry = %s", r.AvgCostAfter)
	}
	r = mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteEntrada, Qty: dec("5"), UnitCost: decp("130")})
	if r.AvgCostAfter.StringFixed(4) != "110.0000" {
		t.Fatalf("avg after second entry = %s", r.AvgCostAfter)
	}
	r = mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteSalida, Qty: dec("3")})
	if r.AvgCostAfter.StringFixed(4) != "110.0000" || r.UnitCost.StringFixed(4) != "110.0000" || r.BalanceAfter.StringFixed(3) != "12.000" {
		t.Fatalf("after exit: %+v", r)
	}
	// Rounding: 1 @ 1 + 2 @ 2 → 5/3 = 1.6667 (half-even to 4 places).
	v2 := product(t, pool, "Mesa Pino", "insumo", "MESA-PINO").Variants[0].ID
	mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v2, Kind: inventory.AjusteEntrada, Qty: dec("1"), UnitCost: decp("1")})
	r = mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v2, Kind: inventory.AjusteEntrada, Qty: dec("2"), UnitCost: decp("2")})
	if r.AvgCostAfter.StringFixed(4) != "1.6667" {
		t.Fatalf("rounded avg = %s", r.AvgCostAfter)
	}
}

func TestNoNegativeStock(t *testing.T) {
	pool := testdb.New(t)
	v := product(t, pool, "Mesa Roble", "stock", "MESA-ROBLE").Variants[0].ID
	baq := bodegaID(t, pool, "BAQ-PPAL")
	mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteEntrada, Qty: dec("2"), UnitCost: decp("100")})
	if _, err := apply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteSalida, Qty: dec("3")}); !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("err = %v", err)
	}
	if got := onHand(t, pool, baq, v); got != "2.000" {
		t.Fatalf("on hand = %s", got)
	}
	bog := bodegaID(t, pool, "BOG-PPAL")
	if _, err := apply(t, pool, inventory.Movement{BodegaID: bog, VariantID: v, Kind: inventory.AjusteSalida, Qty: dec("1")}); !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("empty bodega err = %v", err)
	}
	if _, err := apply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteSalida, Qty: dec("0")}); err == nil {
		t.Fatal("zero quantity accepted")
	}
}

func TestConcurrentLastUnit(t *testing.T) {
	pool := testdb.New(t)
	v := product(t, pool, "Mesa Roble", "stock", "MESA-ROBLE").Variants[0].ID
	baq := bodegaID(t, pool, "BAQ-PPAL")
	mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteEntrada, Qty: dec("1"), UnitCost: decp("100")})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	start := make(chan struct{})
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = db.InTx(context.Background(), pool, func(tx pgx.Tx) error {
				_, err := inventory.Ledger{}.Apply(context.Background(), tx, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteSalida, Qty: dec("1")})
				return err
			})
		}()
	}
	close(start)
	wg.Wait()
	var failed int
	for _, err := range errs {
		switch {
		case err == nil:
		case errors.Is(err, inventory.ErrInsufficientStock):
			failed++
		default:
			t.Fatalf("unexpected: %v", err)
		}
	}
	if failed != 1 || onHand(t, pool, baq, v) != "0.000" {
		t.Fatalf("failed = %d, on hand = %s", failed, onHand(t, pool, baq, v))
	}
}

func TestNotStockable(t *testing.T) {
	pool := testdb.New(t)
	v := product(t, pool, "Sofá a medida", "bajo_pedido", "SOFA-MEDIDA").Variants[0].ID
	_, err := apply(t, pool, inventory.Movement{BodegaID: bodegaID(t, pool, "BAQ-PPAL"), VariantID: v, Kind: inventory.AjusteEntrada, Qty: dec("1"), UnitCost: decp("1")})
	if !errors.Is(err, inventory.ErrNotStockable) {
		t.Fatalf("err = %v", err)
	}
}

func TestInitialBalances_AllOrNothing(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	product(t, pool, "Mesa Roble", "stock", "MESA-ROBLE")
	svc := inventory.NewService(pool)
	csv := "sku,bodega,cantidad,costo_unitario\nMESA-ROBLE,BAQ-PPAL,4,250000\nNO-EXISTE,BAQ-PPAL,1,10\nMESA-ROBLE,XXX-PPAL,1,10\nMESA-ROBLE,BOG-PPAL,1.5,abc\n"
	rep, err := svc.ImportInitialBalances(ctx, strings.NewReader(csv), nil)
	if !errors.Is(err, inventory.ErrInvalidImport) {
		t.Fatalf("err = %v", err)
	}
	want := []string{"línea 3: SKU no existe", "línea 4: bodega no existe", "línea 5: costo_unitario"}
	if len(rep.Errors) != 3 {
		t.Fatalf("errors = %q", rep.Errors)
	}
	for i, w := range want {
		if !strings.HasPrefix(rep.Errors[i], w) {
			t.Fatalf("errors = %q", rep.Errors)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM stock_movements`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("movements = %d %v", n, err)
	}
	rep, err = svc.ImportInitialBalances(ctx, strings.NewReader("sku,bodega,cantidad,costo_unitario\nMESA-ROBLE,BAQ-PPAL,4,250000\n"), nil)
	if err != nil || rep.Applied != 1 {
		t.Fatalf("valid import: %+v %v", rep, err)
	}
	if _, err := svc.ImportInitialBalances(ctx, strings.NewReader("codigo,bodega\n"), nil); !errors.Is(err, inventory.ErrInvalidImport) {
		t.Fatalf("bad header: %v", err)
	}
}

func TestMovements_AppendOnly(t *testing.T) {
	pool := testdb.New(t)
	v := product(t, pool, "Mesa Roble", "stock", "MESA-ROBLE").Variants[0].ID
	mustApply(t, pool, inventory.Movement{BodegaID: bodegaID(t, pool, "BAQ-PPAL"), VariantID: v, Kind: inventory.AjusteEntrada, Qty: dec("1"), UnitCost: decp("1")})
	if _, err := pool.Exec(context.Background(), `UPDATE stock_movements SET qty = 100`); err == nil {
		t.Fatal("update allowed")
	}
	if _, err := pool.Exec(context.Background(), `DELETE FROM stock_movements`); err == nil {
		t.Fatal("delete allowed")
	}
}

func TestBodegaDeactivate_WithStock(t *testing.T) {
	pool := testdb.New(t)
	v := product(t, pool, "Mesa Roble", "stock", "MESA-ROBLE").Variants[0].ID
	baq := bodegaID(t, pool, "BAQ-PPAL")
	mustApply(t, pool, inventory.Movement{BodegaID: baq, VariantID: v, Kind: inventory.AjusteEntrada, Qty: dec("1"), UnitCost: decp("1")})
	svc := bodegas.NewService(pool).WithStockChecker(inventory.Checker{})
	off := false
	_, err := svc.Update(context.Background(), baq, bodegas.UpdateInput{Active: &off})
	var ve *bodegas.ValidationError
	if !errors.As(err, &ve) || ve.Field != "active" {
		t.Fatalf("err = %v", err)
	}
	if _, err := svc.Update(context.Background(), bodegaID(t, pool, "BOG-PPAL"), bodegas.UpdateInput{Active: &off}); err != nil {
		t.Fatalf("empty bodega: %v", err)
	}
}

func TestItemTypeLocked(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	p := product(t, pool, "Mesa Roble", "stock", "MESA-ROBLE")
	svc := catalog.NewService(pool).WithMovementChecker(inventory.Checker{})
	ins := "insumo"
	if _, err := svc.UpdateProduct(ctx, p.ID, catalog.ProductPatch{ItemType: &ins}); err != nil {
		t.Fatalf("stock→insumo without movements: %v", err)
	}
	mustApply(t, pool, inventory.Movement{BodegaID: bodegaID(t, pool, "BAQ-PPAL"), VariantID: p.Variants[0].ID, Kind: inventory.AjusteEntrada, Qty: dec("1"), UnitCost: decp("1")})
	st := "stock"
	if _, err := svc.UpdateProduct(ctx, p.ID, catalog.ProductPatch{ItemType: &st}); err != nil {
		t.Fatalf("insumo→stock keeps stock: %v", err)
	}
	bp := "bajo_pedido"
	if _, err := svc.UpdateProduct(ctx, p.ID, catalog.ProductPatch{ItemType: &bp}); !errors.Is(err, catalog.ErrItemTypeLocked) {
		t.Fatalf("err = %v", err)
	}
}
