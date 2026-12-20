// Package catalog administers categories, products, variants (each with a
// mandatory, unique SKU), prices and product images. Every write is audited
// in the same transaction.
package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/catalog/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/decimalx"
)

var (
	ErrNotFound = errors.New("catalog: not found")
	// ErrSKUTaken is returned when a SKU is already used by another variant.
	ErrSKUTaken = errors.New("catalog: sku already registered")
	// ErrSlugTaken is returned when a slug is already used by another product.
	ErrSlugTaken = errors.New("catalog: slug already registered")
	// ErrShopifyIDTaken is returned when a Shopify id is already linked.
	ErrShopifyIDTaken = errors.New("catalog: shopify id already linked")
	// ErrItemTypeLocked is returned when the item type would move between the
	// stock-keeping classes (stock, insumo) and the others while the product
	// has inventory movements.
	ErrItemTypeLocked = errors.New("catalog: item type locked by inventory movements")
)

// ValidationError names the offending field; Message is safe to show (Spanish).
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "catalog: invalid " + e.Field + ": " + e.Message }

func bad(field, msg string) error { return &ValidationError{Field: field, Message: msg} }

// Item types (spec 6.3). Only Stock and Insumo keep stock.
const (
	ItemStock      = "stock"
	ItemBajoPedido = "bajo_pedido"
	ItemServicio   = "servicio"
	ItemInsumo     = "insumo"
)

// Stockable reports whether products of this item type keep stock.
func Stockable(itemType string) bool { return itemType == ItemStock || itemType == ItemInsumo }

func validItemType(t string) bool {
	return t == ItemStock || t == ItemBajoPedido || t == ItemServicio || t == ItemInsumo
}

var slugRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

const (
	maxVariants   = 100
	maxAttributes = 10
	maxTags       = 20
)

// Variant is a sellable version of a product, identified by its SKU.
type Variant struct {
	ID         uuid.UUID         `json:"id"`
	ProductID  uuid.UUID         `json:"product_id"`
	SKU        string            `json:"sku"`
	Attributes map[string]string `json:"attributes"`
	Position   int               `json:"position"`
	Active     bool              `json:"active"`
	ShopifyID  *int64            `json:"shopify_id,omitempty"`
}

