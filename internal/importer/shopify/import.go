package shopify

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/catalog"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/decimalx"
	"github.com/f3rn4ndo09/veta/internal/platform/files"
)

// Decision D1: Shopify keeps no stock, so imported products are made to
// order with this lead time.
const importLeadTimeDays = 30

// Options tunes a run. Now dates the prices (its Bogotá date); zero means
// time.Now.
type Options struct {
	DryRun bool
	Now    time.Time
}

// Report counts what a run did. Errors name products that were not
// imported; each product is all or nothing.
type Report struct {
	Created   int
	Updated   int
	Unchanged int
	Images    int
	SKUs      int
	Warnings  []string
	Errors    []string
}

// String formats the report for the CLI, in Spanish.
func (r Report) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "creados: %d\nactualizados: %d\nsin cambios: %d\nimágenes: %d\nSKU asignados: %d\n",
		r.Created, r.Updated, r.Unchanged, r.Images, r.SKUs)
	fmt.Fprintf(&b, "advertencias: %d\n", len(r.Warnings))
	for _, w := range r.Warnings {
		fmt.Fprintf(&b, "  - %s\n", w)
	}
	fmt.Fprintf(&b, "errores: %d\n", len(r.Errors))
	for _, e := range r.Errors {
		fmt.Fprintf(&b, "  - %s\n", e)
	}
	return b.String()
}

// Importer writes a snapshot into the catalog.
type Importer struct {
	pool  *pgxpool.Pool
	cat   *catalog.Service
	files *files.Store
}

// NewImporter returns an importer.
func NewImporter(pool *pgxpool.Pool, cat *catalog.Service, st *files.Store) *Importer {
	return &Importer{pool: pool, cat: cat, files: st}
}

var errDryRun = errors.New("shopify: dry run")

// Run imports every product of snap, each in its own transaction keyed by
// its Shopify id. With DryRun the whole run happens in one transaction that
// is rolled back (each product in a savepoint), so no row is left; image
// bytes may stay on disk, unreferenced.
func (im *Importer) Run(ctx context.Context, snap Snapshot, opts Options) (Report, error) {
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	cats, err := im.cat.ListCategories(ctx, false)
	if err != nil {
		return Report{}, err
	}
	catIDs := make(map[string]uuid.UUID, len(cats))
	for _, c := range cats {
		catIDs[c.Code] = c.ID
	}
	if _, ok := catIDs[FallbackCategory]; !ok {
		return Report{}, fmt.Errorf("shopify: category %s is missing or inactive", FallbackCategory)
	}
	var rep Report
	if !opts.DryRun {
		im.each(ctx, snap, catIDs, opts, &rep)
		return rep, nil
	}
	err = db.InTx(ctx, im.pool, func(tx pgx.Tx) error {
		im.each(db.WithTx(ctx, tx), snap, catIDs, opts, &rep)
		return errDryRun
	})
	if !errors.Is(err, errDryRun) {
		return Report{}, err
	}
	return rep, nil
}

type outcome int

const (
	unchanged outcome = iota
	created
	updated
)

type result struct {
	outcome  outcome
	images   int
	skus     int
	warnings []string
}

func (im *Importer) each(ctx context.Context, snap Snapshot, catIDs map[string]uuid.UUID, opts Options, rep *Report) {
	for _, p := range snap.Products {
		var res result
		err := db.InTx(ctx, im.pool, func(tx pgx.Tx) error {
			res = result{}
			return im.one(db.WithTx(ctx, tx), tx, snap, p, catIDs, opts.Now, &res)
		})
		if err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("%s (%d): %v", p.Handle, p.ID, err))
			continue
		}
		switch res.outcome {
		case created:
			rep.Created++
		case updated:
			rep.Updated++
		default:
			rep.Unchanged++
		}
		rep.Images += res.images
		rep.SKUs += res.skus
		rep.Warnings = append(rep.Warnings, res.warnings...)
	}
}

func (r *result) warn(p Product, format string, args ...any) {
	r.warnings = append(r.warnings, fmt.Sprintf("%s (%d): ", p.Handle, p.ID)+fmt.Sprintf(format, args...))
}

func (r *result) changed() {
	if r.outcome == unchanged {
		r.outcome = updated
	}
}

