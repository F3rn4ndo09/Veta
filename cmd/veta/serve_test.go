package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/f3rn4ndo09/veta/internal/core/sedes"
	"github.com/f3rn4ndo09/veta/internal/platform/config"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/rbac"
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
	for _, route := range []string{"GET /api/v1/users", "GET /api/v1/roles", "GET /api/v1/audit", "GET /api/v1/sedes", "POST /api/v1/sedes", "GET /api/v1/sedes/x", "PATCH /api/v1/sedes/x", "POST /api/v1/users/x/reset-mfa"} {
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
