package sedes

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// Permission keys used by the sede routes (kept in sync with the rbac
// catalog by a test in cmd/veta, which can import both).
const (
	PermVer    = "core.sedes.ver"
	PermCrear  = "core.sedes.crear"
	PermEditar = "core.sedes.editar"
)

const maxBody = 16 << 10

// Handler serves the /api/v1/sedes routes.
type Handler struct{ svc *Service }

// NewHandler returns the sedes HTTP handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Register mounts the sede routes. There is no DELETE: a sede is deactivated
// with PATCH {"active": false}.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/sedes", guard(PermVer)(http.HandlerFunc(h.list)))
	mux.Handle("POST /api/v1/sedes", guard(PermCrear)(http.HandlerFunc(h.create)))
	mux.Handle("GET /api/v1/sedes/{id}", guard(PermVer)(http.HandlerFunc(h.get)))
	mux.Handle("PATCH /api/v1/sedes/{id}", guard(PermEditar)(http.HandlerFunc(h.patch)))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	var include bool
	switch v := r.URL.Query().Get("include_inactive"); v {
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
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	s, err := h.svc.Get(r.Context(), id)
	if h.fail(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code          string `json:"code"`
		Name          string `json:"name"`
		MunicipioDane string `json:"municipio_dane"`
		Address       string `json:"address"`
		Phone         string `json:"phone"`
	}
	if !decode(w, r, &in) {
		return
	}
	s, err := h.svc.Create(r.Context(), CreateInput{
		Code: in.Code, Name: in.Name, MunicipioDane: in.MunicipioDane, Address: in.Address, Phone: in.Phone,
	})
	if h.fail(w, r, err) {
		return
	}
	writeJSON(w, http.StatusCreated, s)
}

func (h *Handler) patch(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name          *string `json:"name"`
		MunicipioDane *string `json:"municipio_dane"`
		Address       *string `json:"address"`
		Phone         *string `json:"phone"`
		Active        *bool   `json:"active"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Name == nil && in.MunicipioDane == nil && in.Address == nil && in.Phone == nil && in.Active == nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Solicitud inválida")
		return
	}
	s, err := h.svc.Update(r.Context(), id, UpdateInput{
		Name: in.Name, MunicipioDane: in.MunicipioDane, Address: in.Address, Phone: in.Phone, Active: in.Active,
	})
	if h.fail(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, s)
}

// fail writes the response for err (true) or reports success (false).
// Validation errors use the offending field name as the error code.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) bool {
	var ve *ValidationError
	switch {
	case err == nil:
		return false
	case errors.As(err, &ve):
		httpx.WriteError(w, http.StatusBadRequest, ve.Field, ve.Message)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Sede no encontrada")
	case errors.Is(err, ErrCodeTaken):
		httpx.WriteError(w, http.StatusConflict, "conflict", "Ya existe una sede con ese código")
	default:
		slog.ErrorContext(r.Context(), "sedes request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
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
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Sede no encontrada")
		return uuid.Nil, false
	}
	return id, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
