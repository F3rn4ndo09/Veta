package account

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/auth"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

// Deps are the dependencies of the account routes.
type Deps struct {
	Pool     *pgxpool.Pool
	Users    *users.Service
	Sessions *auth.Sessions
	// MFA may be nil when no encryption key is configured.
	MFA         *auth.MFA
	RequiresMFA func(context.Context, uuid.UUID) (bool, error)
	// Caller returns the signed-in user and the current session id.
	Caller func(*http.Request) (user, session uuid.UUID, ok bool)
}

// Handler serves /api/v1/account.
type Handler struct{ d Deps }

// NewHandler returns the account handler.
func NewHandler(d Deps) *Handler { return &Handler{d: d} }

// Register mounts the routes; they only need a session.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	g := guard("")
	route := func(p string, f http.HandlerFunc) { mux.Handle(p, g(f)) }
	route("GET /api/v1/account", h.get)
	route("PATCH /api/v1/account", h.patch)
	route("POST /api/v1/account/mfa/disable", h.disableMFA)
	route("GET /api/v1/account/sessions", h.sessions)
	route("DELETE /api/v1/account/sessions/{id}", h.revoke)
	route("POST /api/v1/account/sessions/revoke-others", h.revokeOthers)
	route("GET /api/v1/account/export", h.export)
}

func (h *Handler) caller(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	u, s, ok := h.d.Caller(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "Inicie sesión")
	}
	return u, s, ok
}

func internal(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "account request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
	httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, _, ok := h.caller(w, r)
	if !ok {
		return
	}
	h.writeAccount(w, r, id)
}

func (h *Handler) writeAccount(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	u, err := h.d.Users.Get(r.Context(), id)
	if err != nil {
		internal(w, r, err)
		return
	}
	rs, err := roles(r.Context(), h.d.Pool, id)
	if err != nil {
		internal(w, r, err)
		return
	}
	required, err := h.d.RequiresMFA(r.Context(), id)
	if err != nil {
		internal(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"user": u, "roles": rs, "mfa_required": required, "mfa_available": h.d.MFA != nil,
	})
}

func (h *Handler) patch(w http.ResponseWriter, r *http.Request) {
	id, _, ok := h.caller(w, r)
	if !ok {
		return
	}
	var in struct {
		FullName *string `json:"full_name"`
		Phone    *string `json:"phone"`
		JobTitle *string `json:"job_title"`
	}
	if !httpx.DecodeJSON(w, r, &in, 4<<10) {
		return
	}
	_, _, err := h.d.Users.Patch(r.Context(), nil, id, users.PatchInput{FullName: in.FullName, Phone: in.Phone, JobTitle: in.JobTitle})
	if errors.Is(err, users.ErrInvalidInput) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	h.writeAccount(w, r, id)
}

func (h *Handler) disableMFA(w http.ResponseWriter, r *http.Request) {
	id, _, ok := h.caller(w, r)
	if !ok {
		return
	}
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !httpx.DecodeJSON(w, r, &in, 4<<10) {
		return
	}
	required, err := h.d.RequiresMFA(r.Context(), id)
	if err != nil {
		internal(w, r, err)
		return
	}
	if required {
		httpx.WriteError(w, http.StatusConflict, "mfa_required", "Uno de sus roles exige la verificación en dos pasos; no se puede desactivar")
		return
	}
	if h.d.MFA == nil {
		httpx.WriteError(w, http.StatusConflict, "mfa_unavailable", "La verificación en dos pasos no está disponible")
		return
	}
	err = h.d.MFA.DisableSelf(r.Context(), id, in.Password, in.Code)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		httpx.WriteError(w, http.StatusBadRequest, "invalid_password", "Contraseña incorrecta")
	case errors.Is(err, auth.ErrInvalidCode):
		httpx.WriteError(w, http.StatusBadRequest, "invalid_code", "Código incorrecto o vencido")
	case errors.Is(err, auth.ErrLocked):
		httpx.WriteError(w, http.StatusTooManyRequests, "locked", "Cuenta bloqueada temporalmente por intentos fallidos")
	case errors.Is(err, auth.ErrNoEnrollment):
		httpx.WriteError(w, http.StatusConflict, "not_enrolled", "La verificación en dos pasos no está activa")
	case err != nil:
		internal(w, r, err)
	default:
		h.writeAccount(w, r, id)
	}
}

func (h *Handler) sessions(w http.ResponseWriter, r *http.Request) {
	id, current, ok := h.caller(w, r)
	if !ok {
		return
	}
	items, err := h.d.Sessions.ListForUser(r.Context(), id)
	if err != nil {
		internal(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "current": current})
}

func (h *Handler) revoke(w http.ResponseWriter, r *http.Request) {
	id, current, ok := h.caller(w, r)
	if !ok {
		return
	}
	sid, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Sesión no encontrada")
		return
	}
	if sid == current {
		httpx.WriteError(w, http.StatusConflict, "current_session", "Para cerrar esta sesión use «Cerrar sesión»")
		return
	}
	err = h.d.Sessions.RevokeByID(r.Context(), id, sid)
	switch {
	case errors.Is(err, auth.ErrSessionNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Sesión no encontrada")
	case err != nil:
		internal(w, r, err)
	default:
		h.audit(r, "account.session_revoked", id, map[string]any{"session_id": sid})
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) revokeOthers(w http.ResponseWriter, r *http.Request) {
	id, current, ok := h.caller(w, r)
	if !ok {
		return
	}
	n, err := h.d.Sessions.RevokeOthers(r.Context(), id, current)
	if err != nil {
		internal(w, r, err)
		return
	}
	h.audit(r, "account.sessions_revoked", id, map[string]any{"revoked": n})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"revoked": n})
}

func (h *Handler) export(w http.ResponseWriter, r *http.Request) {
	id, _, ok := h.caller(w, r)
	if !ok {
		return
	}
	data, err := exportData(r.Context(), h.d.Pool, id)
	if err != nil {
		internal(w, r, err)
		return
	}
	h.audit(r, "account.export", id, nil)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="mis-datos-veta.json"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(data)
}

// audit records an account action; a failure is logged, not returned (the
// action itself already happened).
func (h *Handler) audit(r *http.Request, action string, user uuid.UUID, after map[string]any) {
	err := db.InTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		return audit.Record(r.Context(), tx, audit.Entry{Action: action, Entity: "user", EntityID: user.String(), After: after})
	})
	if err != nil {
		slog.ErrorContext(r.Context(), "account audit failed", "err", err, "action", action)
	}
}
