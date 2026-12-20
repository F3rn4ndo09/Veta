package catalog

import (
	"strings"
	"testing"
)

func TestFormatSKU(t *testing.T) {
	if got := FormatSKU("SOF", 7, 2); got != "SX-SOF-0007-02" {
		t.Fatalf("got %q", got)
	}
}

func TestValidSKU(t *testing.T) {
	for _, s := range []string{"SX-SOF-0007-02", "ABC"} {
		if !ValidSKU(s) {
			t.Errorf("%q rejected", s)
		}
	}
	for _, s := range []string{"sx-sof", "-ABC", strings.Repeat("A", 41), "AB", ""} {
		if ValidSKU(s) {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Sofá Cama Ñandú":         "sofa-cama-nandu",
		"  Mesa  de Centro -- 2 ": "mesa-de-centro-2",
		"Poltrona «Lía» & Co.":    "poltrona-lia-co",
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}
