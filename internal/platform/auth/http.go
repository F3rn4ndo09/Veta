package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

const (
	cookieName   = "veta_session"
	maxLoginBody = 16 << 10
	mfaPrefix    = "/api/v1/auth/mfa/"
	authPrefix   = "/api/v1/auth/"
	logoutPath   = "/api/v1/auth/logout"
)

const (
	msgInvalid    = "Correo o contraseña incorrectos"
	msgLocked     = "Cuenta bloqueada temporalmente. Intente más tarde."
	msgInternal   = "Error interno. Intente de nuevo."
	msgBadReq     = "Solicitud inválida"
	msgNoAuth     = "No autenticado"
	msgCSRF       = "Origen no permitido"
	msgMFAEnroll  = "Debe activar la verificación en dos pasos para continuar"
	msgBadCurrent = "La contraseña actual es incorrecta"
)

type ctxKey int

const (
	userKey ctxKey = iota
	sessionKey
	tokenKey
)

// CurrentUser returns the authenticated user set by Middleware.
func CurrentUser(ctx context.Context) (users.User, bool) {
	u, ok := ctx.Value(userKey).(users.User)
	return u, ok
}

// CurrentSession returns the session set by Middleware.
func CurrentSession(ctx context.Context) (Session, bool) {
	s, ok := ctx.Value(sessionKey).(Session)
	return s, ok
}

// UserGetter loads a user by id (satisfied by *users.Service).
type UserGetter interface {
	Get(ctx context.Context, id uuid.UUID) (users.User, error)
}

// Middleware authenticates requests from the session cookie. It answers 401
// for a missing, expired or revoked session, an inactive user, or a session
// still waiting for its second factor (except under /api/v1/auth/mfa/ and
// logout). Valid requests get the user and an audit actor in the context, so
// downstream writes are attributed. Permissions are never cached here.
func Middleware(sessions *Sessions, ug UserGetter, trusted []*net.IPNet) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie(cookieName)
			if err != nil || c.Value == "" {
				unauthorized(w)
				return
			}
			sess, err := sessions.Lookup(r.Context(), c.Value)
			if errors.Is(err, ErrSessionInvalid) {
				clearCookie(w)
				unauthorized(w)
				return
			}
			if err != nil {
				internalError(w, r, err)
				return
			}
			u, err := ug.Get(r.Context(), sess.UserID)
			if err != nil && !errors.Is(err, users.ErrNotFound) {
				internalError(w, r, err)
				return
			}
			if err != nil || !u.Active {
				_ = sessions.Revoke(r.Context(), c.Value)
				clearCookie(w)
				unauthorized(w)
				return
			}
			if sess.MFAPending && !strings.HasPrefix(r.URL.Path, mfaPrefix) && r.URL.Path != logoutPath {
				unauthorized(w)
				return
			}
			ctx := context.WithValue(r.Context(), userKey, u)
			ctx = context.WithValue(ctx, sessionKey, sess)
			ctx = context.WithValue(ctx, tokenKey, c.Value)
			uid := u.ID
			ctx = audit.WithActor(ctx, audit.Actor{
				UserID: &uid, IP: httpx.ClientIP(r, trusted), UserAgent: r.UserAgent(), RequestID: httpx.RequestIDFrom(r.Context()),
			})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// CSRFGuard rejects state-changing requests (anything but GET, HEAD and
