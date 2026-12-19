package users

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/users/dbq"
)

// Assignment is one role held by a user; a nil SedeID means all sedes.
type Assignment struct {
	RoleID  uuid.UUID  `json:"role_id"`
	RoleKey string     `json:"role_key"`
	SedeID  *uuid.UUID `json:"sede_id"`
}

// AssignmentInput references a role by key or by id (RoleKey wins when both
// are set) and an optional sede scope.
type AssignmentInput struct {
	RoleKey string
	RoleID  uuid.UUID
	SedeID  *uuid.UUID
}

// Roles returns the role assignments of a user.
func (s *Service) Roles(ctx context.Context, id uuid.UUID) ([]Assignment, error) {
	rows, err := dbq.New(s.pool).ListUserAssignments(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("users: list roles: %w", err)
	}
	out := make([]Assignment, len(rows))
	for i, r := range rows {
		out[i] = Assignment{RoleID: r.RoleID, RoleKey: r.RoleKey, SedeID: r.SedeID}
	}
	return out, nil
}

// RolesFor returns the assignments of several users, keyed by user id.
func (s *Service) RolesFor(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]Assignment, error) {
	out := make(map[uuid.UUID][]Assignment, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := dbq.New(s.pool).ListAssignmentsForUsers(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("users: list roles: %w", err)
	}
	for _, r := range rows {
		out[r.UserID] = append(out[r.UserID], Assignment{RoleID: r.RoleID, RoleKey: r.RoleKey, SedeID: r.SedeID})
	}
	return out, nil
}

// AdminRoleKey is the role that holds every permission.
const AdminRoleKey = "admin_sistema"

// SetRoles replaces the user's whole set of role assignments in one
// transaction (trusted: no privilege check). Leaving the last active
// administrator without admin_sistema fails with ErrLastAdmin.
func (s *Service) SetRoles(ctx context.Context, id uuid.UUID, in []AssignmentInput) error {
	return s.setRoles(ctx, nil, id, in)
}

// SetRolesBy is SetRoles on behalf of caller, enforcing the escalation rules:
// only administrators touch admin_sistema; other callers may not change their
// own roles and may only assign or remove roles whose permissions they hold.
// Violations fail with ErrInsufficientPrivilege.
func (s *Service) SetRolesBy(ctx context.Context, caller, id uuid.UUID, in []AssignmentInput) error {
	return s.setRoles(ctx, &caller, id, in)
}

func (s *Service) setRoles(ctx context.Context, caller *uuid.UUID, id uuid.UUID, in []AssignmentInput) error {
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if _, err := q.LockAdminCandidates(ctx, id); err != nil {
			return fmt.Errorf("users: lock admins: %w", err)
		}
		if _, err := q.GetUserForUpdate(ctx, id); err != nil {
			_, err = one(dbq.User{}, err)
			return err
		}
		wasAdmin, err := q.IsActiveAdmin(ctx, id)
		if err != nil {
			return fmt.Errorf("users: admin check: %w", err)
		}
		after, err := resolveRoles(ctx, q, in)
		if err != nil {
			return err
		}
		before, err := q.ListUserAssignments(ctx, id)
		if err != nil {
			return fmt.Errorf("users: list roles: %w", err)
		}
		if caller != nil {
			if err := authorizeRoleChange(ctx, q, *caller, id, before, after); err != nil {
				return err
			}
		}
		if err := applyRoles(ctx, tx, id, before, after); err != nil {
			return err
		}
		return guardLastAdmin(ctx, q, wasAdmin)
	})
}

// resolveRoles resolves references to roles, drops duplicates and rejects a
// sede scope on admin_sistema.
func resolveRoles(ctx context.Context, q *dbq.Queries, in []AssignmentInput) ([]Assignment, error) {
	type key struct {
		role uuid.UUID
		sede uuid.UUID
		all  bool
	}
	seen := map[key]bool{}
	var after []Assignment
	for _, a := range in {
		var role dbq.GetRoleByIDRow
		if a.RoleKey != "" {
			r, err := q.GetRoleByKey(ctx, a.RoleKey)
			if err != nil {
				return nil, roleErr(err)
			}
			role = dbq.GetRoleByIDRow(r)
		} else {
			r, err := q.GetRoleByID(ctx, a.RoleID)
			if err != nil {
				return nil, roleErr(err)
			}
			role = r
		}
		if role.Key == AdminRoleKey && a.SedeID != nil {
			return nil, invalid("el rol de administrador del sistema no admite alcance por sede")
		}
		if a.SedeID != nil {
			ok, err := q.SedeExists(ctx, *a.SedeID)
			if err != nil {
				return nil, fmt.Errorf("users: check sede: %w", err)
			}
			if !ok {
				return nil, invalid("la sede indicada no existe o está inactiva")
			}
		}
		k := key{role: role.ID, all: a.SedeID == nil}
		if a.SedeID != nil {
			k.sede = *a.SedeID
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		after = append(after, Assignment{RoleID: role.ID, RoleKey: role.Key, SedeID: a.SedeID})
	}
	return after, nil
}

// applyRoles swaps the assignments of userID inside tx and audits the
// change. The caller holds the user's row lock.
func applyRoles(ctx context.Context, tx pgx.Tx, userID uuid.UUID, before []dbq.ListUserAssignmentsRow, after []Assignment) error {
	q := dbq.New(tx)
	if err := q.DeleteUserRoles(ctx, userID); err != nil {
		return fmt.Errorf("users: delete roles: %w", err)
	}
	for _, a := range after {
		if err := q.InsertUserRole(ctx, dbq.InsertUserRoleParams{UserID: userID, RoleID: a.RoleID, SedeID: a.SedeID}); err != nil {
			return fmt.Errorf("users: insert role: %w", err)
		}
	}
	sort.Slice(after, func(i, j int) bool { return after[i].RoleKey < after[j].RoleKey })
	b := make([]Assignment, len(before))
	for i, r := range before {
		b[i] = Assignment{RoleID: r.RoleID, RoleKey: r.RoleKey, SedeID: r.SedeID}
	}
	return audit.Record(ctx, tx, audit.Entry{
		Action: "user.set_roles", Entity: "user", EntityID: userID.String(), Before: b, After: after,
	})
}

func roleErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnknownRole
	}
	return fmt.Errorf("users: resolve role: %w", err)
}

// guardLastAdmin fails with ErrLastAdmin when the user was an active admin
// before the change and no active admin remains. It runs after the locks of
// LockAdminCandidates were taken, so the count sees every committed change.
func guardLastAdmin(ctx context.Context, q *dbq.Queries, wasAdmin bool) error {
	if !wasAdmin {
		return nil
	}
	n, err := q.CountActiveAdmins(ctx)
	if err != nil {
		return fmt.Errorf("users: count admins: %w", err)
	}
	if n == 0 {
		return ErrLastAdmin
	}
	return nil
}
