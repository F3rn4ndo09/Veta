// Package shopify loads an offline snapshot of the public Shopify catalog
// (written by deploy/scripts/shopify-snapshot.sh) and imports it into the
// catalog, idempotently: the key is the Shopify id of products and variants.
package shopify

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Product is a product of Shopify's public products.json.
type Product struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	Handle      string    `json:"handle"`
	BodyHTML    string    `json:"body_html"`
	ProductType string    `json:"product_type"`
	Tags        []string  `json:"tags"`
	Variants    []Variant `json:"variants"`
	Images      []Image   `json:"images"`
	Options     []Option  `json:"options"`
}

// Variant is a Shopify variant. Price is a decimal string.
type Variant struct {
	ID        int64   `json:"id"`
	Title     string  `json:"title"`
	Option1   *string `json:"option1"`
	Option2   *string `json:"option2"`
	Option3   *string `json:"option3"`
	SKU       *string `json:"sku"`
	Available bool    `json:"available"`
	Price     string  `json:"price"`
	Position  int     `json:"position"`
}

// Image is a Shopify product image; VariantIDs are the variants it shows.
type Image struct {
	ID         int64   `json:"id"`
	Position   int     `json:"position"`
	VariantIDs []int64 `json:"variant_ids"`
	Src        string  `json:"src"`
	Alt        *string `json:"alt"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
}

// Option is a product option (Medidas, Color…), in position order.
type Option struct {
	Name     string   `json:"name"`
	Position int      `json:"position"`
	Values   []string `json:"values"`
}

// Snapshot is a loaded snapshot directory.
type Snapshot struct {
	Dir      string
	Products []Product
	// Collections maps a product id to the handles of its collections.
	Collections map[int64][]string
}

type productsPage struct {
	Products []Product `json:"products"`
}

type collectionsFile struct {
	Collections []struct {
		Handle string `json:"handle"`
	} `json:"collections"`
}

type membersFile struct {
	Products []struct {
		ID int64 `json:"id"`
	} `json:"products"`
}

func readJSON(path string, dst any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Load reads dir: products/page-N.json, collections.json and
// collections/<handle>.json. Products appearing twice (pages overlap when
// the shop changes during the download) are kept once.
func Load(dir string) (Snapshot, error) {
	pages, err := filepath.Glob(filepath.Join(dir, "products", "page-*.json"))
	if err != nil {
		return Snapshot{}, err
	}
	if len(pages) == 0 {
		return Snapshot{}, fmt.Errorf("shopify: no products/page-*.json in %s", dir)
	}
	sort.Slice(pages, func(i, j int) bool { return pageNum(pages[i]) < pageNum(pages[j]) })
	snap := Snapshot{Dir: dir, Collections: map[int64][]string{}}
	seen := map[int64]bool{}
	for _, p := range pages {
		var page productsPage
		if err := readJSON(p, &page); err != nil {
			return Snapshot{}, fmt.Errorf("shopify: %w", err)
		}
		for _, prod := range page.Products {
			if !seen[prod.ID] {
				seen[prod.ID] = true
				snap.Products = append(snap.Products, prod)
			}
		}
	}
	var cols collectionsFile
	if err := readJSON(filepath.Join(dir, "collections.json"), &cols); err != nil {
		return Snapshot{}, fmt.Errorf("shopify: %w", err)
	}
	for _, c := range cols.Collections {
		if !validHandle(c.Handle) {
			return Snapshot{}, fmt.Errorf("shopify: invalid collection handle %q", c.Handle)
		}
		var m membersFile
		err := readJSON(filepath.Join(dir, "collections", c.Handle+".json"), &m)
		if errors.Is(err, os.ErrNotExist) {
			continue // an empty collection has no file
		}
		if err != nil {
			return Snapshot{}, fmt.Errorf("shopify: %w", err)
		}
		for _, p := range m.Products {
			snap.Collections[p.ID] = append(snap.Collections[p.ID], c.Handle)
		}
	}
	return snap, nil
}

func pageNum(path string) int {
	s := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "page-"), ".json")
	n, _ := strconv.Atoi(s)
	return n
}

// validHandle keeps collection handles from escaping the snapshot directory.
func validHandle(h string) bool {
	if h == "" || len(h) > 255 {
		return false
	}
	for _, r := range h {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// imagePath finds images/<id>.<ext> for a Shopify image.
func (s Snapshot) imagePath(id int64) (string, error) {
	m, err := filepath.Glob(filepath.Join(s.Dir, "images", strconv.FormatInt(id, 10)+".*"))
	if err != nil {
		return "", err
	}
	if len(m) == 0 {
		return "", fmt.Errorf("imagen %d no está en la instantánea", id)
	}
	return m[0], nil
}
