package rbac

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/auth"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

const maxBody = 64 << 10

// Handler serves the /api/v1/roles routes and the permission catalog.
type Handler struct{ svc *Service }

// NewHandler returns the roles HTTP handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Register mounts the role routes. guard builds the per-route protection
// chain for a permission key (see Authorizer.Guard).
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/roles", guard(string(RolesVer))(http.HandlerFunc(h.list)))
	mux.Handle("PUT /api/v1/roles/{id}/permissions", guard(string(RolesEditar))(http.HandlerFunc(h.setPermissions)))
	mux.Handle("GET /api/v1/permissions", guard(string(RolesVer))(http.HandlerFunc(h.catalog)))
}

type permissionDTO struct {
	Key    string `json:"key"`
	Module string `json:"module"`
	Label  string `json:"label"`
}

// catalog lists every permission of the catalog, in catalog order, so the
// role editor can offer them.
func (h *Handler) catalog(w http.ResponseWriter, _ *http.Request) {
	items := make([]permissionDTO, len(All))
	for i, d := range All {
		items[i] = permissionDTO(d)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	roles, err := h.svc.ListRoles(r.Context())
	if err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": roles})
}

func (h *Handler) setPermissions(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Rol no encontrado")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	var in struct {
		Permissions []string `json:"permissions"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() || in.Permissions == nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Solicitud inválida")
		return
	}
	u, ok := auth.CurrentUser(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", "No autenticado")
		return
	}
	role, err := h.svc.SetPermissions(r.Context(), u.ID, id, in.Permissions)
	switch {
	case errors.Is(err, ErrInsufficientPrivilege):
		httpx.WriteError(w, http.StatusForbidden, "insufficient_privilege", "No tiene privilegios suficientes para este cambio")
	case errors.Is(err, ErrUnknownPermission):
		httpx.WriteError(w, http.StatusBadRequest, "unknown_permission", "Permiso desconocido")
	case errors.Is(err, ErrProtectedRole):
		httpx.WriteError(w, http.StatusConflict, "role_protected", "Los permisos del administrador del sistema no se pueden editar")
	case errors.Is(err, ErrRoleNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Rol no encontrado")
	case err != nil:
		internal(w, r, err)
	default:
		writeJSON(w, http.StatusOK, role)
	}
}

func internal(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "roles request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
	httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
