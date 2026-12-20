package catalog

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/f3rn4ndo09/veta/internal/catalog/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/decimalx"
	"github.com/f3rn4ndo09/veta/internal/platform/files"
)

const maxImages = 30

// Image is a product picture, optionally tied to one variant. The file is
// served, to users with catalog access, at URL.
type Image struct {
	ID         uuid.UUID  `json:"id"`
	ProductID  uuid.UUID  `json:"product_id"`
	VariantID  *uuid.UUID `json:"variant_id"`
	FileSHA256 string     `json:"file_sha256"`
	Position   int        `json:"position"`
	Alt        string     `json:"alt"`
	URL        string     `json:"url"`
}

// ImageInput attaches an uploaded file to a product.
type ImageInput struct {
	FileSHA256 string
	VariantID  *uuid.UUID
	Alt        string
}

func toImage(r dbq.ProductImage) Image {
	return Image{
		ID: r.ID, ProductID: r.ProductID, VariantID: r.VariantID, FileSHA256: r.FileSha256,
		Position: int(r.Position), Alt: r.Alt, URL: "/api/v1/files/" + r.FileSha256,
	}
}

// ListImages returns the images of a product in display order.
func (s *Service) ListImages(ctx context.Context, productID uuid.UUID) ([]Image, error) {
	return listImages(ctx, dbq.New(db.ConnFrom(ctx, s.pool)), productID)
}

func listImages(ctx context.Context, q *dbq.Queries, productID uuid.UUID) ([]Image, error) {
	rows, err := q.ListImages(ctx, productID)
	if err != nil {
		return nil, fmt.Errorf("catalog: list images: %w", err)
	}
	out := make([]Image, len(rows))
	for i, r := range rows {
		out[i] = toImage(r)
	}
	return out, nil
}

// lockProductTx locks a product row or returns ErrNotFound.
func lockProductTx(ctx context.Context, q *dbq.Queries, id uuid.UUID) error {
	if _, err := q.LockProduct(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("catalog: lock product: %w", err)
	}
	return nil
}

// AddImage appends an already uploaded file to the product's images.
func (s *Service) AddImage(ctx context.Context, productID uuid.UUID, in ImageInput) (Image, error) {
	if !files.ValidSHA(in.FileSHA256) {
		return Image{}, bad("file_sha256", "El archivo no existe")
	}
	alt := strings.TrimSpace(in.Alt)
	if utf8.RuneCountInString(alt) > 200 {
		return Image{}, bad("alt", "El texto alternativo admite máximo 200 caracteres")
	}
	var out Image
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if err := lockProductTx(ctx, q, productID); err != nil {
			return err
		}
		if ok, err := q.FileExists(ctx, in.FileSHA256); err != nil {
			return fmt.Errorf("catalog: file: %w", err)
		} else if !ok {
			return bad("file_sha256", "El archivo no existe")
		}
		if in.VariantID != nil {
			v, err := q.GetVariant(ctx, *in.VariantID)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && v.ProductID != productID) {
				return bad("variant_id", "La variante no pertenece al producto")
			}
			if err != nil {
				return fmt.Errorf("catalog: variant: %w", err)
			}
		}
		pos, err := q.NextImagePosition(ctx, productID)
		if err != nil {
			return fmt.Errorf("catalog: image position: %w", err)
		}
		if pos > maxImages {
			return bad("file_sha256", fmt.Sprintf("El producto ya tiene el máximo de %d imágenes", maxImages))
		}
		row, err := q.InsertImage(ctx, dbq.InsertImageParams{ProductID: productID, VariantID: in.VariantID, FileSha256: in.FileSHA256, Position: pos, Alt: alt})
		if err != nil {
			return fmt.Errorf("catalog: insert image: %w", err)
		}
		out = toImage(row)
		return audit.Record(ctx, tx, audit.Entry{Action: "product.image.add", Entity: "product", EntityID: productID.String(), After: out})
	})
	if err != nil {
		return Image{}, err
	}
	return out, nil
}

// ReorderImages sets the display order; ids must be exactly the product's
// images.
func (s *Service) ReorderImages(ctx context.Context, productID uuid.UUID, ids []uuid.UUID) error {
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if err := lockProductTx(ctx, q, productID); err != nil {
			return err
		}
		cur, err := listImages(ctx, q, productID)
		if err != nil {
			return err
		}
		if len(ids) != len(cur) {
			return bad("order", "La lista debe incluir todas las imágenes del producto, una sola vez")
		}
		pos := make(map[uuid.UUID]int, len(ids))
		for i, id := range ids {
			if _, dup := pos[id]; dup {
				return bad("order", "La lista debe incluir todas las imágenes del producto, una sola vez")
			}
			pos[id] = i + 1
		}
		before := make([]uuid.UUID, len(cur))
		for i, img := range cur {
			before[i] = img.ID
			if _, ok := pos[img.ID]; !ok {
				return bad("order", "La lista debe incluir todas las imágenes del producto, una sola vez")
			}
		}
		for id, p := range pos {
			if err := q.SetImagePosition(ctx, dbq.SetImagePositionParams{ID: id, Position: int32(p)}); err != nil {
				return fmt.Errorf("catalog: image position: %w", err)
			}
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "product.image.reorder", Entity: "product", EntityID: productID.String(), Before: before, After: ids})
	})
}

