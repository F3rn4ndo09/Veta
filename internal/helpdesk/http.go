package helpdesk

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/files"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

const maxBody = 32 << 10

// HandlerDeps are the dependencies of the HTTP layer.
type HandlerDeps struct {
	Service *Service
	Files   *files.Store
	// Caller returns the signed-in user.
	Caller func(*http.Request) (uuid.UUID, bool)
	// Can checks a permission of the signed-in user (any sede).
	Can func(*http.Request, string) (bool, error)
}

// Handler serves /api/v1/helpdesk.
type Handler struct{ d HandlerDeps }

// NewHandler returns the help desk HTTP handler.
func NewHandler(d HandlerDeps) *Handler { return &Handler{d: d} }

// Register mounts the routes. Any signed-in user can open and follow their
// own tickets, so most routes only need a session and the service decides;
// configuration writes need servicio.mesa.configurar.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	g := guard("")
	route := func(pattern string, f http.HandlerFunc) { mux.Handle(pattern, g(f)) }
	route("GET /api/v1/helpdesk/tickets", h.list)
	route("POST /api/v1/helpdesk/tickets", h.create)
	route("GET /api/v1/helpdesk/tickets/{code}", h.get)
	route("PATCH /api/v1/helpdesk/tickets/{code}", h.update)
	route("POST /api/v1/helpdesk/tickets/{code}/comments", h.comment)
	route("POST /api/v1/helpdesk/tickets/{code}/assign", h.assign)
	route("POST /api/v1/helpdesk/tickets/{code}/status", h.status)
	route("GET /api/v1/helpdesk/tickets/{code}/attachments/{sha}", h.attachment)
	route("POST /api/v1/helpdesk/uploads", files.Upload(h.d.Files))
	route("GET /api/v1/helpdesk/summary", h.summary)
	route("GET /api/v1/helpdesk/attenders", h.attenders)
	route("GET /api/v1/helpdesk/categories", h.categories)
	route("GET /api/v1/helpdesk/sla", h.slas)
	c := guard(PermConfigurar)
	mux.Handle("POST /api/v1/helpdesk/categories", c(http.HandlerFunc(h.saveCategory)))
	mux.Handle("PATCH /api/v1/helpdesk/categories/{id}", c(http.HandlerFunc(h.saveCategory)))
	mux.Handle("PUT /api/v1/helpdesk/sla/{priority}", c(http.HandlerFunc(h.putSLA)))
}

// viewer resolves the caller and whether they attend tickets.
func (h *Handler) viewer(w http.ResponseWriter, r *http.Request) (Viewer, bool) {
	id, ok := h.d.Caller(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "Inicie sesión")
		return Viewer{}, false
	}
	att, err := h.d.Can(r, PermAtender)
	if err != nil {
		h.fail(w, r, err)
		return Viewer{}, false
	}
	return Viewer{ID: id, Attender: att}, true
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) bool {
	var ve *ValidationError
	switch {
	case err == nil:
		return false
	case errors.As(err, &ve):
		httpx.WriteError(w, http.StatusUnprocessableEntity, ve.Field, ve.Message)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Ticket no encontrado")
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "No tiene permiso para esta acción")
	case errors.Is(err, ErrConflict):
		httpx.WriteError(w, http.StatusConflict, "conflict", "La acción no es posible en el estado actual del ticket")
	default:
		slog.ErrorContext(r.Context(), "helpdesk request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
	}
	return true
}

func optUUID(s string) (*uuid.UUID, error) {
	if s == "" {
		return nil, nil
	}
	id, err := uuid.Parse(s)
	return &id, err
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := Filter{Scope: q.Get("scope"), Status: q.Get("status"), Priority: q.Get("priority"), Assignee: q.Get("assignee"),
		Overdue: q.Get("overdue") == "true", Q: q.Get("q")}
	var err1, err2 error
	f.CategoryID, err1 = optUUID(q.Get("category"))
	f.SedeID, err2 = optUUID(q.Get("sede"))
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	f.Offset, _ = strconv.Atoi(q.Get("offset"))
	if err1 != nil || err2 != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Filtro inválido")
		return
	}
	items, total, err := h.d.Service.List(r.Context(), v, f)
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	var in CreateInput
	if !httpx.DecodeJSON(w, r, &in, maxBody) {
		return
	}
	t, err := h.d.Service.Create(r.Context(), v, in)
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, t)
}

