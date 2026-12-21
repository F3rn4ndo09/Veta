package db_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

func count(t *testing.T, c db.Conn, ctx context.Context) int {
	t.Helper()
	var n int
	if err := c.QueryRow(ctx, `SELECT count(*) FROM t`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// An InTx inside a context that carries a transaction joins it as a
// savepoint: its failure undoes only its own work, and nothing is visible
// outside until the outer transaction commits.
func TestInTx_JoinsAmbientTx(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `CREATE TABLE t (n int)`); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		inner := db.WithTx(ctx, tx)
		if err := db.InTx(inner, pool, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO t VALUES (1)`)
			return err
		}); err != nil {
			return err
		}
		if err := db.InTx(inner, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `INSERT INTO t VALUES (2)`); err != nil {
				return err
			}
			return boom
		}); !errors.Is(err, boom) {
			t.Fatalf("inner error = %v", err)
		}
		if n := count(t, db.ConnFrom(inner, pool), ctx); n != 1 {
			t.Fatalf("inside: %d rows, want 1", n)
		}
		if n := count(t, pool, ctx); n != 0 {
			t.Fatalf("outside before commit: %d rows, want 0", n)
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if n := count(t, pool, ctx); n != 0 {
		t.Fatalf("after outer rollback: %d rows, want 0", n)
	}
}
