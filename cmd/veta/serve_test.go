package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/catalog"
	"github.com/f3rn4ndo09/veta/internal/core/bodegas"
	"github.com/f3rn4ndo09/veta/internal/core/sedes"
	"github.com/f3rn4ndo09/veta/internal/core/terceros"
	"github.com/f3rn4ndo09/veta/internal/inventory"
	"github.com/f3rn4ndo09/veta/internal/platform/apitokens"
	"github.com/f3rn4ndo09/veta/internal/platform/config"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/files"
	"github.com/f3rn4ndo09/veta/internal/platform/rbac"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

func TestSedePermissionKeysMatchCatalog(t *testing.T) {
	for _, p := range []struct{ got, want string }{
		{sedes.PermVer, string(rbac.SedesVer)}, {sedes.PermCrear, string(rbac.SedesCrear)}, {sedes.PermEditar, string(rbac.SedesEditar)},
	} {
		if p.got != p.want || !rbac.Valid(p.got) {
			t.Errorf("%q vs catalog %q", p.got, p.want)
		}
	}
}

func TestTerceroPermissionKeysMatchCatalog(t *testing.T) {
	for _, p := range []struct{ got, want string }{
		{terceros.PermVer, string(rbac.TercerosVer)}, {terceros.PermCrear, string(rbac.TercerosCrear)},
		{terceros.PermEditar, string(rbac.TercerosEditar)}, {terceros.PermExportar, string(rbac.TercerosExportar)},
	} {
		if p.got != p.want || !rbac.Valid(p.got) {
			t.Errorf("%q vs catalog %q", p.got, p.want)
		}
	}
}

func TestBodegaPermissionKeysMatchCatalog(t *testing.T) {
	for _, p := range []struct{ got, want string }{
		{bodegas.PermVer, string(rbac.BodegasVer)}, {bodegas.PermEditar, string(rbac.BodegasEditar)},
	} {
		if p.got != p.want || !rbac.Valid(p.got) {
			t.Errorf("%q vs catalog %q", p.got, p.want)
		}
	}
}

func TestBuildMux_BodegasRouteProtected(t *testing.T) {
	pool := testdb.New(t)
	rec := httptest.NewRecorder()
	buildMux(config.Config{BaseURL: "https://veta.test"}, pool).ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/bodegas", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d, want 401", rec.Code)
	}
}

func TestCatalogPermissionKeysMatchCatalog(t *testing.T) {
	for _, p := range []struct{ got, want string }{
		{catalog.PermVer, string(rbac.CatalogoVer)}, {catalog.PermCrear, string(rbac.CatalogoCrear)},
		{catalog.PermEditar, string(rbac.CatalogoEditar)}, {catalog.PermPrecios, string(rbac.CatalogoPrecios)},
		{catalog.PermPublicar, string(rbac.CatalogoPublicar)}, {catalog.PermCostos, string(rbac.CatalogoCostos)},
	} {
		if p.got != p.want || !rbac.Valid(p.got) {
			t.Errorf("%q vs catalog %q", p.got, p.want)
		}
	}
}

func TestBuildMux_CatalogRouteProtected(t *testing.T) {
	pool := testdb.New(t)
	rec := httptest.NewRecorder()
	buildMux(config.Config{BaseURL: "https://veta.test"}, pool).ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/catalog/products", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d, want 401", rec.Code)
	}
}

func TestInventoryPermissionKeysMatchCatalog(t *testing.T) {
	for _, p := range []struct{ got, want string }{
		{inventory.PermVer, string(rbac.InventarioVer)}, {inventory.PermAjustar, string(rbac.InventarioAjustar)},
		{inventory.PermAprobar, string(rbac.InventarioAprobar)}, {inventory.PermTrasladar, string(rbac.InventarioTrasladar)},
		{inventory.PermCostos, string(rbac.CatalogoCostos)},
	} {
		if p.got != p.want || !rbac.Valid(p.got) {
			t.Errorf("%q vs catalog %q", p.got, p.want)
		}
	}
}

func TestBuildMux_InventoryRouteProtected(t *testing.T) {
	pool := testdb.New(t)
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/v1/inventory/initial-balances", nil)
	r.Header.Set("Origin", "https://veta.test")
	buildMux(config.Config{BaseURL: "https://veta.test"}, pool).ServeHTTP(rec, r)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d, want 401", rec.Code)
	}
}

