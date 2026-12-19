package users

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/users/dbq"
)

// requireAdminForAdminTarget enforces: only an active administrator may act
// on a user who holds admin_sistema.
func requireAdminForAdminTarget(ctx context.Context, q *dbq.Queries, caller, target uuid.UUID) error {
	holds, err := q.HoldsAdminRole(ctx, target)
	if err != nil {
		return fmt.Errorf("users: admin check: %w", err)
	}
	if !holds {
		return nil
	}
	isAdmin, err := q.IsActiveAdmin(ctx, caller)
	if err != nil {
		return fmt.Errorf("users: caller check: %w", err)
	}
	if !isAdmin {
		return ErrInsufficientPrivilege
	}
	return nil
}

// authorizeRoleChange checks a role replacement made by caller, inside the
// writing transaction. Administrators may do anything (the last-admin guard
// still applies). Everyone else: no self-changes, never admin_sistema, and
// every role added, removed or re-scoped must have a permission set that is a
// subset of the caller's own effective permissions.
func authorizeRoleChange(ctx context.Context, q *dbq.Queries, caller, target uuid.UUID, before []dbq.ListUserAssignmentsRow, after []Assignment) error {
	isAdmin, err := q.IsActiveAdmin(ctx, caller)
	if err != nil {
		return fmt.Errorf("users: caller check: %w", err)
	}
	if isAdmin {
		return nil
	}
	if caller == target {
		return ErrInsufficientPrivilege
	}
	type key struct {
		role uuid.UUID
		sede uuid.UUID
		all  bool
	}
	mk := func(role uuid.UUID, sede *uuid.UUID) key {
		if sede == nil {
			return key{role: role, all: true}
		}
		return key{role: role, sede: *sede}
	}
	old, now := map[key]bool{}, map[key]bool{}
	changed := map[uuid.UUID]string{}
	for _, b := range before {
		old[mk(b.RoleID, b.SedeID)] = true
	}
	for _, a := range after {
		now[mk(a.RoleID, a.SedeID)] = true
	}
	for _, b := range before {
		if !now[mk(b.RoleID, b.SedeID)] {
			changed[b.RoleID] = b.RoleKey
		}
	}
	for _, a := range after {
		if !old[mk(a.RoleID, a.SedeID)] {
			changed[a.RoleID] = a.RoleKey
		}
	}
	if len(changed) == 0 {
		return nil
	}
	own, err := q.UserEffectivePermissions(ctx, caller)
	if err != nil {
		return fmt.Errorf("users: caller permissions: %w", err)
	}
	have := map[string]bool{}
	for _, p := range own {
		have[p] = true
	}
	for roleID, roleKey := range changed {
		if roleKey == AdminRoleKey {
			return ErrInsufficientPrivilege
		}
		perms, err := q.ListRolePermissionKeys(ctx, roleID)
		if err != nil {
			return fmt.Errorf("users: role permissions: %w", err)
		}
		for _, p := range perms {
			if !have[p] {
				return ErrInsufficientPrivilege
			}
		}
	}
	return nil
}