// one imports p inside tx (ctx carries it, so catalog calls join it).
func (im *Importer) one(ctx context.Context, tx pgx.Tx, snap Snapshot, p Product, catIDs map[string]uuid.UUID, now time.Time, res *result) error {
	if len(p.Variants) == 0 {
		return errors.New("el producto no tiene variantes")
	}
	prices := make(map[int64]decimal.Decimal, len(p.Variants))
	for _, v := range p.Variants {
		d, err := decimalx.ParseMoney(v.Price)
		if err != nil {
			return fmt.Errorf("precio de la variante %d: %w", v.ID, err)
		}
		prices[v.ID] = d
	}
	variants := slices.Clone(p.Variants)
	sort.SliceStable(variants, func(i, j int) bool { return variants[i].Position < variants[j].Position })
	name := strings.TrimSpace(p.Title)
	desc := PlainText(p.BodyHTML)

	prod, err := im.cat.ProductByShopifyID(ctx, p.ID)
	switch {
	case errors.Is(err, catalog.ErrNotFound):
		if prod, err = im.create(ctx, snap, p, variants, name, desc, catIDs, res); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		if prod, err = im.update(ctx, p, prod, variants, name, desc, res); err != nil {
			return err
		}
	}

	byShopify := make(map[int64]catalog.Variant, len(prod.Variants))
	for _, v := range prod.Variants {
		if v.ShopifyID != nil {
			byShopify[*v.ShopifyID] = v
		}
	}
	for _, sv := range variants {
		v, ok := byShopify[sv.ID]
		if !ok {
			continue
		}
		if err := im.price(ctx, p, v, prices[sv.ID], now, res); err != nil {
			return err
		}
	}
	return im.images(ctx, tx, snap, p, prod, byShopify, name, res)
}

func (im *Importer) create(ctx context.Context, snap Snapshot, p Product, variants []Variant, name, desc string, catIDs map[string]uuid.UUID, res *result) (catalog.Product, error) {
	code, ok := CategoryFor(snap.Collections[p.ID])
	if !ok {
		code = FallbackCategory
		res.warn(p, "sin colección de categoría; queda en %s (Sin categoría)", FallbackCategory)
	}
	catID, ok := catIDs[code]
	if !ok {
		return catalog.Product{}, fmt.Errorf("la categoría %s no existe o está inactiva", code)
	}
	lead := importLeadTimeDays
	id := p.ID
	in := catalog.ProductInput{
		CategoryID: catID, Name: name, Slug: catalog.Slugify(p.Handle), Description: desc,
		ItemType: catalog.ItemBajoPedido, LeadTimeDays: &lead,
		Spaces: Spaces(p.Tags), Collections: CollectionTags(snap.Collections[p.ID]),
		ShopifyID: &id,
	}
	for _, v := range variants {
		active, vid := v.Available, v.ID
		in.Published = in.Published || v.Available
		in.Variants = append(in.Variants, catalog.VariantInput{Attributes: Attributes(p.Options, v), Active: &active, ShopifyID: &vid})
	}
	prod, err := im.cat.CreateProduct(ctx, in)
	if err != nil {
		return catalog.Product{}, err
	}
	res.outcome = created
	res.skus += len(prod.Variants)
	return prod, nil
}

// update refreshes name, description and variant attributes and adds new
// variants. SKU, item type, publication and category are never touched:
// they may have been changed by hand since the first import.
func (im *Importer) update(ctx context.Context, p Product, cur catalog.Product, variants []Variant, name, desc string, res *result) (catalog.Product, error) {
	var patch catalog.ProductPatch
	if cur.Name != name {
		patch.Name = &name
	}
	if cur.Description != desc {
		patch.Description = &desc
	}
	if patch.Name != nil || patch.Description != nil {
		if _, err := im.cat.UpdateProduct(ctx, cur.ID, patch); err != nil {
			return catalog.Product{}, err
		}
		res.changed()
	}
	existing := make(map[int64]catalog.Variant, len(cur.Variants))
	for _, v := range cur.Variants {
		if v.ShopifyID != nil {
			existing[*v.ShopifyID] = v
		}
	}
	for _, sv := range variants {
		attrs := Attributes(p.Options, sv)
		if v, ok := existing[sv.ID]; ok {
			if !sameAttrs(v.Attributes, attrs) {
				if _, err := im.cat.UpdateVariant(ctx, v.ID, catalog.VariantPatch{Attributes: &attrs}); err != nil {
					return catalog.Product{}, err
				}
				res.changed()
			}
			continue
		}
		active, vid := sv.Available, sv.ID
		if _, err := im.cat.AddVariant(ctx, cur.ID, catalog.VariantInput{Attributes: attrs, Active: &active, ShopifyID: &vid}); err != nil {
			return catalog.Product{}, err
		}
		res.skus++
		res.changed()
	}
	return im.cat.ProductByShopifyID(ctx, p.ID)
}

