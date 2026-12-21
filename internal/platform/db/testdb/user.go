package testdb

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// User inserts an active user with an unusable password hash and the given
// global roles, and returns its id. It is much faster than users.Create.
func User(t *testing.T, pool *pgxpool.Pool, email string, roleKeys ...string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var id uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (email, full_name, password_hash) VALUES ($1, $2, 'x') RETURNING id`, email, email,
	).Scan(&id); err != nil {
		t.Fatalf("insert user %s: %v", email, err)
	}
	for _, k := range roleKeys {
		if _, err := pool.Exec(ctx,
			`INSERT INTO user_roles (user_id, role_id) SELECT $1, id FROM roles WHERE key = $2`, id, k,
		); err != nil {
			t.Fatalf("assign role %s: %v", k, err)
		}
	}
	return id
}

// Role creates a non-system role holding perms and returns its key.
func Role(t *testing.T, pool *pgxpool.Pool, key string, perms ...string) string {
	t.Helper()
	ctx := context.Background()
	var id uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO roles (key, name) VALUES ($1, $1) RETURNING id`, key).Scan(&id); err != nil {
		t.Fatalf("insert role %s: %v", key, err)
	}
	for _, p := range perms {
		if _, err := pool.Exec(ctx, `INSERT INTO role_permissions (role_id, permission) VALUES ($1, $2)`, id, p); err != nil {
			t.Fatalf("grant %s: %v", p, err)
		}
	}
	return key
}