func TestFilePermissionKeysMatchCatalog(t *testing.T) {
	for _, p := range []struct{ got, want string }{
		{files.PermVer, string(rbac.CatalogoVer)}, {files.PermEditar, string(rbac.CatalogoEditar)},
	} {
		if p.got != p.want || !rbac.Valid(p.got) {
			t.Errorf("%q vs catalog %q", p.got, p.want)
		}
	}
}

func TestBuildMux_FilesRouteProtected(t *testing.T) {
	pool := testdb.New(t)
	rec := httptest.NewRecorder()
	buildMux(config.Config{BaseURL: "https://veta.test", FilesDir: t.TempDir()}, pool).ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/files/"+strings.Repeat("a", 64), nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d, want 401", rec.Code)
	}
}

func TestIntegrationPermissionKeysMatchCatalog(t *testing.T) {
	for _, p := range []struct{ got, want string }{
		{apitokens.PermVer, string(rbac.IntegracionesVer)}, {apitokens.PermEditar, string(rbac.IntegracionesEditar)},
	} {
		if p.got != p.want || !rbac.Valid(p.got) {
			t.Errorf("%q vs catalog %q", p.got, p.want)
		}
	}
}

func TestBuildMux_IntegrationTokensProtected(t *testing.T) {
	pool := testdb.New(t)
	rec := httptest.NewRecorder()
	buildMux(config.Config{BaseURL: "https://veta.test"}, pool).ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/integrations/tokens", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d, want 401", rec.Code)
	}
}

// The internal routes take a service token, not a session: without one they
// answer 401 (not the SPA, not a session error); with one they serve.
func TestBuildMux_InternalCatalogNeedsServiceToken(t *testing.T) {
	pool := testdb.New(t)
	mux := buildMux(config.Config{BaseURL: "https://veta.test", FilesDir: t.TempDir()}, pool)
	for _, path := range []string{"/api/internal/v1/catalog", "/api/internal/v1/files/" + strings.Repeat("a", 64)} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s without token: %d, want 401", path, rec.Code)
		}
	}
	plain, _, err := apitokens.NewService(pool).Issue(context.Background(), "veta-public", []string{apitokens.ScopeCatalogRead})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/internal/v1/catalog", nil)
	r.Header.Set("Authorization", "Bearer "+plain)
	mux.ServeHTTP(rec, r)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") == "" {
		t.Fatalf("with token: %d %s", rec.Code, rec.Body)
	}
}

func TestBuildMux_Healthz(t *testing.T) {
	pool := testdb.New(t)
	rec := httptest.NewRecorder()
	buildMux(config.Config{BaseURL: "https://veta.test"}, pool).ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != 200 || rec.Body.String() != `{"status":"ok"}` {
		t.Fatalf("got %d %q", rec.Code, rec.Body)
	}
}

func TestBuildMux_AuthRoutesMounted(t *testing.T) {
	pool := testdb.New(t)
	rec := httptest.NewRecorder()
	buildMux(config.Config{BaseURL: "https://veta.test"}, pool).ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/auth/me", nil))
	if rec.Code != 401 {
		t.Fatalf("me without cookie: %d", rec.Code)
	}
}

func TestBuildMux_ForeignOriginPostRejectedEverywhere(t *testing.T) {
	pool := testdb.New(t)
	h := buildMux(config.Config{BaseURL: "https://veta.test"}, pool)
	// Includes a path no route handles yet: the guard sits in front of the whole mux.
	for _, path := range []string{"/api/v1/auth/logout", "/api/v1/auth/login", "/api/v1/futuro/recurso"} {
		r := httptest.NewRequest("POST", path, nil)
		r.Header.Set("Origin", "https://evil.example")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != 403 {
			t.Errorf("%s: got %d, want 403", path, rec.Code)
		}
	}
}

func TestBuildMux_MFARoutesMounted(t *testing.T) {
	pool := testdb.New(t)
	h := buildMux(config.Config{BaseURL: "https://veta.test", EncryptionKey: []byte("0123456789abcdef0123456789abcdef")}, pool)
	r := httptest.NewRequest("POST", "/api/v1/auth/mfa/enroll", nil)
	r.Header.Set("Origin", "https://veta.test")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != 401 { // mounted and protected (404/405 would mean unmounted)
		t.Fatalf("mfa enroll without session: %d", rec.Code)
	}
}

