package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/catalog"
	"github.com/f3rn4ndo09/veta/internal/importer/shopify"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/files"
)

const importUsage = "usage: veta import shopify --dir <snapshot dir> [--dry-run]"

// defaultFilesDir mirrors config.Load's default for VETA_FILES_DIR.
const defaultFilesDir = "/var/lib/veta/files"

func runImport(args []string) int {
	if len(args) == 0 || args[0] != "shopify" {
		fmt.Fprintln(os.Stderr, importUsage)
		return 2
	}
	fs := flag.NewFlagSet("import shopify", flag.ContinueOnError)
	dir := fs.String("dir", "", "snapshot directory written by shopify-snapshot.sh")
	dry := fs.Bool("dry-run", false, "import inside a transaction that is rolled back")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if *dir == "" {
		fmt.Fprintln(os.Stderr, importUsage)
		return 2
	}
	url := os.Getenv("VETA_DATABASE_URL")
	if url == "" {
		fmt.Fprintln(os.Stderr, "config error: VETA_DATABASE_URL is required")
		return 1
	}
	filesDir := os.Getenv("VETA_FILES_DIR")
	if filesDir == "" {
		filesDir = defaultFilesDir
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "database error:", err)
		return 1
	}
	defer pool.Close()
	return importShopify(ctx, pool, filesDir, *dir, *dry, os.Stdout, os.Stderr)
}

// importShopify loads the snapshot in dir and imports it, audited with the
// CLI actor. It exits 1 when any product failed (the others stay imported:
// running it again resumes).
func importShopify(ctx context.Context, pool *pgxpool.Pool, filesDir, dir string, dry bool, stdout, stderr io.Writer) int {
	snap, err := shopify.Load(dir)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	ctx = audit.WithActor(ctx, cliActor)
	imp := shopify.NewImporter(pool, catalog.NewService(pool), files.NewStore(pool, filesDir))
	rep, err := imp.Run(ctx, snap, shopify.Options{DryRun: dry})
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	if dry {
		fmt.Fprintln(stdout, "simulación (--dry-run): no se guardó nada")
	}
	fmt.Fprintf(stdout, "productos en la instantánea: %d\n", len(snap.Products))
	fmt.Fprint(stdout, rep.String())
	if len(rep.Errors) > 0 {
		return 1
	}
	return 0
}
