package auth

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

const (
	maxMFABody       = 4 << 10
	msgInvalidCode   = "Código incorrecto"
	msgAlreadyMFA    = "La verificación en dos pasos ya está activa"
	msgNoEnrollment  = "No hay una activación en curso"
	msgNotPendingMFA = "La sesión no requiere verificación"
)

// MFAHandler serves the /api/v1/auth/mfa routes.
type MFAHandler struct {
	mfa *MFA
	mw  func(http.Handler) http.Handler
}

// NewMFAHandler returns the MFA HTTP handler; mw is the authentication
// middleware (Handler.Middleware) that protects its routes.
func NewMFAHandler(m *MFA, mw func(http.Handler) http.Handler) *MFAHandler {
	return &MFAHandler{mfa: m, mw: mw}
}

// Register mounts enroll, confirm and verify on mux.
func (h *MFAHandler) Register(mux *http.ServeMux) {
	mux.Handle("POST "+mfaPrefix+"enroll", h.mw(http.HandlerFunc(h.enroll)))
	mux.Handle("POST "+mfaPrefix+"confirm", h.mw(http.HandlerFunc(h.confirm)))
	mux.Handle("POST "+mfaPrefix+"verify", h.mw(http.HandlerFunc(h.verify)))
}

func (h *MFAHandler) enroll(w http.ResponseWriter, r *http.Request) {
	u, ok := CurrentUser(r.Context())
	if !ok {
		unauthorized(w)
		return
	}
	uri, err := h.mfa.BeginEnroll(r.Context(), u.ID)
	if h.fail(w, r, err, http.StatusBadRequest) {
		return
	}
	qr, err := QRDataURI(uri)
	if h.fail(w, r, err, http.StatusBadRequest) {
		return
	}
	noStore(w)
	writeJSON(w, http.StatusOK, map[string]any{"secret_uri": uri, "qr": qr})
}

func (h *MFAHandler) confirm(w http.ResponseWriter, r *http.Request) {
	u, ok := CurrentUser(r.Context())
	code, bodyOK := readCode(w, r)
	if !ok || !bodyOK {
		if ok {
			httpx.WriteError(w, http.StatusBadRequest, "bad_request", msgBadReq)
		} else {
			unauthorized(w)
		}
		return
	}
	codes, err := h.mfa.ConfirmEnroll(r.Context(), u.ID, code)
	if h.fail(w, r, err, http.StatusBadRequest) {
		return
	}
	noStore(w)
	writeJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

func (h *MFAHandler) verify(w http.ResponseWriter, r *http.Request) {
	token, _ := r.Context().Value(tokenKey).(string)
	code, ok := readCode(w, r)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", msgBadReq)
		return
	}
	err := h.mfa.Verify(r.Context(), token, code)
	if h.fail(w, r, err, http.StatusUnauthorized) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func readCode(w http.ResponseWriter, r *http.Request) (string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxMFABody)
	var in struct {
		Code string `json:"code"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() || in.Code == "" {
		return "", false
	}
	return in.Code, true
}

// fail writes the response for err (true) or reports success (false).
// invalidStatus is the status used for a wrong code.
func (h *MFAHandler) fail(w http.ResponseWriter, r *http.Request, err error, invalidStatus int) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrInvalidCode):
		httpx.WriteError(w, invalidStatus, "invalid_code", msgInvalidCode)
	case errors.Is(err, ErrLocked):
		httpx.WriteError(w, http.StatusTooManyRequests, "account_locked", msgLocked)
	case errors.Is(err, ErrAlreadyEnrolled):
		httpx.WriteError(w, http.StatusConflict, "already_enrolled", msgAlreadyMFA)
	case errors.Is(err, ErrNoEnrollment):
		httpx.WriteError(w, http.StatusConflict, "no_enrollment", msgNoEnrollment)
	case errors.Is(err, ErrMFANotPending):
		httpx.WriteError(w, http.StatusConflict, "mfa_not_pending", msgNotPendingMFA)
	case errors.Is(err, ErrSessionInvalid), errors.Is(err, users.ErrNotFound):
		unauthorized(w)
	default:
		internalError(w, r, err)
	}
	return true
}

func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }
