// Package pubapi holds the types of the published catalog snapshot: what
// the ERP hands to veta-public and what veta-public serves under /v1. It
// imports nothing from the database layer.
package pubapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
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

// ETag is the quoted SHA-256 of the snapshot's canonical JSON, ignoring
// GeneratedAt. encoding/json writes struct fields in declaration order and
// map keys sorted, and every slice comes from an ORDER BY query, so equal
// content always gives equal bytes.
func ETag(s Snapshot) (string, error) {
	s.GeneratedAt = time.Time{}
	b, err := json.Marshal(s)
	if err != nil {
		return "", fmt.Errorf("pubapi: etag: %w", err)
	}
	sum := sha256.Sum256(b)
	return `"` + hex.EncodeToString(sum[:]) + `"`, nil
}
