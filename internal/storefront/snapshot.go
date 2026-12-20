// Package storefront builds the read model that crosses to veta-public: the
// published catalog, with public prices and availability per sede. It reads
// catalog and inventory tables directly (read-only) so that neither of those
// packages has to import the other. Costs, balances per bodega, third
// parties and users never enter this package's types.
package storefront

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/catalog"
	"github.com/f3rn4ndo09/veta/internal/platform/decimalx"
	"github.com/f3rn4ndo09/veta/internal/storefront/dbq"
)

// MaxPublicQuantity caps the quantity shown per sede: the web needs "there
// are some", not the exact stock.
const MaxPublicQuantity = 10

// Snapshot is the published catalog at one moment.
type Snapshot struct {
	GeneratedAt time.Time     `json:"generated_at"`
	Categories  []PubCategory `json:"categories"`
	Products    []PubProduct  `json:"products"`
}

// PubCategory is an active category.
type PubCategory struct {
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	Position   int     `json:"position"`
	ParentCode *string `json:"parent_code"`
}

// PubProduct is a published, active product of type stock or bajo_pedido
// with at least one active, priced variant.
type PubProduct struct {
	Slug         string       `json:"slug"`
	Name         string       `json:"name"`
	Description  string       `json:"description"`
	CategoryCode string       `json:"category_code"`
	Materials    string       `json:"materials"`
	Dimensions   string       `json:"dimensions"`
	Spaces       []string     `json:"spaces"`
	Collections  []string     `json:"collections"`
	ItemType     string       `json:"item_type"`
	LeadTimeDays *int         `json:"lead_time_days"`
	Variants     []PubVariant `json:"variants"`
	Images       []PubImage   `json:"images"`
}

// PubVariant is an active variant with its current public price (IVA
// included), as a string with two decimals.
type PubVariant struct {
	SKU          string            `json:"sku"`
	Attributes   map[string]string `json:"attributes"`
	Price        string            `json:"price"`
	Currency     string            `json:"currency"`
	Availability []Availability    `json:"availability"`
}

// Availability is what the web may say about one sede: in stock and how
// many (capped at MaxPublicQuantity) for stock items, made to order for
// bajo_pedido items.
type Availability struct {
	SedeCode    string `json:"sede_code"`
	InStock     bool   `json:"in_stock"`
	Quantity    int    `json:"quantity"`
	MadeToOrder bool   `json:"made_to_order"`
}

