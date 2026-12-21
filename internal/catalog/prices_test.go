package catalog_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/catalog"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func newVariant(t *testing.T) (*catalog.Service, catalog.Variant) {
	t.Helper()
	pool := testdb.New(t)
	svc := catalog.NewService(pool)
	p, err := svc.CreateProduct(context.Background(), sofa(t, pool, "Sofá Milano", catalog.VariantInput{}))
	if err != nil {
		t.Fatal(err)
	}
	return svc, p.Variants[0]
}

func wantPrice(t *testing.T, svc *catalog.Service, v catalog.Variant, on time.Time, want string) {
	t.Helper()
	got, ok, err := svc.CurrentPrice(context.Background(), v.ID, "PUBLICO", on)
	if err != nil || !ok || got.StringFixed(2) != want {
		t.Fatalf("price on %s = %s %v %v, want %s", on, got, ok, err, want)
	}
}

func TestCurrentPrice_History(t *testing.T) {
	svc, v := newVariant(t)
	ctx := context.Background()
	if _, ok, err := svc.CurrentPrice(ctx, v.ID, "PUBLICO", day(2026, 12, 15)); ok || err != nil {
		t.Fatalf("no price yet: %v %v", ok, err)
	}
	if err := svc.SetPrice(ctx, v.ID, "PUBLICO", decimal.RequireFromString("3190000.00"), day(2026, 12, 1)); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetPrice(ctx, v.ID, "PUBLICO", decimal.RequireFromString("3290000.00"), day(2027, 1, 1)); err != nil {
		t.Fatal(err)
	}
	wantPrice(t, svc, v, time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC), "3190000.00")
	wantPrice(t, svc, v, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC), "3290000.00")
	if _, ok, _ := svc.CurrentPrice(ctx, v.ID, "PUBLICO", day(2026, 11, 30)); ok {
		t.Fatal("price before the first valid_from")
	}
}

func TestSetPrice_SameDayReplaces(t *testing.T) {
	svc, v := newVariant(t)
	ctx := context.Background()
	if err := svc.SetPrice(ctx, v.ID, "PUBLICO", decimal.RequireFromString("100.00"), day(2026, 12, 1)); err != nil {
		t.Fatal(err)
	}
	err := svc.SetPrice(ctx, v.ID, "PUBLICO", decimal.RequireFromString("120.00"), time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC))
	if !errors.Is(err, catalog.ErrPriceExists) {
		t.Fatalf("err = %v", err)
	}
	wantPrice(t, svc, v, day(2026, 12, 2), "100.00")
}

func TestSetPrice_Validation(t *testing.T) {
	svc, v := newVariant(t)
	ctx := context.Background()
	var ve *catalog.ValidationError
	if err := svc.SetPrice(ctx, v.ID, "PUBLICO", decimal.RequireFromString("-1"), day(2026, 12, 1)); !errors.As(err, &ve) || ve.Field != "price" {
		t.Fatalf("negative: %v", err)
	}
	if err := svc.SetPrice(ctx, v.ID, "MAYORISTA", decimal.RequireFromString("1"), day(2026, 12, 1)); !errors.As(err, &ve) || ve.Field != "list" {
		t.Fatalf("unknown list: %v", err)
	}
}

func TestCurrentPrice_BogotaMidnight(t *testing.T) {
	svc, v := newVariant(t)
	ctx := context.Background()
	if err := svc.SetPrice(ctx, v.ID, "PUBLICO", decimal.RequireFromString("3190000.00"), day(2026, 12, 1)); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetPrice(ctx, v.ID, "PUBLICO", decimal.RequireFromString("3290000.00"), day(2027, 1, 1)); err != nil {
		t.Fatal(err)
	}
	wantPrice(t, svc, v, time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC), "3190000.00")
	wantPrice(t, svc, v, time.Date(2027, 1, 1, 5, 0, 0, 0, time.UTC), "3290000.00")
}

func mustDec(s string) decimal.Decimal { return decimal.RequireFromString(s) }
