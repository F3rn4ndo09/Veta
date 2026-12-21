package catalog_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/catalog"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/files"
)

// The handler is tested with a stand-in guard: the permissions of a request
// are listed in its X-Test-Perms header. cmd/veta tests the real chain.
func perms(r *http.Request) []string { return strings.Split(r.Header.Get("X-Test-Perms"), ",") }

type httpEnv struct {
	t     *testing.T
	pool  *pgxpool.Pool
	svc   *catalog.Service
	store *files.Store
	h     http.Handler
}

func newHTTP(t *testing.T) *httpEnv {
	t.Helper()
	pool := testdb.New(t)
	svc := catalog.NewService(pool)
	store := files.NewStore(pool, t.TempDir())
	mux := http.NewServeMux()
	guard := func(perm string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !slices.Contains(perms(r), perm) {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				next.ServeHTTP(w, r)
			})
		}
	}
	catalog.NewHandler(catalog.HandlerDeps{
		Service: svc,
		Can:     func(r *http.Request, perm string) (bool, error) { return slices.Contains(perms(r), perm), nil },
		Costs: func(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]decimal.Decimal, error) {
			out := map[uuid.UUID]decimal.Decimal{}
			for _, id := range ids[:1] {
				out[id] = decimal.RequireFromString("1234.5")
			}
			return out, nil
		},
	}).Register(mux, guard)
	return &httpEnv{t: t, pool: pool, svc: svc, store: store, h: mux}
}

func (e *httpEnv) do(method, path, body string, ps ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("X-Test-Perms", strings.Join(ps, ","))
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

func errCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct{ Error struct{ Code string } }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body %q: %v", rec.Body, err)
	}
	return body.Error.Code
}

const (
	pVer      = "operacion.catalogo.ver"
	pCrear    = "operacion.catalogo.crear"
	pEditar   = "operacion.catalogo.editar"
	pPrecios  = "operacion.catalogo.precios"
	pPublicar = "operacion.catalogo.publicar"
)

