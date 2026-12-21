package telemetry

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// Permissions for the Gestión TIC pages.
const (
	PermErrores     = "sistema.errores.ver"
	PermRendimiento = "sistema.rendimiento.ver"
)

// Client error reports: at most 8 KiB each and 20 per minute per user.
const (
	maxClientBody  = 8 << 10
	clientPerMin   = 20
	clientWindow   = time.Minute
	maxClientUsers = 10000
)

// Handler serves /api/v1/telemetry.
type Handler struct {
	rec    *Recorder
	caller func(*http.Request) (uuid.UUID, bool)

	mu     sync.Mutex
	window time.Time
	counts map[uuid.UUID]int
}

// NewHandler returns the telemetry handler; caller returns the user.
func NewHandler(rec *Recorder, caller func(*http.Request) (uuid.UUID, bool)) *Handler {
	return &Handler{rec: rec, caller: caller, counts: map[uuid.UUID]int{}}
}

// Register mounts the routes.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	mux.Handle("POST /api/v1/telemetry/client-errors", guard("")(http.HandlerFunc(h.clientError)))
	mux.Handle("GET /api/v1/telemetry/errors", guard(PermErrores)(http.HandlerFunc(h.errors)))
	mux.Handle("POST /api/v1/telemetry/errors/{fp}/resolve", guard(PermErrores)(http.HandlerFunc(h.resolve)))
	mux.Handle("GET /api/v1/telemetry/performance", guard(PermRendimiento)(http.HandlerFunc(h.performance)))
}

func internal(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "telemetry request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
	httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
}

// allow applies the per-user limit with a fixed one-minute window.
func (h *Handler) allow(u uuid.UUID, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if now.Sub(h.window) >= clientWindow || len(h.counts) > maxClientUsers {
		h.window, h.counts = now, map[uuid.UUID]int{}
	}
	h.counts[u]++
	return h.counts[u] <= clientPerMin
}

func (h *Handler) clientError(w http.ResponseWriter, r *http.Request) {
	u, ok := h.caller(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "Inicie sesión")
		return
	}
	var in struct {
		Message string `json:"message"`
		Stack   string `json:"stack"`
		Path    string `json:"path"`
	}
	if !httpx.DecodeJSON(w, r, &in, maxClientBody) {
		return
	}
	if strings.TrimSpace(in.Message) == "" {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "message", "El mensaje es obligatorio")
		return
	}
	if !h.allow(u, time.Now()) {
		httpx.WriteError(w, http.StatusTooManyRequests, "rate_limited", "Demasiados reportes")
		return
	}
	h.rec.ClientError(u, in.Message, in.Stack, in.Path)
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) errors(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	status := q.Get("status")
	if status == "" {
		status = "open"
	}
	if status != "open" && status != "resolved" {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "status", "Estado no válido")
		return
	}
	source := q.Get("source")
	switch source {
	case "", "server", "browser", "worker":
	default:
		httpx.WriteError(w, http.StatusUnprocessableEntity, "source", "Origen no válido")
		return
	}
	items, open, err := h.rec.Errors(r.Context(), status, source)
	if err != nil {
		internal(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "open": open, "dropped": h.rec.Dropped()})
}

func (h *Handler) resolve(w http.ResponseWriter, r *http.Request) {
	err := h.rec.Resolve(r.Context(), r.PathValue("fp"))
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Error no encontrado o ya resuelto")
	case err != nil:
		internal(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) performance(w http.ResponseWriter, r *http.Request) {
	period := r.URL.Query().Get("period")
	if period == "" {
		period = "1d"
	}
	if _, ok := Periods[period]; !ok {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "period", "Periodo no válido")
		return
	}
	rep, err := h.rec.Performance(r.Context(), period)
	if err != nil {
		internal(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rep)
}