// Product is a stored product with its variants.
type Product struct {
	ID           uuid.UUID       `json:"id"`
	CategoryID   uuid.UUID       `json:"category_id"`
	CategoryCode string          `json:"category_code"`
	Name         string          `json:"name"`
	Slug         string          `json:"slug"`
	Description  string          `json:"description"`
	ItemType     string          `json:"item_type"`
	Unit         string          `json:"unit"`
	LeadTimeDays *int            `json:"lead_time_days"`
	TaxRate      decimal.Decimal `json:"tax_rate"`
	Materials    string          `json:"materials"`
	Dimensions   string          `json:"dimensions"`
	Spaces       []string        `json:"spaces"`
	Collections  []string        `json:"collections"`
	Published    bool            `json:"published"`
	Active       bool            `json:"active"`
	ShopifyID    *int64          `json:"shopify_id,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
	Variants     []Variant       `json:"variants"`
	skuSeq       int
}

// VariantInput holds a new variant. An empty SKU gets an automatic one.
type VariantInput struct {
	SKU        string
	Attributes map[string]string
	Active     *bool
	ShopifyID  *int64
}

// ProductInput holds a new product and its variants (at least one). An
// empty Slug is derived from the name; an empty Unit is "und"; a nil TaxRate
// is 19 %.
type ProductInput struct {
	CategoryID   uuid.UUID
	Name         string
	Slug         string
	Description  string
	ItemType     string
	Unit         string
	LeadTimeDays *int
	TaxRate      *decimal.Decimal
	Materials    string
	Dimensions   string
	Spaces       []string
	Collections  []string
	Published    bool
	ShopifyID    *int64
	Variants     []VariantInput
}

// ProductPatch holds the fields to change; nil fields stay as they are.
// ClearLeadTime removes the lead time.
type ProductPatch struct {
	CategoryID    *uuid.UUID
	Name          *string
	Slug          *string
	Description   *string
	ItemType      *string
	Unit          *string
	LeadTimeDays  *int
	ClearLeadTime bool
	TaxRate       *decimal.Decimal
	Materials     *string
	Dimensions    *string
	Spaces        *[]string
	Collections   *[]string
	Published     *bool
	Active        *bool
}

// VariantPatch holds the variant fields to change; nil fields stay as they are.
type VariantPatch struct {
	SKU        *string
	Attributes *map[string]string
	Position   *int
	Active     *bool
}

// MovementChecker reports, inside tx, whether any variant of a product has
// inventory movements. The inventory package provides it; catalog cannot
// import inventory.
type MovementChecker interface {
	ProductHasMovements(ctx context.Context, tx pgx.Tx, productID uuid.UUID) (bool, error)
}

// Service reads and writes the catalog.
type Service struct {
	pool      *pgxpool.Pool
	movements MovementChecker
}

// NewService returns a Service backed by pool.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// WithMovementChecker locks the item type of products with movements.
func (s *Service) WithMovementChecker(m MovementChecker) *Service { s.movements = m; return s }

// Pool returns the service's database pool.
func (s *Service) Pool() *pgxpool.Pool { return s.pool }

// ---- validation ----

func text(field string, v string, required bool, max int, label string) (string, error) {
	v = strings.TrimSpace(v)
	if (required && v == "") || utf8.RuneCountInString(v) > max {
		if required {
			return "", bad(field, fmt.Sprintf("%s es obligatorio (máximo %d caracteres)", label, max))
		}
		return "", bad(field, fmt.Sprintf("%s admite máximo %d caracteres", label, max))
	}
	return v, nil
}

func validSlug(v string) (string, error) {
	if !slugRe.MatchString(v) || len(v) > 120 {
		return "", bad("slug", "El slug solo admite minúsculas, dígitos y guiones (máximo 120)")
	}
	return v, nil
}

func validTags(field string, in []string) ([]string, error) {
	out := []string{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		if t == "" || slices.Contains(out, t) {
			continue
		}
		if utf8.RuneCountInString(t) > 60 {
			return nil, bad(field, "Cada valor admite máximo 60 caracteres")
		}
		out = append(out, t)
	}
	if len(out) > maxTags {
		return nil, bad(field, fmt.Sprintf("Máximo %d valores", maxTags))
	}
	return out, nil
}

func validLeadTime(v *int) error {
	if v != nil && (*v < 0 || *v > 365) {
		return bad("lead_time_days", "El tiempo de entrega debe estar entre 0 y 365 días")
	}
	return nil
}

func validTaxRate(d decimal.Decimal) error {
	if d.IsNegative() || d.GreaterThan(decimal.NewFromInt(100)) || !d.Equal(d.Round(2)) {
		return bad("tax_rate", "La tarifa de IVA debe estar entre 0 y 100, con máximo 2 decimales")
	}
	return nil
}

func validAttributes(field string, in map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(in))
	for k, v := range in {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "" || v == "" || utf8.RuneCountInString(k) > 60 || utf8.RuneCountInString(v) > 120 {
			return nil, bad(field, "Cada atributo necesita nombre (máximo 60) y valor (máximo 120)")
		}
		out[k] = v
	}
	if len(out) > maxAttributes {
		return nil, bad(field, fmt.Sprintf("Máximo %d atributos por variante", maxAttributes))
	}
	return out, nil
}

// ---- conversion ----

func int4(v *int) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*v), Valid: true}
}

func int8p(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func fromInt8(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func toVariant(r dbq.Variant) (Variant, error) {
	v := Variant{ID: r.ID, ProductID: r.ProductID, SKU: r.Sku, Position: int(r.Position), Active: r.Active, ShopifyID: fromInt8(r.ShopifyID)}
	if err := json.Unmarshal(r.Attributes, &v.Attributes); err != nil {
		return Variant{}, fmt.Errorf("catalog: variant attributes: %w", err)
	}
	if v.Attributes == nil {
		v.Attributes = map[string]string{}
	}
	return v, nil
}

func toProduct(r dbq.GetProductRow) (Product, error) {
	tax, err := decimalx.FromNumeric(r.TaxRate)
	if err != nil {
		return Product{}, fmt.Errorf("catalog: tax rate: %w", err)
	}
	p := Product{
		ID: r.ID, CategoryID: r.CategoryID, CategoryCode: r.CategoryCode, Name: r.Name, Slug: r.Slug,
		Description: r.Description, ItemType: r.ItemType, Unit: r.Unit, TaxRate: tax,
		Materials: r.Materials, Dimensions: r.Dimensions, Spaces: r.Spaces, Collections: r.Collections,
		Published: r.Published, Active: r.Active, ShopifyID: fromInt8(r.ShopifyID),
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time, skuSeq: int(r.SkuSeq),
	}
	if r.LeadTimeDays.Valid {
		n := int(r.LeadTimeDays.Int32)
		p.LeadTimeDays = &n
	}
	if p.Spaces == nil {
		p.Spaces = []string{}
	}
	if p.Collections == nil {
		p.Collections = []string{}
	}
	return p, nil
}

// conflict maps unique violations to the package's sentinel errors.
func conflict(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return nil
	}
	switch pgErr.ConstraintName {
	case "variants_sku_key":
		return ErrSKUTaken
	case "products_slug_key":
		return ErrSlugTaken
	case "products_shopify_id_key", "variants_shopify_id_key":
		return ErrShopifyIDTaken
	}
	return nil
}

// ---- reads ----

// GetProduct returns a product with its variants, active or not.
func (s *Service) GetProduct(ctx context.Context, id uuid.UUID) (Product, error) {
	return loadProduct(ctx, dbq.New(db.ConnFrom(ctx, s.pool)), id)
}

func loadProduct(ctx context.Context, q *dbq.Queries, id uuid.UUID) (Product, error) {
	row, err := q.GetProduct(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	if err != nil {
		return Product{}, fmt.Errorf("catalog: get product: %w", err)
	}
	p, err := toProduct(row)
	if err != nil {
		return Product{}, err
	}
	vs, err := q.ListVariants(ctx, id)
	if err != nil {
		return Product{}, fmt.Errorf("catalog: list variants: %w", err)
	}
	p.Variants = make([]Variant, len(vs))
	for i, r := range vs {
		if p.Variants[i], err = toVariant(r); err != nil {
			return Product{}, err
		}
	}
	return p, nil
}

// ProductFilter narrows ListProducts. Q matches the name (accents count),
// the slug (accents ignored) or any SKU. Zero values mean "any".
type ProductFilter struct {
	Q          string
	CategoryID *uuid.UUID
	ItemType   string
	Published  *bool
	Active     *bool
	Limit      int
	Offset     int
}

// ProductSummary is one row of the product list.
type ProductSummary struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	Slug         string    `json:"slug"`
	CategoryID   uuid.UUID `json:"category_id"`
	CategoryCode string    `json:"category_code"`
	CategoryName string    `json:"category_name"`
	ItemType     string    `json:"item_type"`
	Published    bool      `json:"published"`
	Active       bool      `json:"active"`
	VariantCount int       `json:"variant_count"`
	SKUs         []string  `json:"skus"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Limits of ListProducts.
const (
	DefaultLimit = 50
	MaxLimit     = 100
	MaxOffset    = 10000
)

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func contains(s string) string { return "%" + likeEscaper.Replace(s) + "%" }

// ListProducts returns a page of products ordered by name and the total
// number of matches.
func (s *Service) ListProducts(ctx context.Context, f ProductFilter) ([]ProductSummary, int, error) {
	if f.Limit == 0 {
		f.Limit = DefaultLimit
	}
	if f.Limit < 1 || f.Limit > MaxLimit {
		return nil, 0, bad("limit", fmt.Sprintf("limit debe estar entre 1 y %d", MaxLimit))
	}
	if f.Offset < 0 || f.Offset > MaxOffset {
		return nil, 0, bad("offset", fmt.Sprintf("offset debe estar entre 0 y %d", MaxOffset))
	}
	if f.ItemType != "" && !validItemType(f.ItemType) {
		return nil, 0, bad("item_type", "Tipo de ítem inválido")
	}
	p := dbq.SearchProductsParams{CategoryID: f.CategoryID, Lim: int32(f.Limit), Off: int32(f.Offset)}
	if f.ItemType != "" {
		p.ItemType = pgtype.Text{String: f.ItemType, Valid: true}
	}
	if f.Published != nil {
		p.Published = pgtype.Bool{Bool: *f.Published, Valid: true}
	}
	if f.Active != nil {
		p.Active = pgtype.Bool{Bool: *f.Active, Valid: true}
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		if utf8.RuneCountInString(q) > 100 {
			return nil, 0, bad("q", "La búsqueda admite máximo 100 caracteres")
		}
		p.NamePattern = contains(q)
		if slug := Slugify(q); slug != "" {
			p.SlugPattern = contains(slug)
		}
		p.SkuPattern = contains(strings.ToUpper(q))
	}
	q := dbq.New(db.ConnFrom(ctx, s.pool))
	rows, err := q.SearchProducts(ctx, p)
	if err != nil {
		return nil, 0, fmt.Errorf("catalog: search products: %w", err)
	}
	total, err := q.CountProducts(ctx, dbq.CountProductsParams{
		CategoryID: p.CategoryID, ItemType: p.ItemType, Published: p.Published, Active: p.Active,
		NamePattern: p.NamePattern, SlugPattern: p.SlugPattern, SkuPattern: p.SkuPattern,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("catalog: count products: %w", err)
	}
	out := make([]ProductSummary, len(rows))
	for i, r := range rows {
		out[i] = ProductSummary{
			ID: r.ID, Name: r.Name, Slug: r.Slug, CategoryID: r.CategoryID, CategoryCode: r.CategoryCode,
			CategoryName: r.CategoryName, ItemType: r.ItemType, Published: r.Published, Active: r.Active,
			VariantCount: int(r.VariantCount), SKUs: r.Skus, UpdatedAt: r.UpdatedAt.Time,
		}
		if out[i].SKUs == nil {
			out[i].SKUs = []string{}
		}
	}
	return out, int(total), nil
}

// ---- writes ----

// lockActiveCategory locks a category that must exist and be active.
func lockActiveCategory(ctx context.Context, q *dbq.Queries, id uuid.UUID) (dbq.Category, error) {
	c, err := q.LockCategory(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !c.Active) {
		return dbq.Category{}, bad("category_id", "La categoría no existe o está inactiva")
	}
	if err != nil {
		return dbq.Category{}, fmt.Errorf("catalog: lock category: %w", err)
	}
	return c, nil
}

// CreateProduct validates and stores a product with its variants in one
// transaction. Variants without SKU receive SX-<CAT>-<seq>-<pos>.
func (s *Service) CreateProduct(ctx context.Context, in ProductInput) (Product, error) {
	name, err := text("name", in.Name, true, 200, "El nombre")
	if err != nil {
		return Product{}, err
	}
	slug := in.Slug
	if slug == "" {
		slug = Slugify(name)
	}
	if slug, err = validSlug(slug); err != nil {
		return Product{}, err
	}
	if !validItemType(in.ItemType) {
		return Product{}, bad("item_type", "El tipo de ítem debe ser stock, bajo_pedido, servicio o insumo")
	}
	unit := in.Unit
	if strings.TrimSpace(unit) == "" {
		unit = "und"
	}
	if unit, err = text("unit", unit, true, 10, "La unidad"); err != nil {
		return Product{}, err
	}
	if err := validLeadTime(in.LeadTimeDays); err != nil {
		return Product{}, err
	}
	tax := decimal.NewFromInt(19)
	if in.TaxRate != nil {
		tax = *in.TaxRate
	}
	if err := validTaxRate(tax); err != nil {
		return Product{}, err
	}
	desc, err := text("description", in.Description, false, 5000, "La descripción")
	if err != nil {
		return Product{}, err
	}
	materials, err := text("materials", in.Materials, false, 500, "Materiales")
	if err != nil {
		return Product{}, err
	}
	dims, err := text("dimensions", in.Dimensions, false, 500, "Dimensiones")
	if err != nil {
		return Product{}, err
	}
	spaces, err := validTags("spaces", in.Spaces)
	if err != nil {
		return Product{}, err
	}
	colls, err := validTags("collections", in.Collections)
	if err != nil {
		return Product{}, err
	}
	if len(in.Variants) == 0 || len(in.Variants) > maxVariants {
		return Product{}, bad("variants", fmt.Sprintf("El producto necesita entre 1 y %d variantes", maxVariants))
	}
	seen := map[string]bool{}
	for i, v := range in.Variants {
		field := fmt.Sprintf("variants[%d]", i)
		if v.SKU != "" {
			if !ValidSKU(v.SKU) {
				return Product{}, bad(field+".sku", "El SKU admite de 3 a 40 mayúsculas, dígitos o guiones y no empieza por guion")
			}
			if seen[v.SKU] {
				return Product{}, ErrSKUTaken
			}
			seen[v.SKU] = true
		}
		if _, err := validAttributes(field+".attributes", v.Attributes); err != nil {
			return Product{}, err
		}
	}

	var out Product
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cat, err := lockActiveCategory(ctx, q, in.CategoryID)
		if err != nil {
			return err
		}
		seq, err := nextSeq(ctx, q, cat)
		if err != nil {
			return err
		}
		id, err := q.InsertProduct(ctx, dbq.InsertProductParams{
			CategoryID: cat.ID, Name: name, Slug: slug, Description: desc, ItemType: in.ItemType, Unit: unit,
			LeadTimeDays: int4(in.LeadTimeDays), TaxRate: decimalx.ToNumeric(tax), Materials: materials,
			Dimensions: dims, Spaces: spaces, Collections: colls, Published: in.Published,
			ShopifyID: int8p(in.ShopifyID), SkuSeq: int32(seq),
		})
		if err != nil {
			if c := conflict(err); c != nil {
				return c
			}
			return fmt.Errorf("catalog: insert product: %w", err)
		}
		for i, v := range in.Variants {
			if _, err := insertVariant(ctx, q, id, cat.Code, seq, i+1, v); err != nil {
				return err
			}
		}
		if out, err = loadProduct(ctx, q, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "product.create", Entity: "product", EntityID: id.String(), After: out})
	})
	if err != nil {
		return Product{}, err
	}
	return out, nil
}

