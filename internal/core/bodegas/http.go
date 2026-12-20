package bodegas

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// Permission keys used by the bodega routes (kept in sync with the rbac
// catalog by a test in cmd/veta).
const (
	PermVer    = "core.bodegas.ver"
	PermEditar = "core.bodegas.editar"
)

const maxBody = 16 << 10

// Handler serves the /api/v1/bodegas routes.
type Handler struct{ svc *Service }

// NewHandler returns the bodegas HTTP handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Register mounts the bodega routes. There is no DELETE: a bodega is
// deactivated with PATCH {"active": false}.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/bodegas", guard(PermVer)(http.HandlerFunc(h.list)))
	mux.Handle("POST /api/v1/bodegas", guard(PermEditar)(http.HandlerFunc(h.create)))
	mux.Handle("GET /api/v1/bodegas/{id}", guard(PermVer)(http.HandlerFunc(h.get)))
	mux.Handle("PATCH /api/v1/bodegas/{id}", guard(PermEditar)(http.HandlerFunc(h.patch)))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	var include bool
	switch r.URL.Query().Get("include_inactive") {
	case "", "false":
	case "true":
		include = true
	default:
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "include_inactive inválido")
		return
	}
	items, err := h.svc.List(r.Context(), include)
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	b, err := h.svc.Get(r.Context(), id)
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, b)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code   string    `json:"code"`
		Name   string    `json:"name"`
		SedeID uuid.UUID `json:"sede_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	b, err := h.svc.Create(r.Context(), CreateInput{Code: in.Code, Name: in.Name, SedeID: in.SedeID})
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, b)
}

func (h *Handler) patch(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name   *string `json:"name"`
		Active *bool   `json:"active"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Name == nil && in.Active == nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Solicitud inválida")
		return
	}
	b, err := h.svc.Update(r.Context(), id, UpdateInput{Name: in.Name, Active: in.Active})
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, b)
}

// fail writes the response for err (true) or reports success (false).
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) bool {
	var ve *ValidationError
	switch {
	case err == nil:
		return false
	case errors.As(err, &ve):
		httpx.WriteError(w, http.StatusBadRequest, ve.Field, ve.Message)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Bodega no encontrada")
	case errors.Is(err, ErrCodeTaken):
		httpx.WriteError(w, http.StatusConflict, "conflict", "Ya existe una bodega con ese código")
	case errors.Is(err, ErrHasStock):
		httpx.WriteError(w, http.StatusConflict, "has_stock", "La bodega tiene existencias: trasládelas o ajústelas antes de desactivarla")
	default:
		slog.ErrorContext(r.Context(), "bodegas request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
	}
	return true
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil || dec.More() {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Solicitud inválida")
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Bodega no encontrada")
		return uuid.Nil, false
	}
	return id, true
}