func (e *httpEnv) product(name string) catalog.Product {
	e.t.Helper()
	p, err := e.svc.CreateProduct(context.Background(), sofa(e.t, e.pool, name, catalog.VariantInput{}))
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func TestCreateProduct_HTTP(t *testing.T) {
	e := newHTTP(t)
	cat := categoryID(t, e.pool, "SOF")
	body := `{"category_id":"` + cat.String() + `","name":"Sofá Milano","item_type":"bajo_pedido","lead_time_days":30,"variants":[{"attributes":{"Medidas":"2 puestos"}}]}`
	if rec := e.do("POST", "/api/v1/catalog/products", body, pVer, pEditar); rec.Code != http.StatusForbidden {
		t.Fatalf("without crear: %d", rec.Code)
	}
	rec := e.do("POST", "/api/v1/catalog/products", body, pVer, pCrear)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var p struct {
		Variants []struct{ SKU string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || len(p.Variants) != 1 || p.Variants[0].SKU != "SX-SOF-0001-01" {
		t.Fatalf("created: %s", rec.Body)
	}
	pub := strings.Replace(body, `"name":"Sofá Milano"`, `"name":"Sofá Roma","published":true`, 1)
	if rec := e.do("POST", "/api/v1/catalog/products", pub, pVer, pCrear); rec.Code != http.StatusForbidden {
		t.Fatalf("create published without publicar: %d", rec.Code)
	}
	bad := strings.Replace(body, `"bajo_pedido"`, `"mueble"`, 1)
	if rec := e.do("POST", "/api/v1/catalog/products", bad, pVer, pCrear); rec.Code != http.StatusUnprocessableEntity || errCode(t, rec) != "item_type" {
		t.Fatalf("bad item type: %d %s", rec.Code, rec.Body)
	}
}

func TestPatchPublished_RequiresPublicar(t *testing.T) {
	e := newHTTP(t)
	p := e.product("Sofá Milano")
	path := "/api/v1/catalog/products/" + p.ID.String()
	if rec := e.do("PATCH", path, `{"published":true}`, pVer, pEditar); rec.Code != http.StatusForbidden {
		t.Fatalf("without publicar: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("PATCH", path, `{"name":"Sofá Milano II"}`, pVer, pEditar); rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	rec := e.do("PATCH", path, `{"published":true}`, pVer, pEditar, pPublicar)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"published":true`) {
		t.Fatalf("with publicar: %d %s", rec.Code, rec.Body)
	}
}

func TestPrices_RejectBadFormat(t *testing.T) {
	e := newHTTP(t)
	p := e.product("Sofá Milano")
	path := "/api/v1/catalog/variants/" + p.Variants[0].ID.String() + "/prices/PUBLICO"
	if rec := e.do("PUT", path, `{"price":"3190000.00","valid_from":"2026-12-01"}`, pVer, pEditar); rec.Code != http.StatusForbidden {
		t.Fatalf("without precios: %d", rec.Code)
	}
	for _, bad := range []string{`"3.190.000"`, `"1.234,50"`, `"-3"`, `"1e3"`, `""`, `"0.001"`} {
		rec := e.do("PUT", path, `{"price":`+bad+`,"valid_from":"2026-12-01"}`, pVer, pPrecios)
		if rec.Code != http.StatusUnprocessableEntity || errCode(t, rec) != "price" {
			t.Fatalf("price %s: %d %s", bad, rec.Code, rec.Body)
		}
	}
	if rec := e.do("PUT", path, `{"price":"10.00","valid_from":"2026-13-01"}`, pVer, pPrecios); rec.Code != http.StatusUnprocessableEntity || errCode(t, rec) != "valid_from" {
		t.Fatalf("bad date: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("PUT", path, `{"price":"3190000.00","valid_from":"2026-12-01"}`, pVer, pPrecios); rec.Code != http.StatusNoContent {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("PUT", path, `{"price":"3190000.00","valid_from":"2026-12-01"}`, pVer, pPrecios); rec.Code != http.StatusConflict || errCode(t, rec) != "price_exists" {
		t.Fatalf("same day: %d %s", rec.Code, rec.Body)
	}
	rec := e.do("GET", "/api/v1/catalog/products/"+p.ID.String(), "", pVer)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"PUBLICO":"3190000.00"`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
}

func TestExportCSV(t *testing.T) {
	e := newHTTP(t)
	p := e.product("Mesa, roble")
	if err := e.svc.SetPrice(context.Background(), p.Variants[0].ID, "PUBLICO", mustDec("1500000"), day(2026, 1, 1)); err != nil {
		t.Fatal(err)
	}
	e.product("=HYPERLINK(1)")
	rec := e.do("GET", "/api/v1/catalog/products/export.csv", "", pVer)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("export: %d %s", rec.Code, rec.Header())
	}
	raw := strings.TrimPrefix(rec.Body.String(), "\xef\xbb\xbf")
	if !strings.Contains(raw, `"Mesa, roble"`) {
		t.Fatalf("comma not quoted: %s", raw)
	}
	rows, err := csv.NewReader(strings.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(rows[0], ",") != "sku,product,category,item_type,published,price_publico" || len(rows) != 3 {
		t.Fatalf("rows: %q", rows)
	}
	var mesa, formula []string
	for _, r := range rows[1:] {
		switch r[1] {
		case "Mesa, roble":
			mesa = r
		case "'=HYPERLINK(1)":
			formula = r
		}
	}
	if mesa == nil || mesa[0] != "SX-SOF-0001-01" || mesa[2] != "SOF" || mesa[5] != "1500000.00" || formula == nil || formula[5] != "" {
		t.Fatalf("rows: %q", rows)
	}
}

func pngBytes(t *testing.T, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, c)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func (e *httpEnv) upload(c color.Color) string {
	e.t.Helper()
	var f files.File
	err := db.InTx(context.Background(), e.pool, func(tx pgx.Tx) (err error) {
		f, err = e.store.Put(context.Background(), tx, bytes.NewReader(pngBytes(e.t, c)), "x.png")
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return f.SHA256
}

func TestImages(t *testing.T) {
	e := newHTTP(t)
	p := e.product("Sofá Milano")
	a, b := e.upload(color.White), e.upload(color.Black)
	base := "/api/v1/catalog/products/" + p.ID.String() + "/images"
	if rec := e.do("POST", base, `{"file_sha256":"`+strings.Repeat("0", 64)+`"}`, pVer, pEditar); rec.Code != http.StatusUnprocessableEntity || errCode(t, rec) != "file_sha256" {
		t.Fatalf("unknown file: %d %s", rec.Code, rec.Body)
	}
	var ids []string
	for _, sha := range []string{a, b} {
		rec := e.do("POST", base, `{"file_sha256":"`+sha+`","alt":"Vista","variant_id":"`+p.Variants[0].ID.String()+`"}`, pVer, pEditar)
		if rec.Code != http.StatusCreated {
			t.Fatalf("add: %d %s", rec.Code, rec.Body)
		}
		var img struct{ ID string }
		_ = json.Unmarshal(rec.Body.Bytes(), &img)
		ids = append(ids, img.ID)
	}
	if rec := e.do("PUT", base+"/order", `["`+ids[0]+`"]`, pVer, pEditar); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("partial order: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("PUT", base+"/order", `["`+ids[1]+`","`+ids[0]+`"]`, pVer, pEditar); rec.Code != http.StatusNoContent {
		t.Fatalf("order: %d %s", rec.Code, rec.Body)
	}
	got, err := e.svc.ListImages(context.Background(), p.ID)
	if err != nil || len(got) != 2 || got[0].FileSHA256 != b || got[1].FileSHA256 != a {
		t.Fatalf("images: %+v %v", got, err)
	}
	if rec := e.do("DELETE", "/api/v1/catalog/images/"+ids[1], "", pVer, pEditar); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	rec := e.do("GET", "/api/v1/catalog/products/"+p.ID.String(), "", pVer)
	if strings.Contains(rec.Body.String(), b) || !strings.Contains(rec.Body.String(), `"url":"/api/v1/files/`+a+`"`) {
		t.Fatalf("product images: %s", rec.Body)
	}
}

func TestListAndCategories_HTTP(t *testing.T) {
	e := newHTTP(t)
	e.product("Sofá Milano")
	rec := e.do("GET", "/api/v1/catalog/products?q=milano&limit=10", "", pVer)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"total":1`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("GET", "/api/v1/catalog/products?limit=101", "", pVer); rec.Code != http.StatusUnprocessableEntity || errCode(t, rec) != "limit" {
		t.Fatalf("limit: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("POST", "/api/v1/catalog/categories", `{"code":"LAM","name":"Lámparas"}`, pVer, pCrear); rec.Code != http.StatusCreated {
		t.Fatalf("category: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("GET", "/api/v1/catalog/categories", "", pVer); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"LAM"`) {
		t.Fatalf("categories: %d %s", rec.Code, rec.Body)
	}
}

func TestProduct_HidesCostWithoutPermission(t *testing.T) {
	e := newHTTP(t)
	p, err := e.svc.CreateProduct(context.Background(), sofa(t, e.pool, "Sofá Milano", catalog.VariantInput{}, catalog.VariantInput{}))
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/catalog/products/" + p.ID.String()
	if rec := e.do("GET", path, "", pVer); rec.Code != 200 || strings.Contains(rec.Body.String(), "avg_cost") {
		t.Fatalf("without costos: %d %s", rec.Code, rec.Body)
	}
	rec := e.do("GET", path, "", pVer, "operacion.catalogo.costos")
	if rec.Code != 200 || strings.Count(rec.Body.String(), `"avg_cost"`) != 2 || !strings.Contains(rec.Body.String(), `"avg_cost":"1234.5000"`) || !strings.Contains(rec.Body.String(), `"avg_cost":"0.0000"`) {
		t.Fatalf("with costos: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("PATCH", path, `{"name":"Sofá Milano II"}`, pVer, pEditar); strings.Contains(rec.Body.String(), "avg_cost") {
		t.Fatalf("patch without costos: %s", rec.Body)
	}
}

func TestPrices_History(t *testing.T) {
	e := newHTTP(t)
	p := e.product("Sofá Historia")
	base := "/api/v1/catalog/variants/" + p.Variants[0].ID.String() + "/prices"
	for _, b := range []string{`{"price":"100.00","valid_from":"2026-11-01"}`, `{"price":"120.00","valid_from":"2026-12-01"}`} {
		if rec := e.do("PUT", base+"/PUBLICO", b, pVer, pPrecios); rec.Code != http.StatusNoContent {
			t.Fatalf("set: %d %s", rec.Code, rec.Body)
		}
	}
	rec := e.do("GET", base, "", pVer)
	if rec.Code != http.StatusOK {
		t.Fatalf("history: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Items []struct {
			List      string `json:"list"`
			Price     string `json:"price"`
			ValidFrom string `json:"valid_from"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 2 || out.Items[0].Price != "120.00" || out.Items[0].ValidFrom != "2026-12-01" || out.Items[1].List != "PUBLICO" {
		t.Fatalf("history = %+v", out.Items)
	}
	if rec := e.do("GET", "/api/v1/catalog/variants/"+uuid.NewString()+"/prices", "", pVer); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown variant: %d", rec.Code)
	}
}

func TestSearchVariants_HTTP(t *testing.T) {
	e := newHTTP(t)
	p := e.product("Sofá Buscado")
	sku := p.Variants[0].SKU
	rec := e.do("GET", "/api/v1/catalog/variants?q="+strings.ToLower(sku), "", pVer)
	if rec.Code != http.StatusOK {
		t.Fatalf("search: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Items []struct {
			ID          string `json:"id"`
			SKU         string `json:"sku"`
			ProductName string `json:"product_name"`
			ItemType    string `json:"item_type"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 1 || out.Items[0].ID != p.Variants[0].ID.String() || out.Items[0].SKU != sku || out.Items[0].ProductName != "Sofá Buscado" || out.Items[0].ItemType == "" {
		t.Fatalf("by sku = %+v", out.Items)
	}
	rec = e.do("GET", "/api/v1/catalog/variants?q=buscado", "", pVer)
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Items) != 1 {
		t.Fatalf("by name: %d %s", rec.Code, rec.Body)
	}
	rec = e.do("GET", "/api/v1/catalog/variants?q=no-hay-nada", "", pVer)
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Items) != 0 {
		t.Fatalf("none: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("GET", "/api/v1/catalog/variants?q=x", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("no permission: %d", rec.Code)
	}
}
