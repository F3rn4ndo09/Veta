package users

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// Permission keys used by the user routes. Constants live here because rbac
// (which imports auth, which imports users) cannot be imported; a test keeps
// them in sync with the catalog.
const (
	PermVer        = "sistema.usuarios.ver"
	PermCrear      = "sistema.usuarios.crear"
	PermEditar     = "sistema.usuarios.editar"
	PermDesactivar = "sistema.usuarios.desactivar"
)

const maxBody = 16 << 10

// SessionRevoker ends every session of a user (auth.Sessions).
type SessionRevoker interface {
	RevokeAllForUser(ctx context.Context, userID uuid.UUID) error
}

// MFADisabler turns a user's 2FA off (auth.MFA).
type MFADisabler interface {
	Disable(ctx context.Context, userID uuid.UUID) error
}

// HandlerDeps are the collaborators of the HTTP handler.
type HandlerDeps struct {
	Service  *Service
	Sessions SessionRevoker
	// MFA may be nil: reset-mfa is then not mounted.
	MFA MFADisabler
	// Can reports whether the current request's user holds perm (nil sede
	// scope). It is used for PATCH, whose permission depends on the body.
	Can func(r *http.Request, perm string) (bool, error)
	// Caller returns the authenticated user's id.
	Caller func(r *http.Request) (uuid.UUID, bool)
}

// Handler serves the /api/v1/users routes.
type Handler struct{ d HandlerDeps }

// NewHandler returns the users HTTP handler.
func NewHandler(d HandlerDeps) *Handler { return &Handler{d: d} }

// Register mounts the user routes. guard builds the protection chain
// (authentication, MFA gate, permission) for a permission key.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/users", guard(PermVer)(http.HandlerFunc(h.list)))
	mux.Handle("POST /api/v1/users", guard(PermCrear)(http.HandlerFunc(h.create)))
	mux.Handle("GET /api/v1/users/{id}", guard(PermVer)(http.HandlerFunc(h.get)))
	// PATCH: profile fields need editar, "active" needs desactivar (both when
	// both are sent); the handler enforces that per field. The empty
	// permission means authentication and the MFA gate only.
	mux.Handle("PATCH /api/v1/users/{id}", guard("")(http.HandlerFunc(h.patch)))
	mux.Handle("POST /api/v1/users/{id}/roles", guard(PermEditar)(http.HandlerFunc(h.setRoles)))
	mux.Handle("POST /api/v1/users/{id}/password", guard(PermEditar)(http.HandlerFunc(h.resetPassword)))
	if h.d.MFA != nil {
		mux.Handle("POST /api/v1/users/{id}/reset-mfa", guard(PermEditar)(http.HandlerFunc(h.resetMFA)))
	}
}

// View is a user with its role assignments.
type View struct {
	User
	Roles []Assignment `json:"roles"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset := 0, 0
	for name, dst := range map[string]*int{"limit": &limit, "offset": &offset} {
		if s := q.Get(name); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 0 || (name == "offset" && n > MaxOffset) {
				httpx.WriteError(w, http.StatusBadRequest, "invalid_request", name+" inválido")
				return
			}
			*dst = n
		}
	}
	items, total, err := h.d.Service.List(r.Context(), q.Get("q"), limit, offset)
	if err != nil {
		internal(w, r, err)
		return
	}
	ids := make([]uuid.UUID, len(items))
	for i, u := range items {
		ids[i] = u.ID
	}
	roles, err := h.d.Service.RolesFor(r.Context(), ids)
	if err != nil {
		internal(w, r, err)
		return
	}
	views := make([]View, len(items))
	for i, u := range items {
		views[i] = View{User: u, Roles: orEmpty(roles[u.ID])}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": views, "total": total})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v, err := h.view(r.Context(), id)
	if h.fail(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) view(ctx context.Context, id uuid.UUID) (View, error) {
	u, err := h.d.Service.Get(ctx, id)
	if err != nil {
		return View{}, err
	}
	roles, err := h.d.Service.Roles(ctx, id)
	if err != nil {
		return View{}, err
	}
	return View{User: u, Roles: orEmpty(roles)}, nil
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		FullName string `json:"full_name"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	u, err := h.d.Service.Create(r.Context(), CreateInput{Email: in.Email, FullName: in.FullName, Password: in.Password})
	if h.fail(w, r, err) {
		return
	}
	writeJSON(w, http.StatusCreated, View{User: u, Roles: []Assignment{}})
}