func TestBuildMux_AdminRoutesProtected(t *testing.T) {
	pool := testdb.New(t)
	h := buildMux(config.Config{BaseURL: "https://veta.test", EncryptionKey: []byte("0123456789abcdef0123456789abcdef")}, pool)
	for _, route := range []string{"GET /api/v1/users", "GET /api/v1/roles", "GET /api/v1/permissions", "GET /api/v1/audit", "GET /api/v1/sedes", "POST /api/v1/sedes", "GET /api/v1/sedes/x", "PATCH /api/v1/sedes/x", "GET /api/v1/terceros", "POST /api/v1/terceros", "GET /api/v1/terceros/x", "PATCH /api/v1/terceros/x", "GET /api/v1/terceros/export.csv", "POST /api/v1/users/x/reset-mfa"} {
		method, path, _ := strings.Cut(route, " ")
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Origin", "https://veta.test")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != 401 { // mounted (not 404/405) and behind authentication
			t.Errorf("%s: got %d, want 401", route, rec.Code)
		}
	}
}

func TestBuildMux_SedesCreateNeedsPermission(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	us := users.NewService(pool)
	h := buildMux(config.Config{BaseURL: "https://veta.test", SessionIdleTimeout: 30 * time.Minute, SessionAbsoluteTimeout: 12 * time.Hour}, pool)
	const pw = "Correct-horse-battery-9"
	login := func(email, role string) *http.Cookie {
		u, err := us.Create(ctx, users.CreateInput{Email: email, FullName: "Test", Password: pw})
		if err != nil {
			t.Fatal(err)
		}
		if err := us.SetRoles(ctx, u.ID, []users.AssignmentInput{{RoleKey: role}}); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"`+email+`","password":"`+pw+`"}`))
		r.Header.Set("Origin", "https://veta.test")
		h.ServeHTTP(rec, r)
		if rec.Code != 200 {
			t.Fatalf("login %s: %d %s", email, rec.Code, rec.Body)
		}
		// Enrol after logging in (as a user who completed 2FA setup), so that
		// 2FA-requiring roles pass the MFA enrolment gate.
		if _, err := pool.Exec(ctx, `UPDATE users SET totp_enabled = true WHERE id = $1`, u.ID); err != nil {
			t.Fatal(err)
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == "veta_session" {
				return c
			}
		}
		t.Fatal("no session cookie")
		return nil
	}
	post := func(ck *http.Cookie, code string) int {
		r := httptest.NewRequest("POST", "/api/v1/sedes", strings.NewReader(`{"code":"`+code+`","name":"Medellín","municipio_dane":"05001","address":"Carrera 43A # 1-50"}`))
		r.Header.Set("Origin", "https://veta.test")
		r.AddCookie(ck)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}
	if got := post(login("asesor@supellex.co", "asesor_comercial"), "MDE"); got != 403 {
		t.Fatalf("without core.sedes.crear: %d, want 403", got)
	}
	if got := post(login("admin@supellex.co", "admin_sistema"), "MDE"); got != 201 {
		t.Fatalf("with core.sedes.crear: %d, want 201", got)
	}
}

func TestBuildMux_TercerosExportNeedsPermission(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	us := users.NewService(pool)
	h := buildMux(config.Config{BaseURL: "https://veta.test", SessionIdleTimeout: 30 * time.Minute, SessionAbsoluteTimeout: 12 * time.Hour}, pool)
	const pw = "Correct-horse-battery-9"
	login := func(email, role string) *http.Cookie {
		u, err := us.Create(ctx, users.CreateInput{Email: email, FullName: "Test", Password: pw})
		if err != nil {
			t.Fatal(err)
		}
		if err := us.SetRoles(ctx, u.ID, []users.AssignmentInput{{RoleKey: role}}); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"`+email+`","password":"`+pw+`"}`))
		r.Header.Set("Origin", "https://veta.test")
		h.ServeHTTP(rec, r)
		if rec.Code != 200 {
			t.Fatalf("login %s: %d %s", email, rec.Code, rec.Body)
		}
		if _, err := pool.Exec(ctx, `UPDATE users SET totp_enabled = true WHERE id = $1`, u.ID); err != nil {
			t.Fatal(err)
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == "veta_session" {
				return c
			}
		}
		t.Fatal("no session cookie")
		return nil
	}
	get := func(ck *http.Cookie, path string) int {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(ck)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}
	asesor := login("asesor@supellex.co", "asesor_comercial")
	if _, err := pool.Exec(ctx, `WITH r AS (INSERT INTO roles (key, name) VALUES ('viewer_terceros', 'Solo lectura terceros') RETURNING id)
		INSERT INTO role_permissions (role_id, permission) SELECT id, 'core.terceros.ver' FROM r`); err != nil {
		t.Fatal(err)
	}
	viewer := login("viewer@supellex.co", "viewer_terceros")
	if got := get(asesor, "/api/v1/terceros/export.csv"); got != 403 {
		t.Fatalf("export without core.terceros.exportar: %d, want 403", got)
	}
	if got := get(asesor, "/api/v1/terceros"); got != 200 {
		t.Fatalf("search with core.terceros.ver: %d, want 200", got)
	}
	send := func(method, path, body string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", "https://veta.test")
		r.AddCookie(viewer)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}
	if got := send("POST", "/api/v1/terceros", `{}`); got != 403 {
		t.Fatalf("POST with only core.terceros.ver: %d, want 403", got)
	}
	if got := send("PATCH", "/api/v1/terceros/"+uuid.NewString(), `{"active":false}`); got != 403 {
		t.Fatalf("PATCH with only core.terceros.ver: %d, want 403", got)
	}
	if got := get(login("gerente@supellex.co", "gerencia"), "/api/v1/terceros/export.csv"); got != 200 {
		t.Fatalf("export with core.terceros.exportar: %d, want 200", got)
	}
}

