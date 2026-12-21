package modules

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// PermEditar is the permission to switch modules.
const PermEditar = "sistema.modulos.editar"

// Handler serves /api/v1/modules.
type Handler struct{ svc *Service }

// NewHandler returns the modules HTTP handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Register mounts the routes; listing only needs a session (the menu uses it).
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/modules", guard("")(http.HandlerFunc(h.list)))
	mux.Handle("PUT /api/v1/modules/{key}", guard(PermEditar)(http.HandlerFunc(h.put)))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.List(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "modules list", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) put(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !httpx.DecodeJSON(w, r, &in, 1<<10) {
		return
	}
	if in.Enabled == nil {
		httpx.WriteError(w, http.StatusBadRequest, "enabled", "Falta enabled")
		return
	}
	err := h.svc.Set(r.Context(), r.PathValue("key"), *in.Enabled)
	switch {
	case errors.Is(err, ErrLocked):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Módulo no encontrado o no se puede desactivar")
	case err != nil:
		slog.ErrorContext(r.Context(), "modules set", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
	default:
		items, _ := h.svc.List(r.Context())
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}
