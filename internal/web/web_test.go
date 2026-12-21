package web

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const wantCSP = "default-src 'self'; img-src 'self' data:; style-src 'self'; frame-ancestors 'none'"

func testFS() fs.FS {
	return fstest.MapFS{
		"index.html":            {Data: []byte(`<!doctype html><title>Veta</title><div id="root"></div>`)},
		"assets/index-abc1.js":  {Data: []byte(`console.log(1)`)},
		"assets/index-abc1.css": {Data: []byte(`body{}`)},
	}
}

func serve(t *testing.T, h http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestSPAFallback(t *testing.T) {
	h := newHandler(testFS())

	rec := serve(t, h, "GET", "/usuarios")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `<div id="root">`) {
		t.Fatalf("GET /usuarios: %d %q", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("GET /usuarios content type %q", ct)
	}

	rec = serve(t, h, "GET", "/api/v1/nope")
	if rec.Code != 404 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("GET /api/v1/nope: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	var body struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error.Code != "not_found" || body.Error.Message == "" {
		t.Fatalf("api 404 body %q (%v)", rec.Body, err)
	}

	rec = serve(t, h, "GET", "/")
	if rec.Code != 200 || rec.Header().Get("Content-Security-Policy") != wantCSP {
		t.Fatalf("GET /: %d CSP %q", rec.Code, rec.Header().Get("Content-Security-Policy"))
	}
}

func TestSecurityAndCacheHeaders(t *testing.T) {
	h := newHandler(testFS())
	for _, path := range []string{"/", "/usuarios", "/assets/index-abc1.js", "/api/v1/nope"} {
		rec := serve(t, h, "GET", path)
		for k, v := range map[string]string{
			"Content-Security-Policy": wantCSP,
			"X-Content-Type-Options":  "nosniff",
			"Referrer-Policy":         "same-origin",
		} {
			if got := rec.Header().Get(k); got != v {
				t.Errorf("%s %s = %q, want %q", path, k, got, v)
			}
		}
	}
	rec := serve(t, h, "GET", "/assets/index-abc1.js")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("hashed asset: %d cache %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Errorf("asset content type %q", ct)
	}
	for _, path := range []string{"/", "/index.html", "/sedes"} {
		if cc := serve(t, h, "GET", path).Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s cache-control %q, want no-cache", path, cc)
		}
	}
}

func TestMissingAssetIs404NotIndex(t *testing.T) {
	h := newHandler(testFS())
	rec := serve(t, h, "GET", "/assets/gone-123.js")
	if rec.Code != 404 || strings.Contains(rec.Body.String(), "root") {
		t.Fatalf("missing asset: %d %q", rec.Code, rec.Body)
	}
}

func TestOnlyGetAndHead(t *testing.T) {
	h := newHandler(testFS())
	if rec := serve(t, h, "POST", "/usuarios"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /usuarios: %d", rec.Code)
	}
	if rec := serve(t, h, "HEAD", "/usuarios"); rec.Code != 200 {
		t.Fatalf("HEAD /usuarios: %d", rec.Code)
	}
	if rec := serve(t, h, "DELETE", "/api/v1/whatever"); rec.Code != 404 {
		t.Fatalf("DELETE unknown api: %d", rec.Code)
	}
}

func TestEmbeddedWithoutBuildServesPlaceholder(t *testing.T) {
	// A fresh clone has only dist/.gitkeep; the handler must still work.
	h := newHandler(fstest.MapFS{".gitkeep": {Data: nil}})
	rec := serve(t, h, "GET", "/")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "make web") {
		t.Fatalf("no build: %d %q", rec.Code, rec.Body)
	}
	if Handler() == nil {
		t.Fatal("Handler() is nil")
	}
}