func insertVariant(ctx context.Context, q *dbq.Queries, productID uuid.UUID, catCode string, seq, pos int, v VariantInput) (Variant, error) {
	attrs, err := validAttributes("attributes", v.Attributes)
	if err != nil {
		return Variant{}, err
	}
	raw, err := json.Marshal(attrs)
	if err != nil {
		return Variant{}, fmt.Errorf("catalog: attributes: %w", err)
	}
	sku := v.SKU
	if sku == "" {
		sku = FormatSKU(catCode, seq, pos)
	}
	active := true
	if v.Active != nil {
		active = *v.Active
	}
	row, err := q.InsertVariant(ctx, dbq.InsertVariantParams{
		ProductID: productID, Sku: sku, Attributes: raw, Position: int32(pos), Active: active, ShopifyID: int8p(v.ShopifyID),
	})
	if err != nil {
		if c := conflict(err); c != nil {
			return Variant{}, c
		}
		return Variant{}, fmt.Errorf("catalog: insert variant: %w", err)
	}
	return toVariant(row)
}

// ProductByShopifyID returns the product imported with that Shopify id.
func (s *Service) ProductByShopifyID(ctx context.Context, shopifyID int64) (Product, error) {
	q := dbq.New(db.ConnFrom(ctx, s.pool))
	id, err := q.ProductIDByShopifyID(ctx, pgtype.Int8{Int64: shopifyID, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	if err != nil {
		return Product{}, fmt.Errorf("catalog: product by shopify id: %w", err)
	}
	return loadProduct(ctx, q, id)
}

// UpdateProduct applies the non-nil fields of in. Moving a product to
// another category gives it a new sequence there; its existing SKUs stay.
// A change that alters nothing is not written nor audited.
func (s *Service) UpdateProduct(ctx context.Context, id uuid.UUID, in ProductPatch) (Product, error) {
	var out Product
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if _, err := q.LockProduct(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("catalog: lock product: %w", err)
		}
		cur, err := loadProduct(ctx, q, id)
		if err != nil {
			return err
		}
		next, err := s.patch(ctx, tx, q, cur, in)
		if err != nil {
			return err
		}
		if equalProduct(cur, next) {
			out = cur
			return nil
		}
		err = q.UpdateProduct(ctx, dbq.UpdateProductParams{
			ID: id, CategoryID: next.CategoryID, Name: next.Name, Slug: next.Slug, Description: next.Description,
			ItemType: next.ItemType, Unit: next.Unit, LeadTimeDays: int4(next.LeadTimeDays),
			TaxRate: decimalx.ToNumeric(next.TaxRate), Materials: next.Materials, Dimensions: next.Dimensions,
			Spaces: next.Spaces, Collections: next.Collections, Published: next.Published, Active: next.Active,
			SkuSeq: int32(next.skuSeq),
		})
		if err != nil {
			if c := conflict(err); c != nil {
				return c
			}
			return fmt.Errorf("catalog: update product: %w", err)
		}
		if out, err = loadProduct(ctx, q, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "product.update", Entity: "product", EntityID: id.String(), Before: cur, After: out})
	})
	if err != nil {
		return Product{}, err
	}
	return out, nil
}

