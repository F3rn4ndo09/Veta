package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/f3rn4ndo09/veta/internal/helpdesk"
	"github.com/f3rn4ndo09/veta/internal/platform/backups"
	"github.com/f3rn4ndo09/veta/internal/platform/config"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/modules"
	"github.com/f3rn4ndo09/veta/internal/platform/rbac"
	"github.com/f3rn4ndo09/veta/internal/platform/settings"
	"github.com/f3rn4ndo09/veta/internal/platform/telemetry"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

func TestV040PermissionKeysMatchCatalog(t *testing.T) {
	for _, p := range []struct{ got, want string }{
		{helpdesk.PermAtender, string(rbac.MesaAtender)},
		{helpdesk.PermConfigurar, string(rbac.MesaConfigurar)},
		{modules.PermEditar, string(rbac.ModulosEditar)},
		{settings.PermEditar, string(rbac.ConfiguracionEditar)},
		{telemetry.PermErrores, string(rbac.ErroresVer)},
		{telemetry.PermRendimiento, string(rbac.RendimientoVer)},
		{backups.PermVer, string(rbac.RespaldosVer)},
	} {
		if p.got != p.want {
			t.Errorf("%q != catalog %q", p.got, p.want)
		}
	}
}

func TestServe_V040Routes(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	cfg := config.Config{BaseURL: "https://veta.test", SessionIdleTimeout: 30 * time.Minute, SessionAbsoluteTimeout: 12 * time.Hour}
	h := buildMux(cfg, pool)
	const pw = "Correct-horse-battery-9"
	us := users.NewService(pool)
	u, err := us.Create(ctx, users.CreateInput{Email: "colab@supellex.co", FullName: "Colaborador", Password: pw})
	if err != nil {
		t.Fatal(err)
	}
	testdb.Role(t, pool, "sin_permisos")
	if err := us.SetRoles(ctx, u.ID, []users.AssignmentInput{{RoleKey: "sin_permisos"}}); err != nil {
		t.Fatal(err)
	}
	do := func(h http.Handler, ck *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", "https://veta.test")
		if ck != nil {
			r.AddCookie(ck)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	login := do(h, nil, "POST", "/api/v1/auth/login", `{"email":"colab@supellex.co","password":"`+pw+`"}`)
	if login.Code != 200 {
		t.Fatalf("login: %d %s", login.Code, login.Body)
	}
	var ck *http.Cookie
	for _, c := range login.Result().Cookies() {
		if c.Name == "veta_session" {
			ck = c
		}
	}
	var cat string
	if err := pool.QueryRow(ctx, `SELECT id FROM helpdesk_categories WHERE active ORDER BY name LIMIT 1`).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	ticket := `{"category_id":"` + cat + `","priority":"media","title":"No imprime","description":"La impresora de caja no responde"}`
	if rec := do(h, ck, "POST", "/api/v1/helpdesk/tickets", ticket); rec.Code != 201 {
		t.Fatalf("create ticket: %d %s", rec.Code, rec.Body)
	}
	for path, want := range map[string]int{
		"/api/v1/backups":               403,
		"/api/v1/telemetry/errors":      403,
		"/api/v1/telemetry/performance": 403,
		"/api/v1/notifications":         200,
		"/api/v1/modules":               200,
		"/api/v1/settings":              200,
		"/api/v1/account":               200,
		"/api/v1/account/sessions":      200,
	} {
		if rec := do(h, ck, "GET", path, ""); rec.Code != want {
			t.Errorf("GET %s: %d, want %d (%s)", path, rec.Code, want, rec.Body)
		}
	}
	if rec := do(h, ck, "PUT", "/api/v1/modules/mesa", `{"enabled":false}`); rec.Code != 403 {
		t.Errorf("PUT module without permission: %d", rec.Code)
	}

	// A fresh handler (fresh module cache) after the module is turned off.
	if _, err := pool.Exec(ctx, `UPDATE modules SET enabled = false WHERE key = 'mesa'`); err != nil {
		t.Fatal(err)
	}
	h = buildMux(cfg, pool)
	rec := do(h, ck, "GET", "/api/v1/helpdesk/tickets", "")
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != 403 || body.Error.Code != "module_disabled" {
		t.Fatalf("disabled module: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, ck, "GET", "/api/v1/notifications", ""); rec.Code != 200 {
		t.Errorf("notifications with mesa off: %d", rec.Code)
	}
}
