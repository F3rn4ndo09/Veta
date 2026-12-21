package shopify

import (
	"html"
	"regexp"
	"strings"
)

// categoryOrder maps Shopify collection handles to category codes. A product
// in several collections takes the first one of this list (decision D2).
var categoryOrder = []struct{ handle, code string }{
	{"sofacamas", "SFC"},
	{"sofas", "SOF"},
	{"poltronas", "POL"},
	{"ottoman", "OTT"},
	{"mesas-de-comedor", "MCO"},
	{"mesas-de-centro", "MCE"},
	{"mesas-auxiliares", "MAU"},
	{"consolas", "CON"},
	{"nocheros", "NOC"},
	{"camas", "CAM"},
	{"sillas-de-barra", "SBA"},
	{"sillas", "SIL"},
}

// FallbackCategory receives products in no mapped collection.
const FallbackCategory = "GEN"

// collectionTags maps the Shopify collections kept as collection tags.
var collectionTags = map[string]string{"coleccion-wanderlust": "wanderlust"}

// CategoryFor returns the category code for a product's collections.
func CategoryFor(handles []string) (string, bool) {
	for _, c := range categoryOrder {
		for _, h := range handles {
			if h == c.handle {
				return c.code, true
			}
		}
	}
	return "", false
}

// CollectionTags returns the collection tags of a product, in a stable order.
func CollectionTags(handles []string) []string {
	var out []string
	for _, h := range handles {
		if t, ok := collectionTags[h]; ok && !contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

const spacePrefix = "Espacio:"

// Spaces returns the spaces of "Espacio: X" tags, without the prefix.
func Spaces(tags []string) []string {
	var out []string
	for _, t := range tags {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(t), spacePrefix); ok {
			if s := strings.TrimSpace(rest); s != "" && !contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// OptionName normalizes an option name (decision D3): every spelling of the
// size option becomes "Medidas"; other names are only trimmed.
func OptionName(name string) string {
	n := strings.TrimSpace(name)
	switch strings.ToLower(n) {
	case "size", "sze", "medida", "medidas":
		return "Medidas"
	}
	return n
}

// isDefaultTitle reports a product with Shopify's single placeholder option.
func isDefaultTitle(opts []Option) bool {
	return len(opts) == 1 && strings.EqualFold(strings.TrimSpace(opts[0].Name), "Title")
}

// Attributes returns a variant's attributes from the product's options; a
// product with only "Title"/"Default Title" has none.
func Attributes(opts []Option, v Variant) map[string]string {
	out := map[string]string{}
	if isDefaultTitle(opts) {
		return out
	}
	vals := []*string{v.Option1, v.Option2, v.Option3}
	for i, o := range opts {
		if i >= len(vals) || vals[i] == nil {
			continue
		}
		name, val := OptionName(o.Name), strings.TrimSpace(*vals[i])
		if name == "" || val == "" {
			continue
		}
		out[name] = val
	}
	return out
}

var (
	breakTag     = regexp.MustCompile(`(?i)<br\s*/?>`)
	paragraphEnd = regexp.MustCompile(`(?i)</(p|div|h[1-6]|li|ul|ol)\s*>`)
	anyTag       = regexp.MustCompile(`<[^>]*>`)
	spaces       = regexp.MustCompile(`[ \t\x{a0}]+`)
	manyBreaks   = regexp.MustCompile(`\n{3,}`)
)

// PlainText turns Shopify's body_html into plain text, keeping paragraph
// breaks as blank lines and <br> as line breaks.
func PlainText(body string) string {
	s := breakTag.ReplaceAllString(body, "\n")
	s = paragraphEnd.ReplaceAllString(s, "\n\n")
	s = anyTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(spaces.ReplaceAllString(l, " "))
	}
	s = strings.Join(lines, "\n")
	s = manyBreaks.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}
