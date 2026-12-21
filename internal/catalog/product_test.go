package catalog_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/catalog"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

func categoryID(t *testing.T, pool *pgxpool.Pool, code string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(context.Background(), `SELECT id FROM categories WHERE code = $1`, code).Scan(&id); err != nil {
		t.Fatalf("category %s: %v", code, err)
	}
	return id
}

func sofa(t *testing.T, pool *pgxpool.Pool, name string, variants ...catalog.VariantInput) catalog.ProductInput {
	t.Helper()
	return catalog.ProductInput{CategoryID: categoryID(t, pool, "SOF"), Name: name, ItemType: "bajo_pedido", Variants: variants}
}

func TestSeedCategories(t *testing.T) {
	svc := catalog.NewService(testdb.New(t))
	cats, err := svc.ListCategories(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, c := range cats {
		codes = append(codes, c.Code)
	}
	want := []string{"SFC", "SOF", "POL", "OTT", "MCO", "MCE", "MAU", "CON", "NOC", "CAM", "SBA", "SIL", "GEN"}
	if len(codes) != len(want) {
		t.Fatalf("codes = %v", codes)
	}
	for i := range want {
		if codes[i] != want[i] {
			t.Fatalf("codes = %v", codes)
		}
	}
}

func TestCreateProduct_AutoSKU(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	svc := catalog.NewService(pool)
	p, err := svc.CreateProduct(ctx, sofa(t, pool, "Sofá Milano",
		catalog.VariantInput{Attributes: map[string]string{"Medidas": "2 puestos"}},
		catalog.VariantInput{Attributes: map[string]string{"Medidas": "3 puestos"}}))
	if err != nil {
		t.Fatal(err)
	}
	if p.Slug != "sofa-milano" || len(p.Variants) != 2 || p.Variants[0].SKU != "SX-SOF-0001-01" || p.Variants[1].SKU != "SX-SOF-0001-02" {
		t.Fatalf("product: %+v", p)
	}
	q, err := svc.CreateProduct(ctx, sofa(t, pool, "Sofá Roma", catalog.VariantInput{}))
	if err != nil {
		t.Fatal(err)
	}
	if q.Variants[0].SKU != "SX-SOF-0002-01" {
		t.Fatalf("second: %+v", q.Variants)
	}
	v, err := svc.AddVariant(ctx, p.ID, catalog.VariantInput{Attributes: map[string]string{"Medidas": "4 puestos"}})
	if err != nil {
		t.Fatal(err)
	}
	if v.SKU != "SX-SOF-0001-03" || v.Position != 3 {
		t.Fatalf("added: %+v", v)
	}
}

func TestCreateProduct_DuplicateSKU(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	svc := catalog.NewService(pool)
	if _, err := svc.CreateProduct(ctx, sofa(t, pool, "Sofá Uno", catalog.VariantInput{SKU: "SOF-UNO"})); err != nil {
		t.Fatal(err)
	}
	_, err := svc.CreateProduct(ctx, sofa(t, pool, "Sofá Dos", catalog.VariantInput{}, catalog.VariantInput{SKU: "SOF-UNO"}))
	if !errors.Is(err, catalog.ErrSKUTaken) {
		t.Fatalf("err = %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM products WHERE name = 'Sofá Dos'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("products left = %d, %v", n, err)
	}
	_, err = svc.CreateProduct(ctx, sofa(t, pool, "Sofá Tres", catalog.VariantInput{SKU: "sof uno"}))
	var ve *catalog.ValidationError
	if !errors.As(err, &ve) || ve.Field != "variants[0].sku" {
		t.Fatalf("bad sku err = %v", err)
	}
	if _, err := svc.CreateProduct(ctx, sofa(t, pool, "Sofá Uno", catalog.VariantInput{})); !errors.Is(err, catalog.ErrSlugTaken) {
		t.Fatalf("slug err = %v", err)
	}
}

func TestSearch_BySKUAndName(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	svc := catalog.NewService(pool)
	p, err := svc.CreateProduct(ctx, sofa(t, pool, "Sofá Milano", catalog.VariantInput{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateProduct(ctx, catalog.ProductInput{CategoryID: categoryID(t, pool, "MCE"), Name: "Mesa Roble", ItemType: "stock", Variants: []catalog.VariantInput{{}}}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"SOF-0001", "sof-0001", "sofa", "Sofá", "milano"} {
		got, total, err := svc.ListProducts(ctx, catalog.ProductFilter{Q: q, Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		if total != 1 || len(got) != 1 || got[0].ID != p.ID {
			t.Errorf("q=%q: total %d, %+v", q, total, got)
		}
	}
	stock := "stock"
	got, total, err := svc.ListProducts(ctx, catalog.ProductFilter{ItemType: stock, Limit: 50})
	if err != nil || total != 1 || got[0].Name != "Mesa Roble" {
		t.Fatalf("item_type filter: %d %+v %v", total, got, err)
	}
}

func TestUpdate_Audited(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	svc := catalog.NewService(pool)
	p, err := svc.CreateProduct(ctx, sofa(t, pool, "Sofá Milano", catalog.VariantInput{}))
	if err != nil {
		t.Fatal(err)
	}
	name := "Sofá Milano II"
	u, err := svc.UpdateProduct(ctx, p.ID, catalog.ProductPatch{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	if u.Name != name || u.Slug != "sofa-milano" {
		t.Fatalf("updated: %+v", u)
	}
	var before, after []byte
	if err := pool.QueryRow(ctx, `SELECT before, after FROM audit_log WHERE action = 'product.update' AND entity_id = $1`, p.ID.String()).Scan(&before, &after); err != nil {
		t.Fatal(err)
	}
	var b, a struct{ Name string }
	if json.Unmarshal(before, &b) != nil || json.Unmarshal(after, &a) != nil || b.Name != "Sofá Milano" || a.Name != name {
		t.Fatalf("audit before=%s after=%s", before, after)
	}
}

func TestUpdate_CategoryChangeKeepsSKUs(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	svc := catalog.NewService(pool)
	p, err := svc.CreateProduct(ctx, sofa(t, pool, "Sofá Milano", catalog.VariantInput{}))
	if err != nil {
		t.Fatal(err)
	}
	pol := categoryID(t, pool, "POL")
	if _, err := svc.UpdateProduct(ctx, p.ID, catalog.ProductPatch{CategoryID: &pol}); err != nil {
		t.Fatal(err)
	}
	v, err := svc.AddVariant(ctx, p.ID, catalog.VariantInput{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetProduct(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Variants[0].SKU != "SX-SOF-0001-01" || v.SKU != "SX-POL-0001-02" {
		t.Fatalf("skus: %s %s", got.Variants[0].SKU, v.SKU)
	}
}
