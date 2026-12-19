package testdb

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SedeID returns the id of the seeded sede with the given code (BAQ, BOG).
func SedeID(t *testing.T, pool *pgxpool.Pool, code string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(context.Background(), `SELECT id FROM sedes WHERE code = $1`, code).Scan(&id); err != nil {
		t.Fatalf("sede %s: %v", code, err)
	}
	return id
}
