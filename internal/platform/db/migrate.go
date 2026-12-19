package db

import (
	"context"
	"embed"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Migrate runs the embedded goose migrations. direction is "up", "down"
// (all the way to version 0) or "status" (prints the state to stdout).
func Migrate(ctx context.Context, pool *pgxpool.Pool, direction string) error {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return err
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()

	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, sub)
	if err != nil {
		return fmt.Errorf("goose provider: %w", err)
	}
	switch direction {
	case "up":
		_, err = provider.Up(ctx)
	case "down":
		_, err = provider.DownTo(ctx, 0)
	case "status":
		var st []*goose.MigrationStatus
		if st, err = provider.Status(ctx); err == nil {
			for _, s := range st {
				fmt.Printf("%-8s %-40s %s\n", fmt.Sprint(s.Source.Version), s.Source.Path, s.State)
			}
		}
	default:
		return fmt.Errorf("unknown migration direction %q (want up|down|status)", direction)
	}
	if err != nil {
		return fmt.Errorf("migrate %s: %w", direction, err)
	}
	return nil
}