// loginAs creates a user with role (2FA marked enabled so MFA-requiring
// roles pass the enrolment gate) and returns its session cookie.
func loginAs(t *testing.T, h http.Handler, pool *pgxpool.Pool, email, role string) *http.Cookie {
	t.Helper()
	ctx := context.Background()
	const pw = "Correct-horse-battery-9"
	us := users.NewService(pool)
	u, err := us.Create(ctx, users.CreateInput{Email: email, FullName: "Test", Password: pw})
	if err != nil {
		t.Fatal(err)
	}
	if err := us.SetRoles(ctx, u.ID, []users.AssignmentInput{{RoleKey: role}}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"`+email+`","password":"`+pw+`"}`))
	r.Header.Set("Origin", "https://veta.test")
	h.ServeHTTP(rec, r)
	if rec.Code != 200 {
		t.Fatalf("login %s: %d %s", email, rec.Code, rec.Body)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET totp_enabled = true WHERE id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "veta_session" {
			return c
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func TestBuildMux_PermissionsCatalog(t *testing.T) {
	pool := testdb.New(t)
	h := buildMux(config.Config{BaseURL: "https://veta.test", SessionIdleTimeout: 30 * time.Minute, SessionAbsoluteTimeout: 12 * time.Hour}, pool)
	get := func(ck *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/api/v1/permissions", nil)
		if ck != nil {
			r.AddCookie(ck)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	if rec := get(nil); rec.Code != 401 {
		t.Fatalf("without session: %d, want 401", rec.Code)
	}
	if rec := get(loginAs(t, h, pool, "asesor@supellex.co", "asesor_comercial")); rec.Code != 403 {
		t.Fatalf("without sistema.roles.ver: %d, want 403", rec.Code)
	}
	rec := get(loginAs(t, h, pool, "gerente@supellex.co", "gerencia"))
	if rec.Code != 200 {
		t.Fatalf("with sistema.roles.ver: %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Items []struct{ Key, Module, Label string } `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != len(rbac.All) {
		t.Fatalf("got %d permissions, want %d", len(body.Items), len(rbac.All))
	}
	for i, d := range rbac.All {
		if got := body.Items[i]; got.Key != d.Key || got.Module != d.Module || got.Label != d.Label {
			t.Errorf("item %d = %+v, want %+v", i, got, d)
		}
	}
}

