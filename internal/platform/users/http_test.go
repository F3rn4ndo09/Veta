package users_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/auth"
	"github.com/f3rn4ndo09/veta/internal/platform/crypto"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
	"github.com/f3rn4ndo09/veta/internal/platform/rbac"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

const (
	base = "https://veta.test"
)

type stack struct {
	t     *testing.T
	pool  *pgxpool.Pool
	us    *users.Service
	rs    *rbac.Service
	h     http.Handler
	mfa   *auth.MFA
	count int
}

func newStack(t *testing.T) *stack {
	t.Helper()
	pool := testdb.New(t)
	us := users.NewService(pool)
	sessions := auth.NewSessions(pool, 30*time.Minute, 12*time.Hour, nil)
	authn := auth.NewAuthenticator(pool, us, sessions, nil)
	authz := rbac.NewAuthorizer(pool)
	ah := auth.NewHandler(authn, sessions, us, auth.HandlerConfig{BaseURL: base, Access: authz})
	mux := http.NewServeMux()
	ah.Register(mux)
	guard := authz.Guard(ah.Middleware(), auth.MFAEnrollmentGate(authz.RequiresMFA))
	aead, err := crypto.NewAEAD([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	mfa := auth.NewMFA(pool, us, sessions, aead, nil)
	rs := rbac.NewService(pool)
	users.NewHandler(users.HandlerDeps{
		Service: us, Sessions: sessions, MFA: mfa,
		Can: func(r *http.Request, perm string) (bool, error) {
			u, _ := auth.CurrentUser(r.Context())
			return authz.Can(r.Context(), u.ID, rbac.Permission(perm), nil)
		},
	}).Register(mux, guard)
	rbac.NewHandler(rs).Register(mux, guard)
	mux.Handle("GET /api/v1/audit", guard(string(rbac.AuditoriaVer))(audit.Handler(pool)))
	// Stand-in for a future module route.
	mux.Handle("GET /api/v1/probe/terceros", guard(string(rbac.TercerosVer))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})))
	return &stack{t: t, pool: pool, us: us, rs: rs, mfa: mfa, h: httpx.RequestID(auth.CSRFGuard(base)(mux))}
}

// user creates an active user holding the given global roles.
func (s *stack) user(roles ...string) users.User {
	s.t.Helper()
	s.count++
	in := make([]users.AssignmentInput, len(roles))
	for i, r := range roles {
		in[i] = users.AssignmentInput{RoleKey: r}
	}
	u, err := s.us.Create(context.Background(), users.CreateInput{
		Email: fmt.Sprintf("u%d@supellex.co", s.count), FullName: "Usuario", Password: goodPw,
	})
	if err != nil {
		s.t.Fatal(err)
	}
	if err := s.us.SetRoles(context.Background(), u.ID, in); err != nil {
		s.t.Fatal(err)
	}
	return u
}

func (s *stack) do(method, path, body string, ck *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "192.0.2.9:1234"
	r.Header.Set("Origin", base)
	if ck != nil {
		r.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, r)
	return rec
}

// login signs in and then marks the user as 2FA-enrolled, so that roles that
// require 2FA are not stopped by the enrolment gate. loginRaw leaves the
// user as is.
func (s *stack) login(u users.User) *http.Cookie {
	s.t.Helper()
	ck := s.loginRaw(u)
	if _, err := s.pool.Exec(context.Background(), `UPDATE users SET totp_enabled = true WHERE id = $1`, u.ID); err != nil {
		s.t.Fatal(err)
	}
	return ck
}

func (s *stack) loginRaw(u users.User) *http.Cookie {
	s.t.Helper()
	rec := s.do("POST", "/api/v1/auth/login", `{"email":"`+u.Email+`","password":"`+goodPw+`"}`, nil)
	if rec.Code != 200 {
		s.t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "veta_session" {
			return c
		}
	}
	s.t.Fatal("no cookie")
	return nil
}

func (s *stack) role(key string) uuid.UUID {
	s.t.Helper()
	roles, err := s.rs.ListRoles(context.Background())
	if err != nil {
		s.t.Fatal(err)
	}
	for _, r := range roles {
		if r.Key == key {
			return r.ID
		}
	}
	s.t.Fatalf("role %s missing", key)
	return uuid.Nil
}

