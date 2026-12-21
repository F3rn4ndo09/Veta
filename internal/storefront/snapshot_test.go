package storefront_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/catalog"
	"github.com/f3rn4ndo09/veta/internal/inventory"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/files"
	"github.com/f3rn4ndo09/veta/internal/storefront"
)

var on = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

type fixture struct {
	pool  *pgxpool.Pool
	cat   *catalog.Service
	files *files.Store
	svc   *storefront.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	pool := testdb.New(t)
	return fixture{
		pool:  pool,
		cat:   catalog.NewService(pool),
		files: files.NewStore(pool, t.TempDir()),
		svc:   storefront.NewService(pool),
	}
}

func boolp(b bool) *bool { return &b }

func intp(i int) *int { return &i }

// product creates a product with one active variant per sku (and the inactive
// ones), each priced at price in the PUBLICO list from November 1st.
func (f fixture) product(t *testing.T, name, itemType string, published bool, price string, skus []string, inactive ...string) catalog.Product {
	t.Helper()
	var cat uuid.UUID
	if err := f.pool.QueryRow(context.Background(), `SELECT id FROM categories WHERE code = 'SOF'`).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	in := catalog.ProductInput{CategoryID: cat, Name: name, ItemType: itemType, Published: published, Materials: "Roble"}
	if itemType == catalog.ItemBajoPedido {
		in.LeadTimeDays = intp(30)
	}
	for _, s := range skus {
		in.Variants = append(in.Variants, catalog.VariantInput{SKU: s, Attributes: map[string]string{"Medidas": "200 cm"}})
	}
	for _, s := range inactive {
		in.Variants = append(in.Variants, catalog.VariantInput{SKU: s, Active: boolp(false)})
	}
	p, err := f.cat.CreateProduct(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range p.Variants {
		f.price(t, v.ID, price, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
	}
	return p
}

func (f fixture) price(t *testing.T, variant uuid.UUID, price string, from time.Time) {
	t.Helper()
	if err := f.cat.SetPrice(context.Background(), variant, "PUBLICO", decimal.RequireFromString(price), from); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) stock(t *testing.T, variant uuid.UUID, bodega, qty string) {
	t.Helper()
	ctx := context.Background()
	var b uuid.UUID
	if err := f.pool.QueryRow(ctx, `SELECT id FROM bodegas WHERE code = $1`, bodega).Scan(&b); err != nil {
		t.Fatal(err)
	}
	cost := decimal.RequireFromString("100")
	err := db.InTx(ctx, f.pool, func(tx pgx.Tx) error {
		_, err := inventory.Ledger{}.Apply(ctx, tx, inventory.Movement{
			BodegaID: b, VariantID: variant, Kind: inventory.SaldoInicial,
			Qty: decimal.RequireFromString(qty), UnitCost: &cost,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (f fixture) image(t *testing.T, productID uuid.UUID, shade uint8) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	img.Set(0, 0, color.RGBA{R: shade, G: 97, B: 79, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	var file files.File
	err := db.InTx(context.Background(), f.pool, func(tx pgx.Tx) (err error) {
		file, err = f.files.Put(context.Background(), tx, &b, "foto.png")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.cat.AddImage(context.Background(), productID, catalog.ImageInput{FileSHA256: file.SHA256, Alt: "Foto"}); err != nil {
		t.Fatal(err)
	}
	return file.SHA256
}

func (f fixture) snapshot(t *testing.T) (storefront.Snapshot, string) {
	t.Helper()
	s, etag, err := f.svc.PublishedSnapshot(context.Background(), on)
	if err != nil {
		t.Fatal(err)
	}
	return s, etag
}

func find(s storefront.Snapshot, slug string) *storefront.PubProduct {
	for i := range s.Products {
		if s.Products[i].Slug == slug {
			return &s.Products[i]
		}
	}
	return nil
}

func TestSnapshot_OnlyPublished(t *testing.T) {
	f := newFixture(t)
	shown := f.product(t, "Sofá Visible", catalog.ItemStock, true, "3190000", []string{"SHOWN-1"}, "SHOWN-OFF")
	f.stock(t, shown.Variants[0].ID, "BAQ-PPAL", "2")
	f.image(t, shown.ID, 1)
	f.product(t, "Sofá Borrador", catalog.ItemStock, false, "100", []string{"DRAFT-1"})
	gone := f.product(t, "Sofá Retirado", catalog.ItemStock, true, "100", []string{"GONE-1"})
	if _, err := f.cat.UpdateProduct(context.Background(), gone.ID, catalog.ProductPatch{Active: boolp(false)}); err != nil {
		t.Fatal(err)
	}
	f.product(t, "Instalación", catalog.ItemServicio, true, "100", []string{"SERV-1"})

	s, _ := f.snapshot(t)
	if len(s.Products) != 1 {
		t.Fatalf("products = %+v, want only sofa-visible", s.Products)
	}
	p := s.Products[0]
	if p.Slug != "sofa-visible" || p.CategoryCode != "SOF" || p.ItemType != "stock" || p.Materials != "Roble" {
		t.Fatalf("product = %+v", p)
	}
	if len(p.Variants) != 1 || p.Variants[0].SKU != "SHOWN-1" {
		t.Fatalf("variants = %+v (inactive variant leaked?)", p.Variants)
	}
	v := p.Variants[0]
	if v.Price != "3190000.00" || v.Currency != "COP" || v.Attributes["Medidas"] != "200 cm" {
		t.Fatalf("variant = %+v", v)
	}
	if len(p.Images) != 1 || p.Images[0].Width != 4 || p.Images[0].Height != 3 || p.Images[0].Alt != "Foto" {
		t.Fatalf("images = %+v", p.Images)
	}
	body, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"avg_cost"`, `"on_hand"`, `"bodega`, `"cost"`, `"unit_cost"`, `"in_transit"`} {
		if bytes.Contains(body, []byte(k)) {
			t.Errorf("snapshot leaks %s: %s", k, body)
		}
	}
	for _, slug := range []string{"sofa-borrador", "sofa-retirado", "instalacion"} {
		if bytes.Contains(body, []byte(slug)) {
			t.Errorf("snapshot contains %s", slug)
		}
	}
}

func TestSnapshot_QuantityCapped(t *testing.T) {
	f := newFixture(t)
	p := f.product(t, "Sofá Lleno", catalog.ItemStock, true, "100", []string{"FULL-1"})
	f.stock(t, p.Variants[0].ID, "BAQ-PPAL", "37")
	f.product(t, "Sofá a Pedido", catalog.ItemBajoPedido, true, "100", []string{"MTO-1"})

	s, _ := f.snapshot(t)
	got := map[string]storefront.Availability{}
	for _, a := range find(s, "sofa-lleno").Variants[0].Availability {
		got[a.SedeCode] = a
	}
	if a := got["BAQ"]; !a.InStock || a.Quantity != 10 || a.MadeToOrder {
		t.Fatalf("BAQ = %+v, want in stock, quantity 10", a)
	}
	if a, ok := got["BOG"]; !ok || a.InStock || a.Quantity != 0 {
		t.Fatalf("BOG = %+v (present %v), want out of stock", a, ok)
	}
	m := find(s, "sofa-a-pedido")
	if m == nil || m.LeadTimeDays == nil || *m.LeadTimeDays != 30 {
		t.Fatalf("made-to-order product = %+v", m)
	}
	for _, a := range m.Variants[0].Availability {
		if !a.MadeToOrder || a.InStock || a.Quantity != 0 {
			t.Fatalf("made-to-order availability = %+v", a)
		}
	}
}

func TestSnapshot_ETagStable(t *testing.T) {
	f := newFixture(t)
	p := f.product(t, "Sofá Precio", catalog.ItemStock, true, "100", []string{"PRICE-1"})
	_, a := f.snapshot(t)
	_, b := f.snapshot(t)
	if a == "" || a != b {
		t.Fatalf("etag changed without changes: %q vs %q", a, b)
	}
	f.price(t, p.Variants[0].ID, "120", time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC))
	s, c := f.snapshot(t)
	if c == a {
		t.Fatal("etag did not change after a price change")
	}
	if got := find(s, "sofa-precio").Variants[0].Price; got != "120.00" {
		t.Fatalf("price = %s, want 120.00", got)
	}
}

func TestSnapshot_UnpricedVariantOmitted(t *testing.T) {
	f := newFixture(t)
	var cat uuid.UUID
	if err := f.pool.QueryRow(context.Background(), `SELECT id FROM categories WHERE code = 'SOF'`).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	if _, err := f.cat.CreateProduct(context.Background(), catalog.ProductInput{
		CategoryID: cat, Name: "Sin precio", ItemType: catalog.ItemStock, Published: true,
		Variants: []catalog.VariantInput{{SKU: "NOPRICE-1"}},
	}); err != nil {
		t.Fatal(err)
	}
	s, _ := f.snapshot(t)
	if find(s, "sin-precio") != nil {
		t.Fatal("a product with no priced variant is published")
	}
}

func handler(f fixture) http.Handler {
	mux := http.NewServeMux()
	pass := func(next http.Handler) http.Handler { return next }
	storefront.NewHandler(f.svc, f.files).Register(mux, pass)
	return mux
}

func get(h http.Handler, path string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestInternalCatalog_ETag304(t *testing.T) {
	f := newFixture(t)
	f.product(t, "Sofá Red", catalog.ItemStock, true, "100", []string{"NET-1"})
	h := handler(f)
	rec := get(h, "/api/internal/v1/catalog")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	etag := rec.Header().Get("ETag")
	if !strings.HasPrefix(etag, `"`) || !strings.Contains(rec.Body.String(), `"sofa-red"`) {
		t.Fatalf("etag %q body %s", etag, rec.Body)
	}
	if rec := get(h, "/api/internal/v1/catalog", "If-None-Match", etag); rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("If-None-Match: %d %q", rec.Code, rec.Body)
	}
}

func TestInternalFiles_UnpublishedImage404(t *testing.T) {
	f := newFixture(t)
	pub := f.product(t, "Sofá Foto", catalog.ItemStock, true, "100", []string{"PHOTO-1"})
	draft := f.product(t, "Sofá Oculto", catalog.ItemStock, false, "100", []string{"HIDDEN-1"})
	shown := f.image(t, pub.ID, 10)
	hidden := f.image(t, draft.ID, 20)
	h := handler(f)

	if rec := get(h, "/api/internal/v1/files/"+shown); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("published image: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec := get(h, "/api/internal/v1/files/"+hidden); rec.Code != http.StatusNotFound {
		t.Fatalf("unpublished image: %d, want 404", rec.Code)
	}
	if rec := get(h, "/api/internal/v1/files/nothex"); rec.Code != http.StatusNotFound {
		t.Fatalf("bad hash: %d, want 404", rec.Code)
	}
	// Unpublishing the product hides its image too.
	if _, err := f.cat.UpdateProduct(context.Background(), pub.ID, catalog.ProductPatch{Published: boolp(false)}); err != nil {
		t.Fatal(err)
	}
	if rec := get(h, "/api/internal/v1/files/"+shown); rec.Code != http.StatusNotFound {
		t.Fatalf("image after unpublish: %d, want 404", rec.Code)
	}
}
