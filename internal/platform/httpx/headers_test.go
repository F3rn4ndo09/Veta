package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAPIHeaders(t *testing.T) {
	h := APIHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/err" {
			WriteError(w, 400, "x", "y")
			return
		}
		w.WriteHeader(204)
	}))
	for _, p := range []string{"/api/v1/things", "/api/v1/err", "/api/"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: headers %v", p, rec.Header())
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/assets/app.js", nil))
	if rec.Header().Get("Cache-Control") != "" {
		t.Errorf("non-API path got Cache-Control %q", rec.Header().Get("Cache-Control"))
	}
}
