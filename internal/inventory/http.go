package inventory

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// Permission keys used by the inventory routes (kept in sync with the rbac
// catalog by a test in cmd/veta).
const (
	PermVer       = "operacion.inventario.ver"
	PermAjustar   = "operacion.inventario.ajustar"
	PermAprobar   = "operacion.inventario.aprobar"
	PermTrasladar = "operacion.inventario.trasladar"
	PermCostos    = "operacion.catalogo.costos"
)

const maxUpload = 4 << 20

// HandlerDeps wires the inventory handler. Can answers whether the user of
// the request holds perm in a sede (nil: in any sede). Routes are guarded
// with "any sede"; every handler then checks the sede of each bodega it
// touches, so data of one sede never reaches users of another.
type HandlerDeps struct {
	Service *Service
	Can     func(r *http.Request, perm string, sedeID *uuid.UUID) (bool, error)
}

// Handler serves the /api/v1/inventory routes.
type Handler struct{ d HandlerDeps }

// NewHandler returns the inventory HTTP handler.
func NewHandler(d HandlerDeps) *Handler { return &Handler{d: d} }

// Register mounts the inventory routes.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	mux.Handle("POST /api/v1/inventory/initial-balances", guard(PermAjustar)(http.HandlerFunc(h.initialBalances)))
}

type reportBody struct {
	Error   *errDetail `json:"error,omitempty"`
	Applied int        `json:"applied"`
	Errors  []string   `json:"errors"`
}

type errDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (h *Handler) initialBalances(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+64<<10)
	f, _, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Adjunte el archivo CSV en el campo file")
		return
	}
	defer f.Close()
	rep, err := h.d.Service.ImportInitialBalances(r.Context(), f, func(sede uuid.UUID) (bool, error) {
		return h.d.Can(r, PermAjustar, &sede)
	})
	switch {
	case err == nil:
		httpx.WriteJSON(w, http.StatusOK, reportBody{Applied: rep.Applied, Errors: rep.Errors})
	case errors.Is(err, ErrForbidden):
		httpx.WriteJSON(w, http.StatusForbidden, reportBody{Error: &errDetail{"forbidden", "El archivo incluye bodegas de sedes en las que no puede ajustar inventario"}, Errors: rep.Errors})
	case errors.Is(err, ErrInvalidImport):
		httpx.WriteJSON(w, http.StatusUnprocessableEntity, reportBody{Error: &errDetail{"invalid_file", "El archivo tiene errores; no se aplicó ninguna línea"}, Errors: rep.Errors})
	default:
		h.fail(w, r, err)
	}
}

// fail writes the response for err (true) or reports success (false).
// Validation errors answer 422 with the offending field as the error code.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) bool {
	var ve *ValidationError
	switch {
	case err == nil:
		return false
	case errors.As(err, &ve):
		httpx.WriteError(w, http.StatusUnprocessableEntity, ve.Field, ve.Message)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "No encontrado")
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "No tiene permiso para esta bodega")
	case errors.Is(err, ErrInsufficientStock):
		httpx.WriteError(w, http.StatusConflict, "insufficient_stock", "Existencias insuficientes")
	case errors.Is(err, ErrNotStockable):
		httpx.WriteError(w, http.StatusConflict, "not_stockable", "El producto no lleva existencias (bajo pedido o servicio)")
	default:
		slog.ErrorContext(r.Context(), "inventory request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
	}
	return true
}