func (s *stack) auditCount(action string) int {
	var n int
	if err := s.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action=$1`, action).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func code(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

func TestUsersAPI_RequiresPermission(t *testing.T) {
	s := newStack(t)
	u := s.user("compras") // no sistema.usuarios.* permissions
	ck := s.login(u)
	body := `{"email":"nuevo@supellex.co","full_name":"Nuevo","password":"` + goodPw + `"}`
	if rec := s.do("POST", "/api/v1/users", body, ck); rec.Code != 403 || code(t, rec) != "forbidden" {
		t.Fatalf("without permission: %d %s", rec.Code, rec.Body)
	}
	if rec := s.do("GET", "/api/v1/users", "", ck); rec.Code != 403 {
		t.Fatalf("list without permission: %d", rec.Code)
	}
	if rec := s.do("GET", "/api/v1/users", "", nil); rec.Code != 401 {
		t.Fatalf("no session: %d", rec.Code)
	}

	// Grant the permission through the API itself.
	admin := s.user("admin_sistema")
	ack := s.login(admin)
	put := s.do("PUT", "/api/v1/roles/"+s.role("compras").String()+"/permissions",
		`{"permissions":["sistema.usuarios.crear","sistema.usuarios.ver"]}`, ack)
	if put.Code != 200 {
		t.Fatalf("put permissions: %d %s", put.Code, put.Body)
	}
	rec := s.do("POST", "/api/v1/users", body, ck)
	if rec.Code != 201 {
		t.Fatalf("with permission: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "password") {
		t.Fatalf("response leaks password fields: %s", rec.Body)
	}
	if s.auditCount("user.create") < 1 {
		t.Fatal("user.create not audited")
	}
	if rec := s.do("POST", "/api/v1/users", body, ck); rec.Code != 409 || code(t, rec) != "email_taken" {
		t.Fatalf("duplicate email: %d %s", rec.Code, rec.Body)
	}
	weak := `{"email":"otro@supellex.co","full_name":"Otro","password":"corta"}`
	if rec := s.do("POST", "/api/v1/users", weak, ck); rec.Code != 400 {
		t.Fatalf("weak password: %d %s", rec.Code, rec.Body)
	}
}

func TestPatch_DeactivateNeedsItsOwnPermission(t *testing.T) {
	s := newStack(t)
	editor := s.user("compras")
	target := s.user("asesor_comercial")
	admin := s.user("admin_sistema")
	ack := s.login(admin)
	s.do("PUT", "/api/v1/roles/"+s.role("compras").String()+"/permissions", `{"permissions":["sistema.usuarios.editar"]}`, ack)
	ck := s.login(editor)
	tck := s.login(target)

	if rec := s.do("PATCH", "/api/v1/users/"+target.ID.String(), `{"full_name":"Nuevo Nombre"}`, ck); rec.Code != 200 {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	if rec := s.do("PATCH", "/api/v1/users/"+target.ID.String(), `{"active":false}`, ck); rec.Code != 403 {
		t.Fatalf("deactivate without permission: %d", rec.Code)
	}
	if rec := s.do("PATCH", "/api/v1/users/"+target.ID.String(), `{"active":false}`, ack); rec.Code != 200 {
		t.Fatalf("deactivate: %d %s", rec.Code, rec.Body)
	}
	if rec := s.do("GET", "/api/v1/auth/me", "", tck); rec.Code != 401 {
		t.Fatalf("deactivated user's session must stop working: %d", rec.Code)
	}
	var sessions int
	_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM sessions WHERE user_id=$1`, target.ID).Scan(&sessions)
	if sessions != 0 {
		t.Fatalf("sessions left: %d", sessions)
	}
	if s.auditCount("user.set_active") != 1 || s.auditCount("user.update") != 1 {
		t.Fatal("changes not audited")
	}
}

func TestCan_PermissionRemovedTakesEffectImmediately(t *testing.T) {
	s := newStack(t)
	asesor := s.user("asesor_comercial")
	admin := s.user("admin_sistema")
	ck, ack := s.login(asesor), s.login(admin)
	if rec := s.do("GET", "/api/v1/probe/terceros", "", ck); rec.Code != 204 {
		t.Fatalf("before: %d %s", rec.Code, rec.Body)
	}
	put := s.do("PUT", "/api/v1/roles/"+s.role("asesor_comercial").String()+"/permissions",
		`{"permissions":["core.sedes.ver"]}`, ack)
	if put.Code != 200 {
		t.Fatalf("put: %d %s", put.Code, put.Body)
	}
	if rec := s.do("GET", "/api/v1/probe/terceros", "", ck); rec.Code != 403 {
		t.Fatalf("after removal the same session must be rejected: %d", rec.Code)
	}
	if s.auditCount("role.set_permissions") != 1 {
		t.Fatal("role change not audited")
	}
}