// PubImage is an image of a published product; VariantSKU is set when the
// image belongs to one active variant.
type PubImage struct {
	SHA256     string  `json:"sha256"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Alt        string  `json:"alt"`
	VariantSKU *string `json:"variant_sku,omitempty"`
}

var pgxTxRepeatableRead = pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}

// Service builds snapshots.
type Service struct{ pool *pgxpool.Pool }

// NewService returns a storefront service.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

func civil(on time.Time) pgtype.Date {
	return pgtype.Date{Time: catalog.BogotaDate(on), Valid: true}
}

// PublishedSnapshot returns the catalog published on the Bogotá date of on,
// and its ETag: the SHA-256 of the canonical JSON of everything but
// GeneratedAt, so it changes only when the content does.
func (s *Service) PublishedSnapshot(ctx context.Context, on time.Time) (Snapshot, string, error) {
	// One repeatable-read transaction, so the pieces agree with each other.
	tx, err := s.pool.BeginTx(ctx, pgxTxRepeatableRead)
	if err != nil {
		return Snapshot{}, "", fmt.Errorf("storefront: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := dbq.New(tx)

	cats, err := q.PubCategories(ctx)
	if err != nil {
		return Snapshot{}, "", fmt.Errorf("storefront: categories: %w", err)
	}
	prods, err := q.PubProducts(ctx)
	if err != nil {
		return Snapshot{}, "", fmt.Errorf("storefront: products: %w", err)
	}
	vars, err := q.PubVariants(ctx, civil(on))
	if err != nil {
		return Snapshot{}, "", fmt.Errorf("storefront: variants: %w", err)
	}
	sedes, err := q.PubSedes(ctx)
	if err != nil {
		return Snapshot{}, "", fmt.Errorf("storefront: sedes: %w", err)
	}
	ids := make([]uuid.UUID, len(vars))
	for i, v := range vars {
		ids[i] = v.ID
	}
	stockRows, err := q.PubStock(ctx, ids)
	if err != nil {
		return Snapshot{}, "", fmt.Errorf("storefront: stock: %w", err)
	}
	imgs, err := q.PubImages(ctx)
	if err != nil {
		return Snapshot{}, "", fmt.Errorf("storefront: images: %w", err)
	}

	stock := make(map[uuid.UUID]map[string]decimal.Decimal)
	for _, r := range stockRows {
		qty, err := decimalx.FromNumeric(r.OnHand)
		if err != nil {
			return Snapshot{}, "", fmt.Errorf("storefront: stock value: %w", err)
		}
		if stock[r.VariantID] == nil {
			stock[r.VariantID] = make(map[string]decimal.Decimal)
		}
		stock[r.VariantID][r.SedeCode] = qty
	}

	snap := Snapshot{Categories: make([]PubCategory, len(cats)), Products: []PubProduct{}}
	for i, c := range cats {
		snap.Categories[i] = PubCategory{Code: c.Code, Name: c.Name, Position: int(c.Position), ParentCode: text(c.ParentCode)}
	}

	variants := make(map[uuid.UUID][]dbq.PubVariantsRow)
	for _, v := range vars {
		variants[v.ProductID] = append(variants[v.ProductID], v)
	}
	images := make(map[uuid.UUID][]PubImage)
	for _, im := range imgs {
		images[im.ProductID] = append(images[im.ProductID], PubImage{
			SHA256: im.FileSha256, Width: int(im.Width.Int32), Height: int(im.Height.Int32), Alt: im.Alt, VariantSKU: text(im.VariantSku),
		})
	}
	for _, p := range prods {
		vs := variants[p.ID]
		if len(vs) == 0 {
			continue // nothing to sell yet: no active variant with a price
		}
		pp := PubProduct{
			Slug: p.Slug, Name: p.Name, Description: p.Description, CategoryCode: p.CategoryCode,
			Materials: p.Materials, Dimensions: p.Dimensions, Spaces: nonNil(p.Spaces), Collections: nonNil(p.Collections),
			ItemType: p.ItemType, Variants: make([]PubVariant, 0, len(vs)), Images: images[p.ID],
		}
		if pp.Images == nil {
			pp.Images = []PubImage{}
		}
		if p.LeadTimeDays.Valid {
			d := int(p.LeadTimeDays.Int32)
			pp.LeadTimeDays = &d
		}
		for _, v := range vs {
			pv, err := pubVariant(v, p.ItemType, sedes, stock[v.ID])
			if err != nil {
				return Snapshot{}, "", err
			}
			pp.Variants = append(pp.Variants, pv)
		}
		snap.Products = append(snap.Products, pp)
	}
	if err := tx.Commit(ctx); err != nil {
		return Snapshot{}, "", fmt.Errorf("storefront: commit: %w", err)
	}

	etag, err := ETag(snap)
	if err != nil {
		return Snapshot{}, "", err
	}
	snap.GeneratedAt = on.UTC()
	return snap, etag, nil
}

func pubVariant(v dbq.PubVariantsRow, itemType string, sedes []string, stock map[string]decimal.Decimal) (PubVariant, error) {
	price, err := decimalx.FromNumeric(v.Price)
	if err != nil {
		return PubVariant{}, fmt.Errorf("storefront: price of %s: %w", v.Sku, err)
	}
	attrs := map[string]string{}
	if len(v.Attributes) > 0 {
		if err := json.Unmarshal(v.Attributes, &attrs); err != nil {
			return PubVariant{}, fmt.Errorf("storefront: attributes of %s: %w", v.Sku, err)
		}
	}
	pv := PubVariant{SKU: v.Sku, Attributes: attrs, Price: price.StringFixed(2), Currency: "COP", Availability: make([]Availability, len(sedes))}
	for i, sede := range sedes {
		a := Availability{SedeCode: sede}
		if itemType == catalog.ItemBajoPedido {
			a.MadeToOrder = true
		} else {
			a.Quantity = publicQuantity(stock[sede])
			a.InStock = a.Quantity > 0
		}
		pv.Availability[i] = a
	}
	return pv, nil
}

// publicQuantity is the whole units on hand, capped at MaxPublicQuantity.
func publicQuantity(q decimal.Decimal) int {
	if q.GreaterThanOrEqual(decimal.NewFromInt(MaxPublicQuantity)) {
		return MaxPublicQuantity
	}
	if !q.IsPositive() {
		return 0
	}
	return int(q.Floor().IntPart())
}

// ETag is the quoted SHA-256 of the snapshot's canonical JSON, ignoring
// GeneratedAt. encoding/json writes struct fields in declaration order and
// map keys sorted, and every slice comes from an ORDER BY query, so equal
// content always gives equal bytes.
func ETag(s Snapshot) (string, error) {
	s.GeneratedAt = time.Time{}
	b, err := json.Marshal(s)
	if err != nil {
		return "", fmt.Errorf("storefront: etag: %w", err)
	}
	sum := sha256.Sum256(b)
	return `"` + hex.EncodeToString(sum[:]) + `"`, nil
}

// IsPublishedImage reports whether sha is an image of a product the
// snapshot of on offers.
func (s *Service) IsPublishedImage(ctx context.Context, sha string, on time.Time) (bool, error) {
	ok, err := dbq.New(s.pool).IsPublishedImage(ctx, dbq.IsPublishedImageParams{Sha256: sha, OnDate: civil(on)})
	if err != nil {
		return false, fmt.Errorf("storefront: published image: %w", err)
	}
	return ok, nil
}

func text(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	s := t.String
	return &s
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
