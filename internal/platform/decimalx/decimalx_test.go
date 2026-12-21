package decimalx_test

import (
	"errors"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/platform/decimalx"
)

func TestParseQuantity(t *testing.T) {
	for in, want := range map[string]string{"2": "2", "2.5": "2.5", "0.125": "0.125"} {
		got, err := decimalx.ParseQuantity(in)
		if err != nil || !got.Equal(decimal.RequireFromString(want)) {
			t.Errorf("%q: got %v %v", in, got, err)
		}
	}
	for _, in := range []string{"0", "-3", "1,5", "1.234,50", "1e3", "0.0001", "", " 2", "2.0000", "0.000"} {
		if _, err := decimalx.ParseQuantity(in); !errors.Is(err, decimalx.ErrFormat) {
			t.Errorf("%q accepted (err %v)", in, err)
		}
	}
}

func TestParseMoney(t *testing.T) {
	if d, err := decimalx.ParseMoney("3190000.00"); err != nil || !d.Equal(decimal.NewFromInt(3190000)) {
		t.Fatalf("got %v %v", d, err)
	}
	if _, err := decimalx.ParseMoney("0"); err != nil {
		t.Fatalf("zero money rejected: %v", err)
	}
	for _, in := range []string{"3.190.000", "10.999", "-1", "", "1e5"} {
		if _, err := decimalx.ParseMoney(in); !errors.Is(err, decimalx.ErrFormat) {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestParseUnitCost(t *testing.T) {
	if _, err := decimalx.ParseUnitCost("110.1234"); err != nil {
		t.Fatal(err)
	}
	if _, err := decimalx.ParseUnitCost("1.12345"); !errors.Is(err, decimalx.ErrFormat) {
		t.Fatal("5 decimals accepted")
	}
}

func TestNumericRoundTrip(t *testing.T) {
	in := decimal.RequireFromString("1234567890123456.78")
	out, err := decimalx.FromNumeric(decimalx.ToNumeric(in))
	if err != nil || !out.Equal(in) {
		t.Fatalf("got %v %v", out, err)
	}
	if _, err := decimalx.FromNumeric(decimalx.ToNumeric(decimal.Decimal{})); err != nil {
		t.Fatal(err)
	}
}
