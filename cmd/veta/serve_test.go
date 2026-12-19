package main

import (
	"net/http/httptest"
	"testing"
)

func TestBuildMux_Healthz(t *testing.T) {
	rec := httptest.NewRecorder()
	buildMux().ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != 200 || rec.Body.String() != `{"status":"ok"}` {
		t.Fatalf("got %d %q", rec.Code, rec.Body)
	}
}
