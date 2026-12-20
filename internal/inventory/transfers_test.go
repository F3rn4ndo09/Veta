package inventory_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/inventory"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

func inTransit(t *testing.T, pool *pgxpool.Pool, bodega, variant uuid.UUID) string {
	t.Helper()
	var q decimal.Decimal
	if err := pool.QueryRow(context.Background(), `SELECT COALESCE((SELECT in_transit FROM stock_balances WHERE bodega_id = $1 AND variant_id = $2), 0)`, bodega, variant).Scan(&q); err != nil {
		t.Fatal(err)
	}
	return q.StringFixed(3)
}

func avgCost(t *testing.T, pool *pgxpool.Pool, variant uuid.UUID) string {
	t.Helper()
	var c decimal.Decimal
	if err := pool.QueryRow(context.Background(), `SELECT avg_cost FROM variant_costs WHERE variant_id = $1`, variant).Scan(&c); err != nil {
		t.Fatal(err)
	}
	return c.StringFixed(4)
}

type transferFixture struct {
	pool     *pgxpool.Pool
	svc      *inventory.Service
	baq, bog uuid.UUID
	v        uuid.UUID
	as       context.Context
}

func newTransferFixture(t *testing.T) transferFixture {
	t.Helper()
	pool := testdb.New(t)
	f := transferFixture{pool: pool, svc: inventory.NewService(pool), baq: bodegaID(t, pool, "BAQ-PPAL"), bog: bodegaID(t, pool, "BOG-PPAL")}
	f.v = product(t, pool, "Mesa Roble", "stock", "MESA-ROBLE").Variants[0].ID
	_, f.as = newUser(t, pool)
	mustApply(t, pool, inventory.Movement{BodegaID: f.baq, VariantID: f.v, Kind: inventory.AjusteEntrada, Qty: dec("10"), UnitCost: decp("100")})
	return f
}

