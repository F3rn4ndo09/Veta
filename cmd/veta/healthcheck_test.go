package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthcheckURL(t *testing.T) {
	for addr, want := range map[string]string{
		"":               "http://127.0.0.1:8080/healthz",
		":8080":          "http://127.0.0.1:8080/healthz",
		"0.0.0.0:9000":   "http://127.0.0.1:9000/healthz",
		"10.0.0.5:8081":  "http://10.0.0.5:8081/healthz",
		"[::]:8080":      "http://127.0.0.1:8080/healthz",
		"localhost:7000": "http://localhost:7000/healthz",
	} {
		got, err := healthcheckURL(addr)
		if err != nil || got != want {
			t.Errorf("healthcheckURL(%q) = %q, %v; want %q", addr, got, err, want)
		}
	}
	if _, err := healthcheckURL("nope"); err == nil {
		t.Error("expected error for address without port")
	}
}

func TestHealthcheck(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer ok.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer bad.Close()

	var errOut strings.Builder
	if code := healthcheck(ok.URL+"/healthz", &errOut); code != 0 {
		t.Fatalf("healthy server: code %d, stderr %q", code, errOut.String())
	}
	if code := healthcheck(bad.URL+"/healthz", &errOut); code != 1 {
		t.Fatalf("503: code %d", code)
	}
	bad.Close()
	if code := healthcheck(bad.URL+"/healthz", &errOut); code != 1 {
		t.Fatalf("closed server: code %d", code)
	}
}

func TestRun_HealthcheckRejectsArgs(t *testing.T) {
	if code := run([]string{"healthcheck", "extra"}); code != 2 {
		t.Fatalf("code %d", code)
	}
}