func (h *Handler) detail(w http.ResponseWriter, r *http.Request, v Viewer, status int) {
	d, err := h.d.Service.Get(r.Context(), v, r.PathValue("code"))
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, status, d)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	if v, ok := h.viewer(w, r); ok {
		h.detail(w, r, v, http.StatusOK)
	}
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	var in struct {
		Priority   *string    `json:"priority"`
		CategoryID *uuid.UUID `json:"category_id"`
	}
	if !httpx.DecodeJSON(w, r, &in, maxBody) {
		return
	}
	if h.fail(w, r, h.d.Service.Update(r.Context(), v, r.PathValue("code"), in.Priority, in.CategoryID)) {
		return
	}
	h.detail(w, r, v, http.StatusOK)
}

func (h *Handler) comment(w http.ResponseWriter, r *http.Request) {
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	var in struct {
		Body        string   `json:"body"`
		Internal    bool     `json:"internal"`
		Attachments []string `json:"attachments"`
	}
	if !httpx.DecodeJSON(w, r, &in, maxBody) {
		return
	}
	if h.fail(w, r, h.d.Service.Comment(r.Context(), v, r.PathValue("code"), in.Body, in.Internal, in.Attachments)) {
		return
	}
	h.detail(w, r, v, http.StatusCreated)
}

func (h *Handler) assign(w http.ResponseWriter, r *http.Request) {
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	var in struct {
		AssigneeID *uuid.UUID `json:"assignee_id"`
	}
	if !httpx.DecodeJSON(w, r, &in, maxBody) {
		return
	}
	if h.fail(w, r, h.d.Service.Assign(r.Context(), v, r.PathValue("code"), in.AssigneeID)) {
		return
	}
	h.detail(w, r, v, http.StatusOK)
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request) {
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	var in StatusInput
	if !httpx.DecodeJSON(w, r, &in, maxBody) {
		return
	}
	if h.fail(w, r, h.d.Service.SetStatus(r.Context(), v, r.PathValue("code"), in)) {
		return
	}
	h.detail(w, r, v, http.StatusOK)
}

func (h *Handler) attachment(w http.ResponseWriter, r *http.Request) {
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	sha := r.PathValue("sha")
	if !files.ValidSHA(sha) {
		h.fail(w, r, ErrNotFound)
		return
	}
	visible, err := h.d.Service.AttachmentVisible(r.Context(), v, r.PathValue("code"), sha)
	if h.fail(w, r, err) {
		return
	}
	if !visible {
		h.fail(w, r, ErrNotFound)
		return
	}
	files.ServeFile(w, r, h.d.Files, sha, "private, max-age=3600")
}

func (h *Handler) summary(w http.ResponseWriter, r *http.Request) {
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	s, err := h.d.Service.Summary(r.Context(), v)
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}

func (h *Handler) attenders(w http.ResponseWriter, r *http.Request) {
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	if !v.Attender {
		h.fail(w, r, ErrForbidden)
		return
	}
	items, err := h.d.Service.Attenders(r.Context())
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) categories(w http.ResponseWriter, r *http.Request) {
	items, err := h.d.Service.Categories(r.Context(), r.URL.Query().Get("include_inactive") == "true")
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) slas(w http.ResponseWriter, r *http.Request) {
	items, err := h.d.Service.SLAs(r.Context())
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) saveCategory(w http.ResponseWriter, r *http.Request) {
	var c Category
	if !httpx.DecodeJSON(w, r, &c, maxBody) {
		return
	}
	c.ID = uuid.Nil
	status := http.StatusCreated
	if raw := r.PathValue("id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			h.fail(w, r, ErrNotFound)
			return
		}
		c.ID, status = id, http.StatusOK
	}
	saved, err := h.d.Service.SaveCategory(r.Context(), c)
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, status, saved)
}

func (h *Handler) putSLA(w http.ResponseWriter, r *http.Request) {
	var v SLA
	if !httpx.DecodeJSON(w, r, &v, maxBody) {
		return
	}
	v.Priority = r.PathValue("priority")
	if h.fail(w, r, h.d.Service.PutSLA(r.Context(), v)) {
		return
	}
	items, err := h.d.Service.SLAs(r.Context())
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}