func TestBuildMux_ServesSPAAfterAPI(t *testing.T) {
	pool := testdb.New(t)
	h := buildMux(config.Config{BaseURL: "https://veta.test"}, pool)
	for _, tc := range []struct {
		path   string
		status int
		ctype  string
	}{
		{"/api/v1/nope", 404, "application/json"},
		{"/api/v1/auth/me", 401, "application/json"}, // API routes still win over "/"
		{"/healthz", 200, "application/json"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", tc.path, nil))
		if rec.Code != tc.status || !strings.HasPrefix(rec.Header().Get("Content-Type"), tc.ctype) {
			t.Errorf("%s: %d %q, want %d %s", tc.path, rec.Code, rec.Header().Get("Content-Type"), tc.status, tc.ctype)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/usuarios", nil))
	// 200 with a built SPA, 503 notice in a clone that never ran `make web`.
	if (rec.Code != 200 && rec.Code != 503) || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") || rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("/usuarios: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestBuildMux_MeReportsMFAEnrollmentRequired(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	h := buildMux(config.Config{BaseURL: "https://veta.test", SessionIdleTimeout: 30 * time.Minute, SessionAbsoluteTimeout: 12 * time.Hour}, pool)
	me := func(ck *http.Cookie) bool {
		r := httptest.NewRequest("GET", "/api/v1/auth/me", nil)
		r.AddCookie(ck)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		var body struct {
			Required *bool `json:"mfa_enrollment_required"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 200 || body.Required == nil {
			t.Fatalf("me: %d %s", rec.Code, rec.Body)
		}
		return *body.Required
	}
	admin := loginAs(t, h, pool, "admin@supellex.co", "admin_sistema") // loginAs enables 2FA
	if me(admin) {
		t.Fatal("enrolled admin: mfa_enrollment_required = true")
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET totp_enabled = false WHERE email = 'admin@supellex.co'`); err != nil {
		t.Fatal(err)
	}
	if !me(admin) {
		t.Fatal("admin without 2FA: mfa_enrollment_required = false")
	}
	asesor := loginAs(t, h, pool, "asesor@supellex.co", "asesor_comercial")
	if _, err := pool.Exec(ctx, `UPDATE users SET totp_enabled = false WHERE email = 'asesor@supellex.co'`); err != nil {
		t.Fatal(err)
	}
	if me(asesor) {
		t.Fatal("asesor (2FA optional): mfa_enrollment_required = true")
	}
}

func TestBuildMux_LoginRateLimited(t *testing.T) {
	pool := testdb.New(t)
	h := buildMux(config.Config{BaseURL: "https://veta.test", LoginRatePerMin: 2, LoginRateBurst: 2}, pool)
	post := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(`{"email":"nadie@x.co","password":"x"}`))
		r.Header.Set("Origin", "https://veta.test")
		r.RemoteAddr = "192.0.2.50:4000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	for i := 0; i < 2; i++ {
		if rec := post("/api/v1/auth/login"); rec.Code != 401 {
			t.Fatalf("attempt %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	for _, path := range []string{"/api/v1/auth/login", "/api/v1/auth/mfa/verify", "/api/v1/auth/login"} {
		rec := post(path)
		if rec.Code != 429 || !strings.Contains(rec.Body.String(), `"rate_limited"`) || rec.Header().Get("Retry-After") == "" {
			t.Fatalf("%s over the limit: %d %q %s", path, rec.Code, rec.Header().Get("Retry-After"), rec.Body)
		}
	}
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action='auth.rate_limited' AND entity_id='192.0.2.50'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rate-limit audits = %d (%v), want 1", n, err)
	}
	// Other routes are not limited.
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/v1/auth/me", nil)
	r.RemoteAddr = "192.0.2.50:4000"
	h.ServeHTTP(rec, r)
	if rec.Code != 401 {
		t.Fatalf("me: %d", rec.Code)
	}
}

func TestBuildMux_APIResponsesNotCachedOrSniffed(t *testing.T) {
	pool := testdb.New(t)
	h := buildMux(config.Config{BaseURL: "https://veta.test"}, pool)
	for _, path := range []string{"/api/v1/auth/me", "/api/v1/no-existe"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %v", path, rec.Code, rec.Header())
		}
	}
}
