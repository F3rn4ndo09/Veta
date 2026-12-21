// Package account serves "Mi cuenta": the signed-in user's profile, second
// factor, open sessions and the download of their personal data
// (Ley 1581 de 2012, hábeas data). Every route acts on the caller only.
package account

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Role is one role assignment of the user.
type Role struct {
	Key  string  `json:"key"`
	Name string  `json:"name"`
	Sede *string `json:"sede"`
}

func roles(ctx context.Context, pool *pgxpool.Pool, user uuid.UUID) ([]Role, error) {
	rows, err := pool.Query(ctx, `
		SELECT r.key, r.name, s.name FROM user_roles ur
		JOIN roles r ON r.id = ur.role_id
		LEFT JOIN sedes s ON s.id = ur.sede_id
		WHERE ur.user_id = $1 ORDER BY r.name, s.name NULLS FIRST`, user)
	if err != nil {
		return nil, fmt.Errorf("account: roles: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Role, error) {
		var v Role
		return v, r.Scan(&v.Key, &v.Name, &v.Sede)
	})
}

// exportData gathers the user's own data. It never includes password or
// TOTP material, session tokens, internal notes nor other people's data
// from the audit log (only the user's own actions, without before/after).
func exportData(ctx context.Context, pool *pgxpool.Pool, user uuid.UUID) (map[string]any, error) {
	out := map[string]any{"generated_at": time.Now().UTC()}
	var profile struct {
		ID          uuid.UUID `json:"id"`
		Email       string    `json:"email"`
		FullName    string    `json:"full_name"`
		Phone       string    `json:"phone"`
		JobTitle    string    `json:"job_title"`
		Active      bool      `json:"active"`
		TOTPEnabled bool      `json:"totp_enabled"`
		CreatedAt   time.Time `json:"created_at"`
	}
	err := pool.QueryRow(ctx, `SELECT id, email, full_name, phone, job_title, active, totp_enabled, created_at FROM users WHERE id = $1`, user).
		Scan(&profile.ID, &profile.Email, &profile.FullName, &profile.Phone, &profile.JobTitle, &profile.Active, &profile.TOTPEnabled, &profile.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("account: export profile: %w", err)
	}
	out["profile"] = profile
	rs, err := roles(ctx, pool, user)
	if err != nil {
		return nil, err
	}
	out["roles"] = rs

	queries := []struct {
		key, sql string
	}{
		{"sessions", `SELECT created_at, last_seen_at, host(ip), user_agent FROM sessions WHERE user_id = $1 ORDER BY created_at DESC`},
		{"tickets", `SELECT code, title, description, status, priority, created_at, solution FROM helpdesk_tickets WHERE requester_id = $1 ORDER BY created_at DESC`},
		{"ticket_comments", `SELECT t.code, c.created_at, c.body FROM helpdesk_comments c JOIN helpdesk_tickets t ON t.id = c.ticket_id
			WHERE c.author_id = $1 AND NOT c.internal ORDER BY c.created_at DESC`},
		{"notifications", `SELECT created_at, title, body, read_at FROM notifications WHERE user_id = $1 ORDER BY created_at DESC LIMIT 1000`},
		{"activity", `SELECT at, action, entity, entity_id, host(ip) FROM audit_log
			WHERE user_id = $1 AND at > now() - interval '12 months' ORDER BY at DESC LIMIT 5000`},
	}
	for _, q := range queries {
		rows, err := pool.Query(ctx, q.sql, user)
		if err != nil {
			return nil, fmt.Errorf("account: export %s: %w", q.key, err)
		}
		list, err := pgx.CollectRows(rows, pgx.RowToMap)
		if err != nil {
			return nil, fmt.Errorf("account: export %s: %w", q.key, err)
		}
		if list == nil {
			list = []map[string]any{}
		}
		out[q.key] = list
	}
	return out, nil
}

var errCurrentSession = errors.New("account: cannot revoke the current session here")