// OPTIONS) whose Origin header is missing or differs from baseURL's origin.
func CSRFGuard(baseURL string) func(http.Handler) http.Handler {
	want := originOf(baseURL)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}
			if want == "" || originOf(r.Header.Get("Origin")) != want {
				httpx.WriteError(w, http.StatusForbidden, "csrf", msgCSRF)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// originOf reduces a URL to "scheme://host[:port]", lowercase; "" if it has
// no usable origin (e.g. Origin: null).
func originOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// HandlerConfig configures the HTTP layer.
type HandlerConfig struct {
	BaseURL        string
	TrustedProxies []*net.IPNet
	// Access, when set, adds permissions and sede scope to /auth/me.
	Access AccessProvider
	// RequiresMFA, when set, adds mfa_enrollment_required to /auth/me: true
	// when the user must enrol 2FA (a role demands it and it is not enabled),
	// so the SPA can send them to enrolment right after login.
	RequiresMFA func(ctx context.Context, userID uuid.UUID) (bool, error)
}

// Access is what the SPA needs to filter its menu: the user's permission
// keys, the sedes of sede-scoped role assignments and whether any assignment
// covers all sedes.
type Access struct {
	Permissions []string
	Sedes       []uuid.UUID
	AllSedes    bool
}

// AccessProvider computes a user's Access from the database on every call
// (implemented by rbac.Authorizer; an interface here to avoid an import cycle).
type AccessProvider interface {
	Access(ctx context.Context, userID uuid.UUID) (Access, error)
}

// Handler serves the /api/v1/auth routes.
type Handler struct {
	auth     *Authenticator
	sessions *Sessions
	users    UserGetter
	cfg      HandlerConfig
}

// NewHandler returns the auth HTTP handler.
func NewHandler(a *Authenticator, s *Sessions, ug UserGetter, cfg HandlerConfig) *Handler {
	return &Handler{auth: a, sessions: s, users: ug, cfg: cfg}
}

// Middleware returns the authentication middleware bound to this handler's
// dependencies, for protecting other routes.
func (h *Handler) Middleware() func(http.Handler) http.Handler {
	return Middleware(h.sessions, h.users, h.cfg.TrustedProxies)
}

// Register mounts login, logout and me on mux.
func (h *Handler) Register(mux *http.ServeMux) {
	// CSRFGuard is applied once around the whole mux (see buildMux), not here.
	protect := func(f http.HandlerFunc) http.Handler { return h.Middleware()(f) }
	mux.HandleFunc("POST /api/v1/auth/login", h.login)
	mux.Handle("POST "+logoutPath, protect(h.logout))
	mux.Handle("GET /api/v1/auth/me", protect(h.me))
	mux.Handle("POST "+PasswordPath, protect(h.changePassword))
}

// PasswordPath is the self-service password change route.
const PasswordPath = "/api/v1/auth/password"

// RateLimited reports whether r is one of the credential-guessing surfaces
// that the per-IP limiter must cover: login, every second-factor route and
// the password change.
func RateLimited(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	p := r.URL.Path
	return p == "/api/v1/auth/login" || strings.HasPrefix(p, mfaPrefix) || p == PasswordPath
}

func (h *Handler) changePassword(w http.ResponseWriter, r *http.Request) {
	u, uok := CurrentUser(r.Context())
	sess, sok := CurrentSession(r.Context())
	if !uok || !sok {
		unauthorized(w)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() || in.Current == "" || in.New == "" {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", msgBadReq)
		return
	}
	err := h.auth.ChangePassword(r.Context(), u.ID, sess.ID, in.Current, in.New)
	var pe PolicyError
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.As(err, &pe):
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", pe.Msg)
	case errors.Is(err, ErrInvalidCredentials):
		httpx.WriteError(w, http.StatusBadRequest, "invalid_current_password", msgBadCurrent)
	case errors.Is(err, ErrLocked):
		httpx.WriteError(w, http.StatusTooManyRequests, "account_locked", msgLocked)
	case errors.Is(err, users.ErrNotFound):
		unauthorized(w)
	default:
		internalError(w, r, err)
	}
}

type userDTO struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	FullName    string    `json:"full_name"`
	TOTPEnabled bool      `json:"totp_enabled"`
}

func toDTO(u users.User) userDTO {
	return userDTO{ID: u.ID, Email: u.Email, FullName: u.FullName, TOTPEnabled: u.TOTPEnabled}
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", msgBadReq)
		return
	}
	ip := httpx.ClientIP(r, h.cfg.TrustedProxies)
	ctx := audit.WithActor(r.Context(), audit.Actor{IP: ip, UserAgent: r.UserAgent(), RequestID: httpx.RequestIDFrom(r.Context())})
	res, err := h.auth.Login(ctx, in.Email, in.Password, ip, r.UserAgent())
	switch {
	case errors.Is(err, ErrInvalidCredentials):
		httpx.WriteError(w, http.StatusUnauthorized, "invalid_credentials", msgInvalid)
		return
	case errors.Is(err, ErrLocked):
		httpx.WriteError(w, http.StatusTooManyRequests, "account_locked", msgLocked)
		return
	case err != nil:
		internalError(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: res.Token, Path: "/", MaxAge: int(h.sessions.Lifetime().Seconds()),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]any{"mfa_required": res.MFARequired, "user": toDTO(res.User)})
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	token, _ := r.Context().Value(tokenKey).(string)
	if err := h.auth.Logout(r.Context(), token); err != nil {
		internalError(w, r, err)
		return
	}
	clearCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	u, ok := CurrentUser(r.Context())
	if !ok {
		unauthorized(w)
		return
	}
	body := map[string]any{"user": toDTO(u)}
	if h.cfg.Access != nil {
		acc, err := h.cfg.Access.Access(r.Context(), u.ID)
		if err != nil {
			internalError(w, r, err)
			return
		}
		sedes := make([]string, len(acc.Sedes))
		for i, s := range acc.Sedes {
			sedes[i] = s.String()
		}
		perms := acc.Permissions
		if perms == nil {
			perms = []string{}
		}
		body["permissions"] = perms
		body["sedes"] = sedes
		body["all_sedes"] = acc.AllSedes
	}
	if h.cfg.RequiresMFA != nil {
		need := false
		if !u.TOTPEnabled {
			var err error
			if need, err = h.cfg.RequiresMFA(r.Context(), u.ID); err != nil {
				internalError(w, r, err)
				return
			}
		}
		body["mfa_enrollment_required"] = need
	}
	writeJSON(w, http.StatusOK, body)
}

func clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
}

func unauthorized(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", msgNoAuth)
}

func internalError(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("auth request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()), "path", r.URL.Path)
	httpx.WriteError(w, http.StatusInternalServerError, "internal", msgInternal)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
