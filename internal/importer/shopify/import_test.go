package shopify_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/catalog"
	"github.com/f3rn4ndo09/veta/internal/importer/shopify"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/files"
)

const (
	xylon = 15698001297487 // Title only
	anaia = 7575391469647  // Size
)

var now = time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)

type env struct {
	pool *pgxpool.Pool
	cat  *catalog.Service
	imp  *shopify.Importer
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := testdb.New(t)
	cat := catalog.NewService(pool)
	return env{pool: pool, cat: cat, imp: shopify.NewImporter(pool, cat, files.NewStore(pool, t.TempDir()))}
}

func ctx() context.Context {
	return audit.WithActor(context.Background(), audit.Actor{UserAgent: "cli", RequestID: "cli"})
}

// fixtureDir copies testdata to a temporary directory the test may damage.
func fixtureDir(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir("testdata", func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("testdata", p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func (e env) run(t *testing.T, dir string, dry bool) shopify.Report {
	t.Helper()
	snap, err := shopify.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := e.imp.Run(ctx(), snap, shopify.Options{DryRun: dry, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func (e env) count(t *testing.T, table string) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e env) product(t *testing.T, shopifyID int64) catalog.Product {
	t.Helper()
	p, err := e.cat.ProductByShopifyID(context.Background(), shopifyID)
	if err != nil {
		t.Fatalf("product %d: %v", shopifyID, err)
	}
	return p
}

var autoSKU = regexp.MustCompile(`^SX-[A-Z]{3}-\d{4}-\d{2}$`)

func TestImport_Fixture(t *testing.T) {
	e := newEnv(t)
	rep := e.run(t, fixtureDir(t), false)
	if rep.Created != 3 || rep.SKUs != 4 || rep.Images != 4 || len(rep.Errors) != 0 {
		t.Fatalf("report = %+v", rep)
	}
	if n := e.count(t, "variants"); n != 4 {
		t.Fatalf("variants = %d, want 4", n)
	}
	x := e.product(t, xylon)
	if x.CategoryCode != "NOC" || x.Slug != "nochero-xylon" || len(x.Variants) != 1 || len(x.Variants[0].Attributes) != 0 {
		t.Fatalf("xylon = %+v", x)
	}
	if x.ItemType != catalog.ItemBajoPedido || !x.Published || x.LeadTimeDays == nil || *x.LeadTimeDays != 30 {
		t.Fatalf("xylon D1 fields = %s %v %v", x.ItemType, x.Published, x.LeadTimeDays)
	}
	if x.Description == "" || regexp.MustCompile(`<|&nbsp;|\x{a0}`).MatchString(x.Description) {
		t.Fatalf("description not plain text: %q", x.Description)
	}
	f := e.product(t, flavioID(t))
	if f.CategoryCode != "SOF" || !slices.Equal(f.Collections, []string{"wanderlust"}) {
		t.Fatalf("flavio category %s collections %v", f.CategoryCode, f.Collections)
	}
	if !slices.Equal(f.Spaces, []string{"Sala", "Sala TV y estudio"}) {
		t.Fatalf("spaces = %v", f.Spaces)
	}
	for _, v := range f.Variants {
		if v.Attributes["Medidas"] == "" || v.Attributes["Color"] == "" {
			t.Fatalf("flavio attributes = %v", v.Attributes)
		}
	}
	a := e.product(t, anaia)
	if a.CategoryCode != "CAM" {
		t.Fatalf("anaia category = %s", a.CategoryCode)
	}
	if _, ok := a.Variants[0].Attributes["Size"]; ok || a.Variants[0].Attributes["Medidas"] == "" {
		t.Fatalf("Size not normalized: %v", a.Variants[0].Attributes)
	}
	for _, p := range []catalog.Product{x, f, a} {
		for _, v := range p.Variants {
			if !autoSKU.MatchString(v.SKU) || v.SKU[3:6] != p.CategoryCode {
				t.Fatalf("sku %q of %s", v.SKU, p.Slug)
			}
			price, ok, err := e.cat.CurrentPrice(context.Background(), v.ID, catalog.PublicList, now)
			if err != nil || !ok || !price.IsPositive() {
				t.Fatalf("price of %s: %v %v %v", v.SKU, price, ok, err)
			}
		}
	}
	imgs, err := e.cat.ListImages(context.Background(), f.ID)
	if err != nil {
		t.Fatal(err)
	}
	var withVariant int
	for _, im := range imgs {
		if im.VariantID != nil {
			withVariant++
		}
	}
	if len(imgs) != 2 || withVariant != 1 {
		t.Fatalf("flavio images = %+v", imgs)
	}
}

// flavioID is the Shopify id of the fixture product with Medidas and Color.
func flavioID(t *testing.T) int64 {
	t.Helper()
	snap, err := shopify.Load("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range snap.Products {
		if p.Handle == "sofa-flavio" {
			return p.ID
		}
	}
	t.Fatal("sofa-flavio not in testdata")
	return 0
}

func TestImport_Idempotent(t *testing.T) {
	e := newEnv(t)
	dir := fixtureDir(t)
	e.run(t, dir, false)
	tables := []string{"products", "variants", "product_images", "files", "variant_prices"}
	before := map[string]int{}
	for _, tb := range tables {
		before[tb] = e.count(t, tb)
	}
	rep := e.run(t, dir, false)
	if rep.Unchanged != 3 || rep.Created != 0 || rep.Updated != 0 || rep.SKUs != 0 || rep.Images != 0 {
		t.Fatalf("second run = %+v, want sin cambios: 3", rep)
	}
	for _, tb := range tables {
		if n := e.count(t, tb); n != before[tb] {
			t.Errorf("%s: %d rows, was %d", tb, n, before[tb])
		}
	}
}

func TestImport_ResumeAfterFailure(t *testing.T) {
	e := newEnv(t)
	dir := fixtureDir(t)
	img := filepath.Join(dir, "images", "44630933798991.png") // anaia's only image
	good, err := os.ReadFile(img)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(img, []byte("not an image"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := e.run(t, dir, false)
	if rep.Created != 2 || len(rep.Errors) != 1 {
		t.Fatalf("damaged run = %+v", rep)
	}
	if _, err := e.cat.ProductByShopifyID(context.Background(), anaia); err == nil {
		t.Fatal("the failed product was half imported")
	}
	if err := os.WriteFile(img, good, 0o644); err != nil {
		t.Fatal(err)
	}
	rep = e.run(t, dir, false)
	if rep.Created != 1 || rep.Unchanged != 2 || len(rep.Errors) != 0 {
		t.Fatalf("resumed run = %+v", rep)
	}
	if n := e.count(t, "products"); n != 3 {
		t.Fatalf("products = %d", n)
	}
}

func TestImport_KeepsManualChanges(t *testing.T) {
	e := newEnv(t)
	dir := fixtureDir(t)
	e.run(t, dir, false)
	x := e.product(t, xylon)
	stock := catalog.ItemStock
	if _, err := e.cat.UpdateProduct(ctx(), x.ID, catalog.ProductPatch{ItemType: &stock}); err != nil {
		t.Fatal(err)
	}
	sku := "NOCHERO-XYLON"
	if _, err := e.cat.UpdateVariant(ctx(), x.Variants[0].ID, catalog.VariantPatch{SKU: &sku}); err != nil {
		t.Fatal(err)
	}
	rep := e.run(t, dir, false)
	if len(rep.Errors) != 0 {
		t.Fatalf("reimport = %+v", rep)
	}
	x = e.product(t, xylon)
	if x.ItemType != catalog.ItemStock || x.Variants[0].SKU != sku {
		t.Fatalf("manual changes reverted: %s %s", x.ItemType, x.Variants[0].SKU)
	}
}

func TestImport_DryRun(t *testing.T) {
	e := newEnv(t)
	rep := e.run(t, fixtureDir(t), true)
	if rep.Created != 3 {
		t.Fatalf("dry run report = %+v", rep)
	}
	for _, tb := range []string{"products", "variants", "product_images", "files", "variant_prices"} {
		if n := e.count(t, tb); n != 0 {
			t.Errorf("dry run left %d rows in %s", n, tb)
		}
	}
	var audits int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entity IN ('product', 'variant')`).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 0 {
		t.Fatalf("dry run left %d audit rows", audits)
	}
}

func TestImport_UpdatesNameAndAddsVariant(t *testing.T) {
	e := newEnv(t)
	dir := fixtureDir(t)
	e.run(t, dir, false)
	snap, err := shopify.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := range snap.Products {
		if snap.Products[i].ID == xylon {
			snap.Products[i].Title = "Nochero Xylon II"
			v := snap.Products[i].Variants[0]
			v.ID++
			v.Price = "100.00"
			snap.Products[i].Variants = append(snap.Products[i].Variants, v)
		}
	}
	rep, err := e.imp.Run(ctx(), snap, shopify.Options{Now: now.Add(24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Updated != 1 || rep.Unchanged != 2 || rep.SKUs != 1 {
		t.Fatalf("report = %+v", rep)
	}
	x := e.product(t, xylon)
	if x.Name != "Nochero Xylon II" || len(x.Variants) != 2 || !autoSKU.MatchString(x.Variants[1].SKU) {
		t.Fatalf("product = %+v", x)
	}
}

func TestMapping(t *testing.T) {
	cases := map[string]string{"Size": "Medidas", "size": "Medidas", "Sze": "Medidas", "Medida": "Medidas", "Medidas": "Medidas", "Color ": "Color", "Tamaño ": "Tamaño"}
	for in, want := range cases {
		if got := shopify.OptionName(in); got != want {
			t.Errorf("OptionName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := shopify.PlainText("<p>Uno&nbsp;y <b>dos</b>.</p><p>Tres<br>cuatro</p>"); got != "Uno y dos.\n\nTres\ncuatro" {
		t.Errorf("PlainText = %q", got)
	}
	code, ok := shopify.CategoryFor([]string{"todos-los-productos", "sillas", "sofas"})
	if !ok || code != "SOF" {
		t.Errorf("CategoryFor = %s %v, want SOF", code, ok)
	}
	if _, ok := shopify.CategoryFor([]string{"coleccion-wanderlust"}); ok {
		t.Error("wanderlust is not a category")
	}
}