func (s *Service) patch(ctx context.Context, tx pgx.Tx, q *dbq.Queries, cur Product, in ProductPatch) (Product, error) {
	next := cur
	var err error
	if in.Name != nil {
		if next.Name, err = text("name", *in.Name, true, 200, "El nombre"); err != nil {
			return Product{}, err
		}
	}
	if in.Slug != nil {
		if next.Slug, err = validSlug(*in.Slug); err != nil {
			return Product{}, err
		}
	}
	if in.Description != nil {
		if next.Description, err = text("description", *in.Description, false, 5000, "La descripción"); err != nil {
			return Product{}, err
		}
	}
	if in.Unit != nil {
		if next.Unit, err = text("unit", *in.Unit, true, 10, "La unidad"); err != nil {
			return Product{}, err
		}
	}
	if in.ClearLeadTime {
		next.LeadTimeDays = nil
	} else if in.LeadTimeDays != nil {
		if err := validLeadTime(in.LeadTimeDays); err != nil {
			return Product{}, err
		}
		n := *in.LeadTimeDays
		next.LeadTimeDays = &n
	}
	if in.TaxRate != nil {
		if err := validTaxRate(*in.TaxRate); err != nil {
			return Product{}, err
		}
		next.TaxRate = *in.TaxRate
	}
	if in.Materials != nil {
		if next.Materials, err = text("materials", *in.Materials, false, 500, "Materiales"); err != nil {
			return Product{}, err
		}
	}
	if in.Dimensions != nil {
		if next.Dimensions, err = text("dimensions", *in.Dimensions, false, 500, "Dimensiones"); err != nil {
			return Product{}, err
		}
	}
	if in.Spaces != nil {
		if next.Spaces, err = validTags("spaces", *in.Spaces); err != nil {
			return Product{}, err
		}
	}
	if in.Collections != nil {
		if next.Collections, err = validTags("collections", *in.Collections); err != nil {
			return Product{}, err
		}
	}
	if in.Published != nil {
		next.Published = *in.Published
	}
	if in.Active != nil {
		next.Active = *in.Active
	}
	if in.ItemType != nil && *in.ItemType != cur.ItemType {
		if !validItemType(*in.ItemType) {
			return Product{}, bad("item_type", "El tipo de ítem debe ser stock, bajo_pedido, servicio o insumo")
		}
		if Stockable(*in.ItemType) != Stockable(cur.ItemType) && s.movements != nil {
			has, err := s.movements.ProductHasMovements(ctx, tx, cur.ID)
			if err != nil {
				return Product{}, fmt.Errorf("catalog: movement check: %w", err)
			}
			if has {
				return Product{}, ErrItemTypeLocked
			}
		}
		next.ItemType = *in.ItemType
	}
	if in.CategoryID != nil && *in.CategoryID != cur.CategoryID {
		cat, err := lockActiveCategory(ctx, q, *in.CategoryID)
		if err != nil {
			return Product{}, err
		}
		if next.skuSeq, err = nextSeq(ctx, q, cat); err != nil {
			return Product{}, err
		}
		next.CategoryID, next.CategoryCode = cat.ID, cat.Code
	}
	return next, nil
}