func (h *Handler) patch(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Email    *string `json:"email"`
		FullName *string `json:"full_name"`
		Phone    *string `json:"phone"`
		JobTitle *string `json:"job_title"`
		Active   *bool   `json:"active"`
	}
	if !decode(w, r, &in) {
		return
	}
	profile := in.Email != nil || in.FullName != nil || in.Phone != nil || in.JobTitle != nil
	if !profile && in.Active == nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Solicitud inválida")
		return
	}
	for _, need := range []struct {
		when bool
		perm string
	}{{profile, PermEditar}, {in.Active != nil, PermDesactivar}} {
		if !need.when {
			continue
		}
		allowed, err := h.d.Can(r, need.perm)
		if err != nil {
			internal(w, r, err)
			return
		}
		if !allowed {
			httpx.WriteError(w, http.StatusForbidden, "forbidden", "No tiene permiso para esta acción")
			return
		}
	}
	caller, ok := h.d.Caller(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", "No autenticado")
		return
	}
	_, changed, err := h.d.Service.Patch(r.Context(), &caller, id, PatchInput{Email: in.Email, FullName: in.FullName, Phone: in.Phone, JobTitle: in.JobTitle, Active: in.Active})
	if h.fail(w, r, err) {
		return
	}
	if changed && h.fail(w, r, h.d.Sessions.RevokeAllForUser(context.WithoutCancel(r.Context()), id)) {
		return
	}
	v, err := h.view(r.Context(), id)
	if h.fail(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) setRoles(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Roles []struct {
			RoleKey string     `json:"role_key"`
			RoleID  uuid.UUID  `json:"role_id"`
			SedeID  *uuid.UUID `json:"sede_id"`
		} `json:"roles"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Roles == nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Solicitud inválida")
		return
	}
	inputs := make([]AssignmentInput, len(in.Roles))
	for i, a := range in.Roles {
		if a.RoleKey == "" && a.RoleID == uuid.Nil {
			httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Cada rol requiere role_key o role_id")
			return
		}
		inputs[i] = AssignmentInput{RoleKey: a.RoleKey, RoleID: a.RoleID, SedeID: a.SedeID}
	}
	caller, ok := h.d.Caller(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", "No autenticado")
		return
	}
	if h.fail(w, r, h.d.Service.SetRolesBy(r.Context(), caller, id, inputs)) {
		return
	}
	if h.fail(w, r, h.d.Sessions.RevokeAllForUser(context.WithoutCancel(r.Context()), id)) {
		return
	}
	v, err := h.view(r.Context(), id)
	if h.fail(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) resetMFA(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := h.d.Service.Get(r.Context(), id); h.fail(w, r, err) {
		return
	}
	caller, ok := h.d.Caller(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", "No autenticado")
		return
	}
	if h.fail(w, r, h.d.Service.AuthorizeTarget(r.Context(), caller, id)) {
		return
	}
	// Disable audits auth.mfa_disabled with the acting administrator.
	if h.fail(w, r, h.d.MFA.Disable(r.Context(), id)) {
		return
	}
	if h.fail(w, r, h.d.Sessions.RevokeAllForUser(context.WithoutCancel(r.Context()), id)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) resetPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Password == "" {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Solicitud inválida")
		return
	}
	caller, ok := h.d.Caller(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", "No autenticado")
		return
	}
	if h.fail(w, r, h.d.Service.ResetPassword(r.Context(), &caller, id, in.Password)) {
		return
	}
	if h.fail(w, r, h.d.Sessions.RevokeAllForUser(context.WithoutCancel(r.Context()), id)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// fail writes the response for err (true) or reports success (false).
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Usuario no encontrado")
	case errors.Is(err, ErrEmailTaken):
		httpx.WriteError(w, http.StatusConflict, "email_taken", "Ya existe un usuario con ese correo")
	case errors.Is(err, ErrLastAdmin):
		httpx.WriteError(w, http.StatusConflict, "last_admin", "No se puede dejar el sistema sin un administrador activo")
	case errors.Is(err, ErrInsufficientPrivilege):
		httpx.WriteError(w, http.StatusForbidden, "insufficient_privilege", "No tiene privilegios suficientes para este cambio")
	case errors.Is(err, ErrUnknownRole):
		httpx.WriteError(w, http.StatusBadRequest, "unknown_role", "Rol desconocido")
	case errors.Is(err, ErrInvalidInput):
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		internal(w, r, err)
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
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Usuario no encontrado")
		return uuid.Nil, false
	}
	return id, true
}

func orEmpty(a []Assignment) []Assignment {
	if a == nil {
		return []Assignment{}
	}
	return a
}

func internal(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "users request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
	httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