func sameAttrs(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// price adds the Shopify price from today when it differs from the one in
// force. A price already set for today is never replaced.
func (im *Importer) price(ctx context.Context, p Product, v catalog.Variant, price decimal.Decimal, now time.Time, res *result) error {
	cur, ok, err := im.cat.CurrentPrice(ctx, v.ID, catalog.PublicList, now)
	if err != nil {
		return err
	}
	if ok && cur.Equal(price) {
		return nil
	}
	err = im.cat.SetPrice(ctx, v.ID, catalog.PublicList, price, catalog.BogotaDate(now))
	if errors.Is(err, catalog.ErrPriceExists) {
		res.warn(p, "el precio de %s ya fue fijado hoy (%s); no se cambia a %s", v.SKU, cur.StringFixed(2), price.StringFixed(2))
		return nil
	}
	if err != nil {
		return err
	}
	res.changed()
	return nil
}

type wantImage struct {
	sha     string
	variant *uuid.UUID
	alt     string
}

// images stores the product's images and replaces the product's image list
// when it differs from Shopify's. An image of several variants is attached
// once per variant.
func (im *Importer) images(ctx context.Context, tx pgx.Tx, snap Snapshot, p Product, prod catalog.Product, byShopify map[int64]catalog.Variant, name string, res *result) error {
	imgs := slices.Clone(p.Images)
	sort.SliceStable(imgs, func(i, j int) bool { return imgs[i].Position < imgs[j].Position })
	alt := name
	if utf8.RuneCountInString(alt) > 200 {
		alt = string([]rune(alt)[:200])
	}
	var want []wantImage
	for _, si := range imgs {
		f, err := im.put(ctx, tx, snap, si)
		if err != nil {
			return err
		}
		a := alt
		if si.Alt != nil && strings.TrimSpace(*si.Alt) != "" && utf8.RuneCountInString(strings.TrimSpace(*si.Alt)) <= 200 {
			a = strings.TrimSpace(*si.Alt)
		}
		var attached bool
		for _, sv := range si.VariantIDs {
			if v, ok := byShopify[sv]; ok {
				id := v.ID
				want = append(want, wantImage{sha: f.SHA256, variant: &id, alt: a})
				attached = true
			}
		}
		if !attached {
			want = append(want, wantImage{sha: f.SHA256, alt: a})
		}
	}
	have, err := im.cat.ListImages(ctx, prod.ID)
	if err != nil {
		return err
	}
	if sameImages(have, want) {
		return nil
	}
	for _, h := range have {
		if err := im.cat.DeleteImage(ctx, h.ID); err != nil {
			return err
		}
	}
	for _, w := range want {
		if _, err := im.cat.AddImage(ctx, prod.ID, catalog.ImageInput{FileSHA256: w.sha, VariantID: w.variant, Alt: w.alt}); err != nil {
			return err
		}
	}
	res.images += len(want)
	res.changed()
	return nil
}

func (im *Importer) put(ctx context.Context, tx pgx.Tx, snap Snapshot, si Image) (files.File, error) {
	path, err := snap.imagePath(si.ID)
	if err != nil {
		return files.File{}, err
	}
	fh, err := os.Open(path)
	if err != nil {
		return files.File{}, err
	}
	defer fh.Close()
	f, err := im.files.Put(ctx, tx, fh, filepath.Base(path))
	if err != nil {
		return files.File{}, fmt.Errorf("imagen %d: %w", si.ID, err)
	}
	return f, nil
}

func sameImages(have []catalog.Image, want []wantImage) bool {
	if len(have) != len(want) {
		return false
	}
	for i, h := range have {
		w := want[i]
		if h.FileSHA256 != w.sha || h.Alt != w.alt || (h.VariantID == nil) != (w.variant == nil) ||
			(h.VariantID != nil && *h.VariantID != *w.variant) {
			return false
		}
	}
	return true
}
