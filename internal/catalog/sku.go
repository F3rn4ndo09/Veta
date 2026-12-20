package catalog

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	"github.com/f3rn4ndo09/veta/internal/catalog/dbq"
)

var skuRe = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{2,39}$`)

// ValidSKU reports whether s is an acceptable SKU: 3 to 40 upper-case
// letters, digits or hyphens, not starting with a hyphen.
func ValidSKU(s string) bool { return skuRe.MatchString(s) }

// FormatSKU builds an automatic SKU: SX-<CAT>-<NNNN>-<VV>.
func FormatSKU(cat string, productSeq, variantPos int) string {
	return fmt.Sprintf("SX-%s-%04d-%02d", cat, productSeq, variantPos)
}

// NextSKU locks the category and returns the next product sequence in it.
// The lock is held until tx ends, which serializes concurrent creations.
// Numbers are never reused, even after a product moves to another category.
func NextSKU(ctx context.Context, tx pgx.Tx, categoryCode string) (int, error) {
	q := dbq.New(tx)
	c, err := q.LockCategoryByCode(ctx, categoryCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("catalog: lock category: %w", err)
	}
	return nextSeq(ctx, q, c)
}

func nextSeq(ctx context.Context, q *dbq.Queries, c dbq.Category) (int, error) {
	n, err := q.NextSkuSeq(ctx, c.ID)
	if err != nil {
		return 0, fmt.Errorf("catalog: next sku seq: %w", err)
	}
	return int(n), nil
}

// Slugify turns a name into a URL slug: lower case, accents removed, words
// joined by single hyphens.
func Slugify(name string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range norm.NFD.String(strings.ToLower(name)) {
		switch {
		case unicode.Is(unicode.Mn, r):
			// Combining mark left by NFD (the accent of á, the tilde of ñ).
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			if hyphen && b.Len() > 0 {
				b.WriteByte('-')
			}
			hyphen = false
			b.WriteRune(r)
		default:
			hyphen = true
		}
	}
	return b.String()
}
