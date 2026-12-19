package main

import (
	"net/http/httptest"
	"testing"

	"github.com/f3rn4ndo09/veta/internal/platform/config"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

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