func TestRoles_PutValidation(t *testing.T) {
	s := newStack(t)
	ack := s.login(s.user("admin_sistema"))
	path := func(key string) string { return "/api/v1/roles/" + s.role(key).String() + "/permissions" }
	if rec := s.do("PUT", path("compras"), `{"permissions":["sistema.usuarios.ver","nope.nope"]}`, ack); rec.Code != 400 || code(t, rec) != "unknown_permission" {
		t.Fatalf("unknown key: %d %s", rec.Code, rec.Body)
	}
	if rec := s.do("PUT", path("admin_sistema"), `{"permissions":[]}`, ack); rec.Code != 409 || code(t, rec) != "role_protected" {
		t.Fatalf("admin role: %d %s", rec.Code, rec.Body)
	}
	if rec := s.do("PUT", "/api/v1/roles/"+uuid.NewString()+"/permissions", `{"permissions":[]}`, ack); rec.Code != 404 {
		t.Fatalf("missing role: %d", rec.Code)
	}
	rec := s.do("GET", "/api/v1/roles", "", ack)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"admin_sistema"`) {
		t.Fatalf("list roles: %d %s", rec.Code, rec.Body)
	}
}

func TestRoleChange_RevokesSessions(t *testing.T) {
	s := newStack(t)
	admin := s.user("admin_sistema")
	asesor := s.user("asesor_comercial")
	ack, ck := s.login(admin), s.login(asesor)
	if rec := s.do("GET", "/api/v1/auth/me", "", ck); rec.Code != 200 {
		t.Fatalf("me: %d", rec.Code)
	}
	rec := s.do("POST", "/api/v1/users/"+asesor.ID.String()+"/roles", `{"roles":[{"role_key":"compras","sede_id":null}]}`, ack)
	if rec.Code != 200 {
		t.Fatalf("set roles: %d %s", rec.Code, rec.Body)
	}
	if rec := s.do("GET", "/api/v1/auth/me", "", ck); rec.Code != 401 {
		t.Fatalf("old cookie after role change: %d", rec.Code)
	}
	if s.auditCount("user.set_roles") < 1 {
		t.Fatal("role change not audited")
	}
	if rec := s.do("POST", "/api/v1/users/"+asesor.ID.String()+"/roles", `{"roles":[{"role_key":"nope"}]}`, ack); rec.Code != 400 {
		t.Fatalf("unknown role: %d %s", rec.Code, rec.Body)
	}
}

func TestLastAdminGuard(t *testing.T) {
	s := newStack(t)
	admin := s.user("admin_sistema")
	ack := s.login(admin)
	id := admin.ID.String()

	if rec := s.do("PATCH", "/api/v1/users/"+id, `{"active":false}`, ack); rec.Code != 409 || code(t, rec) != "last_admin" {
		t.Fatalf("deactivate only admin: %d %s", rec.Code, rec.Body)
	}
	if rec := s.do("POST", "/api/v1/users/"+id+"/roles", `{"roles":[]}`, ack); rec.Code != 409 || code(t, rec) != "last_admin" {
		t.Fatalf("remove role from only admin: %d %s", rec.Code, rec.Body)
	}
	// Nothing changed: still admin, session intact.
	if rec := s.do("GET", "/api/v1/users", "", ack); rec.Code != 200 {
		t.Fatalf("admin broken after rejected change: %d %s", rec.Code, rec.Body)
	}

	other := s.user("admin_sistema")
	if rec := s.do("PATCH", "/api/v1/users/"+id, `{"active":false}`, ack); rec.Code != 200 {
		t.Fatalf("deactivate with a second admin: %d %s", rec.Code, rec.Body)
	}
	ock := s.login(other)
	if rec := s.do("PATCH", "/api/v1/users/"+other.ID.String(), `{"active":false}`, ock); rec.Code != 409 {
		t.Fatalf("now the last admin again: %d", rec.Code)
	}
	// A sede-scoped admin assignment still counts as an administrator.
	if err := s.us.SetRoles(context.Background(), other.ID, []users.AssignmentInput{{RoleKey: "admin_sistema", SedeID: ptr(uuid.New())}}); err != nil {
		t.Fatalf("keeping admin with a sede scope: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestLastAdminGuard_Concurrent(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	// Many independent races: each round starts with exactly two admins
	// (others are demoted) that try to deactivate each other.
	for round := 0; round < 40; round++ {
		if _, err := s.pool.Exec(ctx, `DELETE FROM user_roles`); err != nil {
			t.Fatal(err)
		}
		a, b := s.user("admin_sistema"), s.user("admin_sistema")
		start := make(chan struct{})
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, id := range []uuid.UUID{a.ID, b.ID} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if round%2 == 0 {
					errs[i] = s.us.SetActive(ctx, id, false)
				} else {
					errs[i] = s.us.SetRoles(ctx, id, nil)
				}
			}()
		}
		close(start)
		wg.Wait()
		ok, last := 0, 0
		for _, err := range errs {
			switch err {
			case nil:
				ok++
			case users.ErrLastAdmin:
				last++
			default:
				t.Fatalf("round %d: unexpected error: %v", round, err)
			}
		}
		if ok != 1 || last != 1 {
			t.Fatalf("round %d: exactly one of two concurrent removals must win: ok=%d last_admin=%d", round, ok, last)
		}
	}
}

func TestMFA_RequiredRoleForcesEnrollment(t *testing.T) {
	s := newStack(t)
	contador := s.user("contador")
	admin := s.user("admin_sistema")
	// Give the contador the permission, so only the MFA gate can stop it.
	if err := s.us.SetRoles(context.Background(), contador.ID, []users.AssignmentInput{{RoleKey: "contador"}}); err != nil {
		t.Fatal(err)
	}
	ack := s.login(admin)
	s.do("PUT", "/api/v1/roles/"+s.role("contador").String()+"/permissions", `{"permissions":["sistema.usuarios.ver"]}`, ack)
	ck := s.loginRaw(contador)
	rec := s.do("GET", "/api/v1/users", "", ck)
	if rec.Code != 403 || code(t, rec) != "mfa_enrollment_required" {
		t.Fatalf("contador without 2FA: %d %s", rec.Code, rec.Body)
	}
	if rec := s.do("GET", "/api/v1/auth/me", "", ck); rec.Code != 200 {
		t.Fatalf("auth routes must stay reachable: %d", rec.Code)
	}
	// Roles that do not require 2FA pass.
	compras := s.user("compras")
	s.do("PUT", "/api/v1/roles/"+s.role("compras").String()+"/permissions", `{"permissions":["sistema.usuarios.ver"]}`, ack)
	if rec := s.do("GET", "/api/v1/users", "", s.login(compras)); rec.Code != 200 {
		t.Fatalf("compras: %d %s", rec.Code, rec.Body)
	}
}

func TestAuthMe_IncludesPermissionsAndSedes(t *testing.T) {
	s := newStack(t)
	u := s.user()
	baq := uuid.New()
	if err := s.us.SetRoles(context.Background(), u.ID, []users.AssignmentInput{{RoleKey: "asesor_comercial", SedeID: &baq}}); err != nil {
		t.Fatal(err)
	}
	rec := s.do("GET", "/api/v1/auth/me", "", s.login(u))
	var body struct {
		Permissions []string `json:"permissions"`
		Sedes       []string `json:"sedes"`
		AllSedes    bool     `json:"all_sedes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.AllSedes || len(body.Sedes) != 1 || body.Sedes[0] != baq.String() || len(body.Permissions) == 0 || body.Permissions[0] != "core.sedes.ver" {
		t.Fatalf("me: %s", rec.Body)
	}
	admin := s.user("admin_sistema")
	rec = s.do("GET", "/api/v1/auth/me", "", s.login(admin))
	if !strings.Contains(rec.Body.String(), `"all_sedes":true`) || !strings.Contains(rec.Body.String(), "sistema.auditoria.ver") {
		t.Fatalf("admin me: %s", rec.Body)
	}
}

