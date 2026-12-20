package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

func TestImportShopify_CLI(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	dir := "../../internal/importer/shopify/testdata"
	var out, errb bytes.Buffer
	if code := importShopify(ctx, pool, t.TempDir(), dir, true, &out, &errb); code != 0 {
		t.Fatalf("dry run exit %d: %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "creados: 3") || !strings.Contains(out.String(), "simulación") {
		t.Fatalf("dry run output: %s", out.String())
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM products`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("dry run left %d products (%v)", n, err)
	}
	out.Reset()
	if code := importShopify(ctx, pool, t.TempDir(), dir, false, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	var agent string
	if err := pool.QueryRow(ctx, `SELECT user_agent FROM audit_log WHERE action = 'product.create' LIMIT 1`).Scan(&agent); err != nil || agent != "cli" {
		t.Fatalf("audit actor %q (%v)", agent, err)
	}
	if code := importShopify(ctx, pool, t.TempDir(), "/nonexistent", false, &out, &errb); code != 1 {
		t.Fatalf("missing dir exit %d", code)
	}
}

func TestRun_ImportUsage(t *testing.T) {
	if code := run([]string{"import"}); code != 2 {
		t.Fatalf("import without source: %d", code)
	}
	if code := run([]string{"import", "shopify"}); code != 2 {
		t.Fatalf("import shopify without --dir: %d", code)
	}
}
