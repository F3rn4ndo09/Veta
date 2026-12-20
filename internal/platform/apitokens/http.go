package apitokens

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// Permission keys used by the token administration routes (kept in sync with
// the rbac catalog by a test in cmd/veta).
const (
	PermVer    = "sistema.integraciones.ver"
	PermEditar = "sistema.integraciones.editar"
)

const maxBody = 4 << 10

// Handler serves the /api/v1/integrations/tokens routes.
type Handler struct{ svc *Service }

// NewHandler returns the token administration handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Register mounts the administration routes behind guard.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/integrations/tokens", guard(PermVer)(http.HandlerFunc(h.list)))
	mux.Handle("POST /api/v1/integrations/tokens", guard(PermEditar)(http.HandlerFunc(h.issue)))
	mux.Handle("POST /api/v1/integrations/tokens/{id}/revoke", guard(PermEditar)(http.HandlerFunc(h.revoke)))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.List(r.Context())
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) issue(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string   `json:"name"`
		Scopes []string `json:"scopes"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Solicitud inválida")
		return
	}
	plain, tok, err := h.svc.Issue(r.Context(), in.Name, in.Scopes)
	if h.fail(w, r, err) {
		return
	}
	// The only time the token's text leaves the server.
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"token": plain, "item": tok})
}

func (h *Handler) revoke(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Token no encontrado")
		return
	}
	if h.fail(w, r, h.svc.Revoke(r.Context(), id)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) bool {
	var ve *ValidationError
	switch {
	case err == nil:
		return false
	case errors.As(err, &ve):
		httpx.WriteError(w, http.StatusUnprocessableEntity, ve.Field, ve.Message)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Token no encontrado o ya revocado")
	default:
		slog.ErrorContext(r.Context(), "api tokens request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
	}
	return true
}
