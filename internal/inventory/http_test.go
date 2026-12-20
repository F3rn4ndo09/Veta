package inventory_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/inventory"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

// The handler is tested with a stand-in guard and Can: X-Test-Perms lists
// "perm" (every sede) or "perm@SEDE" (one sede). cmd/veta tests the real
// chain.
type httpEnv struct {
	t     *testing.T
	pool  *pgxpool.Pool
	sedes map[uuid.UUID]string
	h     http.Handler
}

func grants(r *http.Request) []string { return strings.Split(r.Header.Get("X-Test-Perms"), ",") }

func newHTTP(t *testing.T) *httpEnv {
	t.Helper()
	pool := testdb.New(t)
	e := &httpEnv{t: t, pool: pool, sedes: map[uuid.UUID]string{
		testdb.SedeID(t, pool, "BAQ"): "BAQ", testdb.SedeID(t, pool, "BOG"): "BOG",
	}}
	can := func(r *http.Request, perm string, sede *uuid.UUID) (bool, error) {
		for _, g := range grants(r) {
			p, scope, scoped := strings.Cut(g, "@")
			if p == perm && (!scoped || sede == nil || e.sedes[*sede] == scope) {
				return true, nil
			}
		}
		return false, nil
	}
	guard := func(perm string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if ok, _ := can(r, perm, nil); !ok {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				next.ServeHTTP(w, r)
			})
		}
	}
	mux := http.NewServeMux()
	inventory.NewHandler(inventory.HandlerDeps{Service: inventory.NewService(pool), Can: can}).Register(mux, guard)
	// Stand-in for the auth middleware: X-Test-User becomes the audit actor.
	e.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, err := uuid.Parse(r.Header.Get("X-Test-User")); err == nil {
			r = r.WithContext(audit.WithActor(r.Context(), audit.Actor{UserID: &id}))
		}
		mux.ServeHTTP(w, r)
	})
	return e
}

func (e *httpEnv) jsonAs(user, method, path, body string, ps ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Test-Perms", strings.Join(ps, ","))
	r.Header.Set("X-Test-User", user)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

func (e *httpEnv) do(method, path string, body []byte, contentType string, ps ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	r.Header.Set("X-Test-Perms", strings.Join(ps, ","))
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

func multipartCSV(t *testing.T, content string) ([]byte, string) {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	fw, err := mw.CreateFormFile("file", "saldos.csv")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte(content))
	_ = mw.Close()
	return b.Bytes(), mw.FormDataContentType()
}

func TestInitialBalances_HTTP(t *testing.T) {
	e := newHTTP(t)
	product(t, e.pool, "Mesa Roble", "stock", "MESA-ROBLE")
	const ajustar = "operacion.inventario.ajustar"
	body, ct := multipartCSV(t, "sku,bodega,cantidad,costo_unitario\nMESA-ROBLE,BAQ-PPAL,4,250000\nMESA-ROBLE,BOG-PPAL,1,250000\n")
	rec := e.do("POST", "/api/v1/inventory/initial-balances", body, ct, ajustar+"@BAQ")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "BOG-PPAL") {
		t.Fatalf("other sede: %d %s", rec.Code, rec.Body)
	}
	body, ct = multipartCSV(t, "sku,bodega,cantidad,costo_unitario\nMESA-ROBLE,BAQ-PPAL,4,1.234,50\n")
	rec = e.do("POST", "/api/v1/inventory/initial-balances", body, ct, ajustar+"@BAQ")
	var rep struct {
		Applied int
		Errors  []string
		Error   struct{ Code string }
	}
	if rec.Code != http.StatusUnprocessableEntity || json.Unmarshal(rec.Body.Bytes(), &rep) != nil || rep.Error.Code != "invalid_file" || len(rep.Errors) != 1 {
		t.Fatalf("bad file: %d %s", rec.Code, rec.Body)
	}
	body, ct = multipartCSV(t, "sku,bodega,cantidad,costo_unitario\nMESA-ROBLE,BAQ-PPAL,4,250000\n")
	rec = e.do("POST", "/api/v1/inventory/initial-balances", body, ct, ajustar+"@BAQ")
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &rep) != nil || rep.Applied != 1 {
		t.Fatalf("ok: %d %s", rec.Code, rec.Body)
	}
	if ok, err := inventory.NewService(e.pool).HasStock(context.Background(), bodegaID(t, e.pool, "BAQ-PPAL")); err != nil || !ok {
		t.Fatalf("stock: %v %v", ok, err)
	}
}

func TestInitialBalances_DryRunAppliesNothing(t *testing.T) {
	e := newHTTP(t)
	product(t, e.pool, "Mesa Nogal", "stock", "MESA-NOGAL")
	const ajustar = "operacion.inventario.ajustar"
	body, ct := multipartCSV(t, "sku,bodega,cantidad,costo_unitario\nMESA-NOGAL,BAQ-PPAL,4,250000\n")
	rec := e.do("POST", "/api/v1/inventory/initial-balances?dry_run=true", body, ct, ajustar+"@BAQ")
	var rep struct {
		Applied int
		Lines   int
		Errors  []string
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &rep) != nil || rep.Applied != 0 || rep.Lines != 1 || len(rep.Errors) != 0 {
		t.Fatalf("dry run: %d %s", rec.Code, rec.Body)
	}
	if ok, err := inventory.NewService(e.pool).HasStock(context.Background(), bodegaID(t, e.pool, "BAQ-PPAL")); err != nil || ok {
		t.Fatalf("dry run applied stock: %v %v", ok, err)
	}
	body, ct = multipartCSV(t, "sku,bodega,cantidad,costo_unitario\nMESA-NOGAL,BAQ-PPAL,4,250000\nNO-EXISTE,BAQ-PPAL,1,1\n")
	rec = e.do("POST", "/api/v1/inventory/initial-balances?dry_run=true", body, ct, ajustar+"@BAQ")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "línea 3: SKU no existe") {
		t.Fatalf("dry run with errors: %d %s", rec.Code, rec.Body)
	}
	body, ct = multipartCSV(t, "sku,bodega,cantidad,costo_unitario\nMESA-NOGAL,BAQ-PPAL,4,250000\n")
	rec = e.do("POST", "/api/v1/inventory/initial-balances?dry_run=maybe", body, ct, ajustar+"@BAQ")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "dry_run") {
		t.Fatalf("bad dry_run: %d %s", rec.Code, rec.Body)
	}
}