func ptrEq[T comparable](a, b *T) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

func equalProduct(a, b Product) bool {
	return a.CategoryID == b.CategoryID && a.Name == b.Name && a.Slug == b.Slug && a.Description == b.Description &&
		a.ItemType == b.ItemType && a.Unit == b.Unit && ptrEq(a.LeadTimeDays, b.LeadTimeDays) &&
		a.TaxRate.Equal(b.TaxRate) && a.Materials == b.Materials && a.Dimensions == b.Dimensions &&
		slices.Equal(a.Spaces, b.Spaces) && slices.Equal(a.Collections, b.Collections) &&
		a.Published == b.Published && a.Active == b.Active
}

// AddVariant appends a variant to a product. Without SKU it receives the
// next automatic one for the product's current category and sequence.
func (s *Service) AddVariant(ctx context.Context, productID uuid.UUID, in VariantInput) (Variant, error) {
	if in.SKU != "" && !ValidSKU(in.SKU) {
		return Variant{}, bad("sku", "El SKU admite de 3 a 40 mayúsculas, dígitos o guiones y no empieza por guion")
	}
	var out Variant
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if _, err := q.LockProduct(ctx, productID); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("catalog: lock product: %w", err)
		}
		p, err := loadProduct(ctx, q, productID)
		if err != nil {
			return err
		}
		if len(p.Variants) >= maxVariants {
			return bad("variants", fmt.Sprintf("El producto ya tiene el máximo de %d variantes", maxVariants))
		}
		pos, err := q.MaxVariantPosition(ctx, productID)
		if err != nil {
			return fmt.Errorf("catalog: variant position: %w", err)
		}
		if out, err = insertVariant(ctx, q, productID, p.CategoryCode, p.skuSeq, int(pos)+1, in); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "variant.create", Entity: "variant", EntityID: out.ID.String(), After: out})
	})
	if err != nil {
		return Variant{}, err
	}
	return out, nil
}