// DeleteImage detaches an image from its product. The file itself stays:
// other products may share it (it is addressed by content).
func (s *Service) DeleteImage(ctx context.Context, id uuid.UUID) error {
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		row, err := q.GetImage(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("catalog: get image: %w", err)
		}
		if err := lockProductTx(ctx, q, row.ProductID); err != nil {
			return err
		}
		if err := q.DeleteImage(ctx, id); err != nil {
			return fmt.Errorf("catalog: delete image: %w", err)
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "product.image.delete", Entity: "product", EntityID: row.ProductID.String(), Before: toImage(row)})
	})
}

// VariantView is a variant with the prices in force today, per list code.
type VariantView struct {
	Variant
	Prices map[string]string `json:"prices"`
	// AvgCost is the global average cost; set only for users who may see
	// costs (operacion.catalogo.costos).
	AvgCost *string `json:"avg_cost,omitempty"`
}

// ProductView is a product with current prices and images.
type ProductView struct {
	Product
	Variants []VariantView `json:"variants"`
	Images   []Image       `json:"images"`
}

// GetProductView returns a product with its prices in force on the Bogotá
// date of instant on, and its images.
func (s *Service) GetProductView(ctx context.Context, id uuid.UUID, on time.Time) (ProductView, error) {
	q := dbq.New(db.ConnFrom(ctx, s.pool))
	p, err := loadProduct(ctx, q, id)
	if err != nil {
		return ProductView{}, err
	}
	return s.view(ctx, q, p, on)
}

// View completes an already loaded product with prices and images.
func (s *Service) View(ctx context.Context, p Product, on time.Time) (ProductView, error) {
	return s.view(ctx, dbq.New(db.ConnFrom(ctx, s.pool)), p, on)
}

func (s *Service) view(ctx context.Context, q *dbq.Queries, p Product, on time.Time) (ProductView, error) {
	rows, err := q.ProductPricesOn(ctx, dbq.ProductPricesOnParams{ProductID: p.ID, On: civilDate(BogotaDate(on))})
	if err != nil {
		return ProductView{}, fmt.Errorf("catalog: product prices: %w", err)
	}
	prices := map[uuid.UUID]map[string]string{}
	for _, r := range rows {
		d, err := decimalx.FromNumeric(r.Price)
		if err != nil {
			return ProductView{}, fmt.Errorf("catalog: price: %w", err)
		}
		if prices[r.VariantID] == nil {
			prices[r.VariantID] = map[string]string{}
		}
		prices[r.VariantID][r.ListCode] = d.StringFixed(2)
	}
	v := ProductView{Product: p, Variants: make([]VariantView, len(p.Variants))}
	for i, vr := range p.Variants {
		v.Variants[i] = VariantView{Variant: vr, Prices: prices[vr.ID]}
		if v.Variants[i].Prices == nil {
			v.Variants[i].Prices = map[string]string{}
		}
	}
	if v.Images, err = listImages(ctx, q, p.ID); err != nil {
		return ProductView{}, err
	}
	return v, nil
}

// safeCell neutralizes spreadsheet formula injection.
func safeCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

// ExportCSV writes one row per variant with its PUBLICO price in force on
// the Bogotá date of instant on. The export is audited.
func (s *Service) ExportCSV(ctx context.Context, w io.Writer, on time.Time) error {
	q := dbq.New(db.ConnFrom(ctx, s.pool))
	rows, err := q.ExportVariants(ctx, civilDate(BogotaDate(on)))
	if err != nil {
		return fmt.Errorf("catalog: export: %w", err)
	}
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		return audit.Record(ctx, tx, audit.Entry{Action: "catalog.export", Entity: "product", EntityID: "export", After: map[string]any{"rows": len(rows)}})
	})
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, "\xef\xbb\xbf"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"sku", "product", "category", "item_type", "published", "price_publico"}); err != nil {
		return err
	}
	for _, r := range rows {
		price := ""
		if r.PricePublico.Valid {
			d, err := decimalx.FromNumeric(r.PricePublico)
			if err != nil {
				return fmt.Errorf("catalog: export price: %w", err)
			}
			price = d.StringFixed(2)
		}
		pub := "no"
		if r.Published {
			pub = "si"
		}
		if err := cw.Write([]string{safeCell(r.Sku), safeCell(r.Product), r.Category, r.ItemType, pub, price}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
