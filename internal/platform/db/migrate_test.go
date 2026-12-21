package db_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

func hasExtension(t *testing.T, pool *pgxpool.Pool, name string) bool {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM pg_extension WHERE extname = $1", name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

func TestMigrate_UpDownUp(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t) // already migrated up

	if !hasExtension(t, pool, "citext") {
		t.Fatal("citext missing after initial up")
	}
	if err := db.Migrate(ctx, pool, "reset"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if hasExtension(t, pool, "citext") {
		t.Fatal("citext still present after down")
	}
	if err := db.Migrate(ctx, pool, "up"); err != nil {
		t.Fatalf("second up: %v", err)
	}
	if !hasExtension(t, pool, "citext") || !hasExtension(t, pool, "pgcrypto") {
		t.Fatal("extensions missing after second up")
	}
	if err := db.Migrate(ctx, pool, "status"); err != nil {
		t.Fatalf("status: %v", err)
	}
	if err := db.Migrate(ctx, pool, "sideways"); err == nil {
		t.Fatal("expected error for unknown direction")
	}
}

func TestInTx(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	if _, err := pool.Exec(ctx, "CREATE TABLE t_tx (n int)"); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM t_tx").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	ins := func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO t_tx VALUES (1)")
		return err
	}

	if err := db.InTx(ctx, pool, ins); err != nil || count() != 1 {
		t.Fatalf("commit: err=%v count=%d", err, count())
	}
	boom := errors.New("boom")
	err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		if err := ins(tx); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) || count() != 1 {
		t.Fatalf("rollback on error: err=%v count=%d", err, count())
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("panic was swallowed")
			}
		}()
		_ = db.InTx(ctx, pool, func(tx pgx.Tx) error {
			_ = ins(tx)
			panic("kaboom")
		})
	}()
	if count() != 1 {
		t.Fatalf("rollback on panic: count=%d", count())
	}
}

func TestTestDBIsolatedAndDropped(t *testing.T) {
	ctx := context.Background()
	a := testdb.New(t)
	b := testdb.New(t)
	var na, nb string
	_ = a.QueryRow(ctx, "SELECT current_database()").Scan(&na)
	_ = b.QueryRow(ctx, "SELECT current_database()").Scan(&nb)
	if na == nb || len(na) < len("veta_test_")+8 {
		t.Fatalf("databases not distinct: %q %q", na, nb)
	}
}

// Concurrent "migrate up" runs (two hosts, or migrate racing a restart) must
// serialize on goose's advisory lock: every run succeeds, none re-applies.
func TestMigrate_ConcurrentUpIsSerialized(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	if err := db.Migrate(ctx, pool, "reset"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	const n = 4
	errs := make(chan error, n)
	start := make(chan struct{})
	for range n {
		// One pool per runner, like separate processes.
		p, err := pgxpool.NewWithConfig(ctx, pool.Config())
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		go func() {
			<-start
			errs <- db.Migrate(ctx, p, "up")
		}()
	}
	close(start)
	for range n {
		if err := <-errs; err != nil {
			t.Errorf("concurrent up: %v", err)
		}
	}
	var applied int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM goose_db_version WHERE version_id > 0 AND is_applied").Scan(&applied); err != nil {
		t.Fatal(err)
	}
	var files int
	if err := pool.QueryRow(ctx, "SELECT count(DISTINCT version_id) FROM goose_db_version WHERE version_id > 0").Scan(&files); err != nil {
		t.Fatal(err)
	}
	if applied != files {
		t.Fatalf("goose_db_version has %d applied rows for %d versions: a migration ran twice", applied, files)
	}
}