// UpdateVariant applies the non-nil fields of in.
func (s *Service) UpdateVariant(ctx context.Context, id uuid.UUID, in VariantPatch) (Variant, error) {
	var out Variant
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		row, err := q.LockVariant(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("catalog: lock variant: %w", err)
		}
		cur, err := toVariant(row)
		if err != nil {
			return err
		}
		next := cur
		if in.SKU != nil {
			if !ValidSKU(*in.SKU) {
				return bad("sku", "El SKU admite de 3 a 40 mayúsculas, dígitos o guiones y no empieza por guion")
			}
			next.SKU = *in.SKU
		}
		if in.Attributes != nil {
			if next.Attributes, err = validAttributes("attributes", *in.Attributes); err != nil {
				return err
			}
		}
		if in.Position != nil {
			if *in.Position < 1 || *in.Position > 1000 {
				return bad("position", "La posición debe estar entre 1 y 1000")
			}
			next.Position = *in.Position
		}
		if in.Active != nil {
			next.Active = *in.Active
		}
		if next.SKU == cur.SKU && maps(next.Attributes, cur.Attributes) && next.Position == cur.Position && next.Active == cur.Active {
			out = cur
			return nil
		}
		raw, err := json.Marshal(next.Attributes)
		if err != nil {
			return fmt.Errorf("catalog: attributes: %w", err)
		}
		row, err = q.UpdateVariant(ctx, dbq.UpdateVariantParams{ID: id, Sku: next.SKU, Attributes: raw, Position: int32(next.Position), Active: next.Active})
		if err != nil {
			if c := conflict(err); c != nil {
				return c
			}
			return fmt.Errorf("catalog: update variant: %w", err)
		}
		if out, err = toVariant(row); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "variant.update", Entity: "variant", EntityID: id.String(), Before: cur, After: out})
	})
	if err != nil {
		return Variant{}, err
	}
	return out, nil
}

func maps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}
