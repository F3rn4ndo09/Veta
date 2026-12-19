package db

import (
	"context"
	"os"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMigrate_DownIsOneStep(t *testing.T) {
	url := os.Getenv("VETA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VETA_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	// Scratch schema-free check: use a dedicated database via the admin pool.
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := "veta_test_onestep"
	_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") //nolint:errcheck

	cfg := admin.Config().ConnConfig.Copy()
	cfg.Database = name
	pc, _ := pgxpool.ParseConfig(url)
	pc.ConnConfig = cfg
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	fsys := fstest.MapFS{
		"00001_a.sql": {Data: []byte("-- +goose Up\nCREATE TABLE a (n int);\n-- +goose Down\nDROP TABLE a;\n")},
		"00002_b.sql": {Data: []byte("-- +goose Up\nCREATE TABLE b (n int);\n-- +goose Down\nDROP TABLE b;\n")},
	}
	exists := func(tbl string) bool {
		var ok bool
		if err := pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", tbl).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if err := migrate(ctx, pool, fsys, "up"); err != nil || !exists("a") || !exists("b") {
		t.Fatalf("up: %v", err)
	}
	if err := migrate(ctx, pool, fsys, "down"); err != nil {
		t.Fatal(err)
	}
	if !exists("a") || exists("b") {
		t.Fatal("down must roll back exactly one migration")
	}
	if err := migrate(ctx, pool, fsys, "reset"); err != nil || exists("a") {
		t.Fatalf("reset: %v", err)
	}
	if err := migrate(ctx, pool, fsys, "sideways"); err == nil {
		t.Fatal("expected error for unknown direction")
	}
}
