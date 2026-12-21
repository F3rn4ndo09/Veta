package settings

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// PermEditar is the permission to change the general configuration.
const PermEditar = "sistema.configuracion.editar"

// Handler serves /api/v1/settings.
type Handler struct{ svc *Service }

// NewHandler returns the settings HTTP handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Register mounts the routes. Reading needs only a session: no key holds
// secrets.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/settings", guard("")(http.HandlerFunc(h.list)))
	mux.Handle("PUT /api/v1/settings/{key}", guard(PermEditar)(http.HandlerFunc(h.put)))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	all, err := h.svc.All(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "settings list", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, all)
}

func (h *Handler) put(w http.ResponseWriter, r *http.Request) {
	var raw json.RawMessage
	if !httpx.DecodeJSON(w, r, &raw, 16<<10) {
		return
	}
	key := r.PathValue("key")
	err := h.svc.Put(r.Context(), key, raw)
	var ve *ValidationError
	switch {
	case errors.Is(err, ErrUnknownKey):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Configuración desconocida")
	case errors.As(err, &ve):
		httpx.WriteError(w, http.StatusBadRequest, ve.Field, ve.Message)
	case err != nil:
		slog.ErrorContext(r.Context(), "settings put", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
	default:
		v, _ := h.svc.Get(r.Context(), key)
		httpx.WriteJSON(w, http.StatusOK, v)
	}
}
