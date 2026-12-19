package users

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/users/dbq"
)

type scopeKey struct {
	perm   string
	sede   uuid.UUID
	global bool
}

func mkScope(perm string, sede *uuid.UUID) scopeKey {
	if sede == nil {
		return scopeKey{perm: perm, global: true}
	}
	return scopeKey{perm: perm, sede: *sede}
}

// holder is a set of (permission, scope) pairs.
type holder map[scopeKey]bool

// covers: a global need requires a global grant; a need for sede X is met by
// a global grant or one for X.
func (h holder) covers(perm string, sede *uuid.UUID) bool {
	if h[scopeKey{perm: perm, global: true}] {
		return true
	}
	return sede != nil && h[mkScope(perm, sede)]
}

func callerHolder(ctx context.Context, q *dbq.Queries, caller uuid.UUID) (holder, error) {
	rows, err := q.CallerPermissionScopes(ctx, caller)
	if err != nil {
		return nil, fmt.Errorf("users: caller permissions: %w", err)
	}
	h := holder{}
	for _, r := range rows {
		h[mkScope(r.Permission, r.SedeID)] = true
	}
	return h, nil
}

// requireAdminForAdminTarget enforces, for a non-admin caller acting on
// target (rename, deactivate, reset 2FA, change roles): the target must not
// hold admin_sistema and every (permission, scope) the target holds must be
// covered by the caller's own grants. Administrators may act on anyone.
func requireAdminForAdminTarget(ctx context.Context, q *dbq.Queries, caller, target uuid.UUID) error {
	isAdmin, err := q.IsActiveAdmin(ctx, caller)
	if err != nil {
		return fmt.Errorf("users: caller check: %w", err)
	}
	if isAdmin {
		return nil
	}
	holds, err := q.HoldsAdminRole(ctx, target)
	if err != nil {
		return fmt.Errorf("users: admin check: %w", err)
	}
	if holds {
		return ErrInsufficientPrivilege
	}
	have, err := callerHolder(ctx, q, caller)
	if err != nil {
		return err
	}
	rows, err := q.TargetPermissionScopes(ctx, target)
	if err != nil {
		return fmt.Errorf("users: target permissions: %w", err)
	}
	for _, r := range rows {
		if !have.covers(r.Permission, r.SedeID) {
			return ErrInsufficientPrivilege
		}
	}
	return nil
}

// authorizeRoleChange checks a role replacement made by caller, inside the
// writing transaction. Administrators may do anything (the last-admin guard
// still applies). Everyone else: no self-changes, never admin_sistema, the
// target's own permissions must be covered by the caller, and every role
// assignment added, removed or re-scoped (old and new scope each count) needs
// each permission of its role covered by the caller at that scope: a global
// assignment needs a global grant, one for sede X a global grant or one for X.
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
	if err := requireAdminForAdminTarget(ctx, q, caller, target); err != nil {
		return err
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
	type change struct {
		roleID  uuid.UUID
		roleKey string
		sede    *uuid.UUID
	}
	old, now := map[key]bool{}, map[key]bool{}
	var changed []change
	for _, b := range before {
		old[mk(b.RoleID, b.SedeID)] = true
	}
	for _, a := range after {
		now[mk(a.RoleID, a.SedeID)] = true
	}
	for _, b := range before {
		if !now[mk(b.RoleID, b.SedeID)] {
			changed = append(changed, change{b.RoleID, b.RoleKey, b.SedeID})
		}
	}
	for _, a := range after {
		if !old[mk(a.RoleID, a.SedeID)] {
			changed = append(changed, change{a.RoleID, a.RoleKey, a.SedeID})
		}
	}
	if len(changed) == 0 {
		return nil
	}
	have, err := callerHolder(ctx, q, caller)
	if err != nil {
		return err
	}
	// Every added, removed or re-scoped assignment (old and new scope are
	// separate changes) needs each of its role's permissions covered at that scope.
	for _, c := range changed {
		if c.roleKey == AdminRoleKey {
			return ErrInsufficientPrivilege
		}
		perms, err := q.ListRolePermissionKeys(ctx, c.roleID)
		if err != nil {
			return fmt.Errorf("users: role permissions: %w", err)
		}
		for _, p := range perms {
			if !have.covers(p, c.sede) {
				return ErrInsufficientPrivilege
			}
		}
	}
	return nil
}
