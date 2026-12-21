package notify

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// Handler serves /api/v1/notifications for the signed-in user.
type Handler struct {
	svc    *Service
	caller func(*http.Request) (uuid.UUID, bool)
}

// NewHandler returns the notifications handler; caller returns the user.
func NewHandler(svc *Service, caller func(*http.Request) (uuid.UUID, bool)) *Handler {
	return &Handler{svc: svc, caller: caller}
}

// Register mounts the routes; they only need a session.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	g := guard("")
	mux.Handle("GET /api/v1/notifications", g(http.HandlerFunc(h.list)))
	mux.Handle("POST /api/v1/notifications/read-all", g(http.HandlerFunc(h.readAll)))
	mux.Handle("POST /api/v1/notifications/{id}/read", g(http.HandlerFunc(h.read)))
}

func (h *Handler) user(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	u, ok := h.caller(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "Inicie sesión")
	}
	return u, ok
}

func internal(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "notifications request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
	httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	u, ok := h.user(w, r)
	if !ok {
		return
	}
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil {
		limit = 20
	}
	items, unread, err := h.svc.List(r.Context(), u, r.URL.Query().Get("unread") == "true", limit)
	if err != nil {
		internal(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "unread": unread})
}

func (h *Handler) read(w http.ResponseWriter, r *http.Request) {
	u, ok := h.user(w, r)
	if !ok {
		return
	}
	id, ok := parseID(r.PathValue("id"))
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Aviso no encontrado")
		return
	}
	err := h.svc.MarkRead(r.Context(), u, id)
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Aviso no encontrado")
	case err != nil:
		internal(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) readAll(w http.ResponseWriter, r *http.Request) {
	u, ok := h.user(w, r)
	if !ok {
		return
	}
	if err := h.svc.MarkAllRead(r.Context(), u); err != nil {
		internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
