package db

import (
	"context"
	"embed"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Migrate runs the embedded goose migrations. direction is "up", "down"
// (rolls back exactly one migration), "reset" (rolls back to version 0; not
// exposed by the CLI) or "status" (prints the state to stdout).
func Migrate(ctx context.Context, pool *pgxpool.Pool, direction string) error {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return err
	}
	return migrate(ctx, pool, sub, direction)
}

func migrate(ctx context.Context, pool *pgxpool.Pool, sub fs.FS, direction string) error {
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()

	// A session-level advisory lock serializes concurrent runs (two
	// `veta migrate up` racing on deploy): the loser waits, then finds
	// nothing pending. Retry every second for up to 5 minutes.
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300))
	if err != nil {
		return fmt.Errorf("goose locker: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, sub, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("goose provider: %w", err)
	}
	switch direction {
	case "up":
		_, err = provider.Up(ctx)
	case "down":
		_, err = provider.Down(ctx)
	case "reset":
		_, err = provider.DownTo(ctx, 0)
	case "status":
		var st []*goose.MigrationStatus
		if st, err = provider.Status(ctx); err == nil {
			for _, s := range st {
				fmt.Printf("%-8s %-40s %s\n", fmt.Sprint(s.Source.Version), s.Source.Path, s.State)
			}
		}
	default:
		return fmt.Errorf("unknown migration direction %q (want up|down|reset|status)", direction)
	}
	if err != nil {
		return fmt.Errorf("migrate %s: %w", direction, err)
	}
	return nil
}
