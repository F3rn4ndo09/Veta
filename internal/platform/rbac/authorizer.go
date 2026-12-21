package rbac

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/auth"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
	"github.com/f3rn4ndo09/veta/internal/platform/rbac/dbq"
)

// Authorizer answers permission questions straight from the database on
// every call: removing a permission or deactivating a user takes effect on
// the next request.
type Authorizer struct{ pool *pgxpool.Pool }

// NewAuthorizer returns an Authorizer backed by pool.
func NewAuthorizer(pool *pgxpool.Pool) *Authorizer { return &Authorizer{pool: pool} }

// Can reports whether the active user holds p. With a nil sedeID any role
// assignment counts (global or for any sede); with a sede, only assignments
// that are global or for exactly that sede. Inactive or unknown users never
// pass. admin_sistema holds every catalog permission.
func (a *Authorizer) Can(ctx context.Context, userID uuid.UUID, p Permission, sedeID *uuid.UUID) (bool, error) {
	ok, err := dbq.New(a.pool).CanUser(ctx, dbq.CanUserParams{
		UserID: userID, SedeID: sedeID, InCatalog: Valid(string(p)), Permission: string(p),
	})
	if err != nil {
		return false, fmt.Errorf("rbac: can: %w", err)
	}
	return ok, nil
}

// Require returns middleware answering 403 forbidden unless the authenticated
// user holds p (nil sede scope). It must run after the auth middleware.
func (a *Authorizer) Require(p Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := auth.CurrentUser(r.Context())
			if !ok {
				httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", "No autenticado")
				return
			}
			allowed, err := a.Can(r.Context(), u.ID, p, nil)
			if err != nil {
				slog.ErrorContext(r.Context(), "rbac check failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
				httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
				return
			}
			if !allowed {
				httpx.WriteError(w, http.StatusForbidden, "forbidden", "No tiene permiso para esta acción")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequiresMFA reports whether any of the user's roles requires 2FA.
func (a *Authorizer) RequiresMFA(ctx context.Context, userID uuid.UUID) (bool, error) {
	ok, err := dbq.New(a.pool).UserRequiresMFA(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("rbac: requires mfa: %w", err)
	}
	return ok, nil
}

// Access implements auth.AccessProvider: the sorted permission keys, the
// sedes of scoped assignments and whether any assignment covers all sedes.
func (a *Authorizer) Access(ctx context.Context, userID uuid.UUID) (auth.Access, error) {
	q := dbq.New(a.pool)
	out := auth.Access{Permissions: []string{}, Sedes: []uuid.UUID{}}
	scopes, err := q.UserSedeScopes(ctx, userID)
	if err != nil {
		return out, fmt.Errorf("rbac: sede scopes: %w", err)
	}
	seen := map[uuid.UUID]bool{}
	for _, s := range scopes {
		switch {
		case s == nil:
			out.AllSedes = true
		case !seen[*s]:
			seen[*s] = true
			out.Sedes = append(out.Sedes, *s)
		}
	}
	sort.Slice(out.Sedes, func(i, j int) bool { return out.Sedes[i].String() < out.Sedes[j].String() })
	isAdmin, err := q.UserHasAdminRole(ctx, userID)
	if err != nil {
		return out, fmt.Errorf("rbac: admin check: %w", err)
	}
	if isAdmin {
		out.Permissions = allKeys()
		return out, nil
	}
	keys, err := q.UserPermissionKeys(ctx, userID)
	if err != nil {
		return out, fmt.Errorf("rbac: permission keys: %w", err)
	}
	if keys != nil {
		out.Permissions = keys
	}
	return out, nil
}

// Guard builds the per-route protection chain used for every non-auth route:
// authentication, then the MFA enrolment gate, then the permission check.
func (a *Authorizer) Guard(authn, gate func(http.Handler) http.Handler) func(perm string) func(http.Handler) http.Handler {
	return func(perm string) func(http.Handler) http.Handler {
		// An empty perm means authentication and the MFA gate only; the
		// handler then checks permissions itself (PATCH users).
		if perm == "" {
			return func(next http.Handler) http.Handler { return authn(gate(next)) }
		}
		req := a.Require(Permission(perm))
		return func(next http.Handler) http.Handler {
			return authn(gate(req(next)))
		}
	}
}
