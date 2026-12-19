package rbac

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/rbac/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

var (
	ErrRoleNotFound      = errors.New("rbac: role not found")
	ErrProtectedRole     = errors.New("rbac: role permissions cannot be edited")
	ErrUnknownPermission = errors.New("rbac: unknown permission")
	// ErrInsufficientPrivilege: the caller may not grant that permission set.
	ErrInsufficientPrivilege = users.ErrInsufficientPrivilege
)

// Role is a role with its explicit permission keys. admin_sistema reports
// the whole catalog.
type Role struct {
	ID          uuid.UUID `json:"id"`
	Key         string    `json:"key"`
	Name        string    `json:"name"`
	RequiresMFA bool      `json:"requires_mfa"`
	System      bool      `json:"system"`
	Permissions []string  `json:"permissions"`
}

// Service administers roles and their permissions.
type Service struct{ pool *pgxpool.Pool }

// NewService returns a Service backed by pool.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// ListRoles returns every role with its permissions.
func (s *Service) ListRoles(ctx context.Context) ([]Role, error) {
	q := dbq.New(s.pool)
	roles, err := q.ListRoles(ctx)
	if err != nil {
		return nil, fmt.Errorf("rbac: list roles: %w", err)
	}
	perms, err := q.ListAllRolePermissions(ctx)
	if err != nil {
		return nil, fmt.Errorf("rbac: list permissions: %w", err)
	}
	by := map[uuid.UUID][]string{}
	for _, p := range perms {
		by[p.RoleID] = append(by[p.RoleID], p.Permission)
	}
	out := make([]Role, len(roles))
	for i, r := range roles {
		out[i] = toRole(r, by[r.ID])
	}
	return out, nil
}

func toRole(r dbq.Role, perms []string) Role {
	if r.Key == AdminRoleKey {
		perms = allKeys()
	}
	if perms == nil {
		perms = []string{}
	}
	return Role{ID: r.ID, Key: r.Key, Name: r.Name, RequiresMFA: r.RequiresMfa, System: r.System, Permissions: perms}
}

// SetPermissions replaces the permissions of a role, audited in the same
// transaction. Unknown keys fail with ErrUnknownPermission and admin_sistema
// with ErrProtectedRole. A non-administrator caller may not edit a role they
// hold nor add a permission they do not hold themselves (removals are fine).
func (s *Service) SetPermissions(ctx context.Context, caller, roleID uuid.UUID, keys []string) (Role, error) {
	set := map[string]bool{}
	for _, k := range keys {
		if !Valid(k) {
			return Role{}, fmt.Errorf("%w: %q", ErrUnknownPermission, k)
		}
		set[k] = true
	}
	uniq := make([]string, 0, len(set))
	for k := range set {
		uniq = append(uniq, k)
	}
	sort.Strings(uniq)

	var out Role
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		role, err := q.GetRoleForUpdate(ctx, roleID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRoleNotFound
		}
		if err != nil {
			return fmt.Errorf("rbac: get role: %w", err)
		}
		if role.Key == AdminRoleKey {
			return ErrProtectedRole
		}
		before, err := q.ListRolePermissions(ctx, roleID)
		if err != nil {
			return fmt.Errorf("rbac: list permissions: %w", err)
		}
		if err := authorizePermissionChange(ctx, q, caller, roleID, before, uniq); err != nil {
			return err
		}
		if err := q.DeleteRolePermissions(ctx, roleID); err != nil {
			return fmt.Errorf("rbac: delete permissions: %w", err)
		}
		for _, k := range uniq {
			if err := q.InsertRolePermission(ctx, dbq.InsertRolePermissionParams{RoleID: roleID, Permission: k}); err != nil {
				return fmt.Errorf("rbac: insert permission: %w", err)
			}
		}
		out = toRole(role, uniq)
		return audit.Record(ctx, tx, audit.Entry{
			Action: "role.set_permissions", Entity: "role", EntityID: roleID.String(),
			Before: map[string]any{"key": role.Key, "permissions": before},
			After:  map[string]any{"key": role.Key, "permissions": uniq},
		})
	})
	return out, err
}

func authorizePermissionChange(ctx context.Context, q *dbq.Queries, caller, roleID uuid.UUID, before, after []string) error {
	isAdmin, err := q.UserHasAdminRole(ctx, caller)
	if err != nil {
		return fmt.Errorf("rbac: caller check: %w", err)
	}
	if isAdmin {
		return nil
	}
	holds, err := q.UserHoldsRole(ctx, dbq.UserHoldsRoleParams{UserID: caller, RoleID: roleID})
	if err != nil {
		return fmt.Errorf("rbac: caller roles: %w", err)
	}
	if holds {
		return ErrInsufficientPrivilege
	}
	// A role applies to whoever holds it at any scope, so a permission may only
	// be added when the caller holds it globally (R21).
	own, err := q.UserGlobalPermissionKeys(ctx, caller)
	if err != nil {
		return fmt.Errorf("rbac: caller permissions: %w", err)
	}
	have := map[string]bool{}
	for _, k := range own {
		have[k] = true
	}
	had := map[string]bool{}
	for _, k := range before {
		had[k] = true
	}
	for _, k := range after {
		if !had[k] && !have[k] {
			return ErrInsufficientPrivilege
		}
	}
	return nil
}