func TestResetMFA(t *testing.T) {
	s := newStack(t)
	admin := s.user("admin_sistema")
	target := s.user("asesor_comercial")
	ack, tck := s.login(admin), s.loginRaw(target)
	if _, err := s.mfa.BeginEnroll(context.Background(), target.ID); err != nil {
		t.Fatal(err)
	}
	rec := s.do("POST", "/api/v1/users/"+target.ID.String()+"/reset-mfa", "", ack)
	if rec.Code != 204 {
		t.Fatalf("reset-mfa: %d %s", rec.Code, rec.Body)
	}
	if rec := s.do("GET", "/api/v1/auth/me", "", tck); rec.Code != 401 {
		t.Fatalf("sessions must be revoked: %d", rec.Code)
	}
	if s.auditCount("auth.mfa_disabled") != 1 {
		t.Fatal("reset not audited")
	}
	if rec := s.do("POST", "/api/v1/users/"+uuid.NewString()+"/reset-mfa", "", ack); rec.Code != 404 {
		t.Fatalf("unknown user: %d", rec.Code)
	}
	if rec := s.do("POST", "/api/v1/users/"+target.ID.String()+"/reset-mfa", "", s.loginRaw(target)); rec.Code != 403 {
		t.Fatalf("asesor resetting mfa: %d", rec.Code)
	}
}

func TestAuditRoute_BehindPermission(t *testing.T) {
	s := newStack(t)
	if rec := s.do("GET", "/api/v1/audit", "", s.login(s.user("compras"))); rec.Code != 403 {
		t.Fatalf("audit without permission: %d", rec.Code)
	}
	if rec := s.do("GET", "/api/v1/audit", "", s.login(s.user("admin_sistema"))); rec.Code != 200 {
		t.Fatalf("audit as admin: %d %s", rec.Code, rec.Body)
	}
}

func TestPermissionConstantsMatchCatalog(t *testing.T) {
	for _, k := range []string{"sistema.usuarios.ver", "sistema.usuarios.crear", "sistema.usuarios.editar", "sistema.usuarios.desactivar"} {
		if !rbac.Valid(k) {
			t.Errorf("%s not in catalog", k)
		}
	}
}