func (f transferFixture) dispatch(t *testing.T, qty string) inventory.Transfer {
	t.Helper()
	tr, err := f.svc.Dispatch(f.as, inventory.TransferInput{FromBodegaID: f.baq, ToBodegaID: f.bog, Note: "Pedido BOG", Lines: []inventory.TransferLineInput{{VariantID: f.v, Qty: dec(qty)}}})
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func TestTransfer_InTransit(t *testing.T) {
	f := newTransferFixture(t)
	tr := f.dispatch(t, "5")
	if tr.Status != "despachado" || tr.Number < 1 {
		t.Fatalf("dispatched: %+v", tr)
	}
	if onHand(t, f.pool, f.baq, f.v) != "5.000" || onHand(t, f.pool, f.bog, f.v) != "0.000" || inTransit(t, f.pool, f.bog, f.v) != "5.000" {
		t.Fatal("after dispatch")
	}
	// A later entry at another cost moves the average; the transfer still
	// arrives at the cost it left with and does not move the average again.
	mustApply(t, f.pool, inventory.Movement{BodegaID: f.baq, VariantID: f.v, Kind: inventory.AjusteEntrada, Qty: dec("10"), UnitCost: decp("130")})
	before := avgCost(t, f.pool, f.v)
	if before != "115.0000" {
		t.Fatalf("avg = %s", before)
	}
	got, err := f.svc.Receive(f.as, tr.ID)
	if err != nil || got.Status != "recibido" || got.ReceivedBy == nil {
		t.Fatalf("receive: %+v %v", got, err)
	}
	if onHand(t, f.pool, f.bog, f.v) != "5.000" || inTransit(t, f.pool, f.bog, f.v) != "0.000" || avgCost(t, f.pool, f.v) != before {
		t.Fatal("after receive")
	}
	var cost decimal.Decimal
	if err := f.pool.QueryRow(context.Background(), `SELECT unit_cost FROM stock_movements WHERE kind = 'traslado_entrada' AND ref_id = $1`, tr.ID).Scan(&cost); err != nil || cost.StringFixed(4) != "100.0000" {
		t.Fatalf("entry cost = %s %v", cost, err)
	}
}

func TestTransfer_ReceiveTwice(t *testing.T) {
	f := newTransferFixture(t)
	tr := f.dispatch(t, "1")
	if _, err := f.svc.Receive(f.as, tr.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Receive(f.as, tr.ID); !errors.Is(err, inventory.ErrInvalidStatus) {
		t.Fatalf("err = %v", err)
	}
	if _, err := f.svc.Cancel(f.as, tr.ID); !errors.Is(err, inventory.ErrInvalidStatus) {
		t.Fatalf("cancel received: %v", err)
	}
}

func TestTransfer_Cancel(t *testing.T) {
	f := newTransferFixture(t)
	tr := f.dispatch(t, "4")
	got, err := f.svc.Cancel(f.as, tr.ID)
	if err != nil || got.Status != "anulado" {
		t.Fatalf("cancel: %+v %v", got, err)
	}
	if onHand(t, f.pool, f.baq, f.v) != "10.000" || inTransit(t, f.pool, f.bog, f.v) != "0.000" || onHand(t, f.pool, f.bog, f.v) != "0.000" {
		t.Fatal("after cancel")
	}
}

func TestTransfer_Validation(t *testing.T) {
	f := newTransferFixture(t)
	_, err := f.svc.Dispatch(f.as, inventory.TransferInput{FromBodegaID: f.baq, ToBodegaID: f.baq, Lines: []inventory.TransferLineInput{{VariantID: f.v, Qty: dec("1")}}})
	var ve *inventory.ValidationError
	if !errors.As(err, &ve) || ve.Field != "to_bodega_id" {
		t.Fatalf("same bodega: %v", err)
	}
	if _, err := f.svc.Dispatch(f.as, inventory.TransferInput{FromBodegaID: f.baq, ToBodegaID: f.bog, Lines: []inventory.TransferLineInput{{VariantID: f.v, Qty: dec("11")}}}); !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("too much: %v", err)
	}
	if inTransit(t, f.pool, f.bog, f.v) != "0.000" {
		t.Fatal("in transit after a failed dispatch")
	}
}

// Opposite transfers of the same variant at once must not deadlock.
func TestTransfer_OppositeConcurrent(t *testing.T) {
	f := newTransferFixture(t)
	mustApply(t, f.pool, inventory.Movement{BodegaID: f.bog, VariantID: f.v, Kind: inventory.AjusteEntrada, Qty: dec("10"), UnitCost: decp("100")})
	var wg sync.WaitGroup
	errs := make([]error, 20)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			from, to := f.baq, f.bog
			if i%2 == 1 {
				from, to = to, from
			}
			_, errs[i] = f.svc.Dispatch(f.as, inventory.TransferInput{FromBodegaID: from, ToBodegaID: to, Lines: []inventory.TransferLineInput{{VariantID: f.v, Qty: dec("0.5")}}})
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestTransfer_ReceiveScope(t *testing.T) {
	e := newHTTP(t)
	p := product(t, e.pool, "Mesa Roble", "stock", "MESA-ROBLE")
	baq, bog := bodegaID(t, e.pool, "BAQ-PPAL"), bodegaID(t, e.pool, "BOG-PPAL")
	mustApply(t, e.pool, inventory.Movement{BodegaID: baq, VariantID: p.Variants[0].ID, Kind: inventory.AjusteEntrada, Qty: dec("3"), UnitCost: decp("1")})
	_, user := e.as(t)
	const tr = "operacion.inventario.trasladar"
	body := `{"from_bodega_id":"` + baq.String() + `","to_bodega_id":"` + bog.String() + `","lines":[{"variant_id":"` + p.Variants[0].ID.String() + `","qty":"1"}]}`
	if rec := e.jsonAs(user, "POST", "/api/v1/inventory/transfers", body, tr+"@BOG"); rec.Code != http.StatusForbidden {
		t.Fatalf("dispatch from BAQ with BOG grant: %d %s", rec.Code, rec.Body)
	}
	rec := e.jsonAs(user, "POST", "/api/v1/inventory/transfers", body, tr+"@BAQ")
	if rec.Code != http.StatusCreated {
		t.Fatalf("dispatch: %d %s", rec.Code, rec.Body)
	}
	var created struct{ ID string }
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if rec := e.jsonAs(user, "POST", "/api/v1/inventory/transfers/"+created.ID+"/receive", `{}`, tr+"@BAQ"); rec.Code != http.StatusForbidden {
		t.Fatalf("receive in BOG with BAQ grant: %d %s", rec.Code, rec.Body)
	}
	if rec := e.jsonAs(user, "POST", "/api/v1/inventory/transfers/"+created.ID+"/receive", ``, tr+"@BOG"); rec.Code != http.StatusOK {
		t.Fatalf("receive: %d %s", rec.Code, rec.Body)
	}
	if rec := e.jsonAs(user, "POST", "/api/v1/inventory/transfers/"+created.ID+"/receive", `{}`, tr+"@BOG"); rec.Code != http.StatusConflict || errCode(t, rec.Body.Bytes()) != "invalid_status" {
		t.Fatalf("receive twice: %d %s", rec.Code, rec.Body)
	}
	if rec := e.jsonAs(user, "GET", "/api/v1/inventory/transfers/"+created.ID, "", "operacion.inventario.ver@BOG"); rec.Code != http.StatusOK {
		t.Fatalf("get from destination sede: %d %s", rec.Code, rec.Body)
	}
	rec = e.jsonAs(user, "GET", "/api/v1/inventory/transfers?bodega=BOG-PPAL", "", "operacion.inventario.ver@BOG")
	if rec.Code != http.StatusOK || !json.Valid(rec.Body.Bytes()) || !containsID(rec.Body.Bytes(), created.ID) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
}

func containsID(body []byte, id string) bool {
	var b struct{ Items []struct{ ID string } }
	_ = json.Unmarshal(body, &b)
	for _, it := range b.Items {
		if it.ID == id {
			return true
		}
	}
	return false
}
