package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func loadSpec(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/public/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("openapi.json is invalid: %v", err)
	}
	return doc
}

// validate checks a JSON response against the documented schema of its
// path template, method and status.
func validate(t *testing.T, doc *openapi3.T, template string, rec *httptest.ResponseRecorder) {
	t.Helper()
	item := doc.Paths.Value(template)
	if item == nil || item.Get == nil {
		t.Fatalf("%s is not documented", template)
	}
	resp := item.Get.Responses.Status(rec.Code)
	if resp == nil || resp.Value == nil {
		t.Fatalf("GET %s: status %d is not documented", template, rec.Code)
	}
	mt := resp.Value.Content.Get("application/json")
	if mt == nil || mt.Schema == nil {
		t.Fatalf("GET %s %d: no JSON schema", template, rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("GET %s: content type %q", template, ct)
	}
	var body any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("GET %s: %v", template, err)
	}
	if err := doc.ValidateSchemaJSON(mt.Schema.Value, body, openapi3.EnableJSONSchema2020()); err != nil {
		t.Fatalf("GET %s %d does not match openapi.json: %v\n%s", template, rec.Code, err, rec.Body)
	}
}

func TestRoutes_MatchOpenAPI(t *testing.T) {
	doc := loadSpec(t)
	h := newHarness(t)
	if err := h.sync(t); err != nil {
		t.Fatal(err)
	}
	sha := h.erp.snap.Products[1].Images[0].SHA256
	cases := []struct {
		path, template string
		status         int
	}{
		{"/v1/categories", "/v1/categories", 200},
		{"/v1/products", "/v1/products", 200},
		{"/v1/products?category=SOF&space=Sala&q=flavio&limit=5&offset=0", "/v1/products", 200},
		{"/v1/products?limit=101", "/v1/products", 400},
		{"/v1/products/sofa-flavio", "/v1/products/{slug}", 200},
		{"/v1/products/cama-anaia", "/v1/products/{slug}", 200},
		{"/v1/products/no-existe", "/v1/products/{slug}", 404},
		{"/v1/images/" + strings.Repeat("0", 64), "/v1/images/{sha256}", 404},
		{"/healthz", "/healthz", 200},
	}
	for _, c := range cases {
		rec := h.get(c.path)
		if rec.Code != c.status {
			t.Fatalf("GET %s: %d, want %d: %s", c.path, rec.Code, c.status, rec.Body)
		}
		validate(t, doc, c.template, rec)
		if c.status == 200 && c.template != "/healthz" && rec.Header().Get("ETag") == "" {
			t.Errorf("GET %s: no ETag", c.path)
		}
	}
	rec := h.get("/v1/images/" + sha)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" ||
		rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("image: %d %v", rec.Code, rec.Header())
	}
	if doc.Paths.Value("/v1/images/{sha256}").Get.Responses.Status(200).Value.Content.Get("image/png") == nil {
		t.Fatal("image/png is not documented")
	}

	// Every route of the mux is documented, and every documented route exists.
	var served []string
	for _, r := range publicRoutes {
		served = append(served, r.method+" "+r.path)
	}
	var documented []string
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			documented = append(documented, method+" "+path)
		}
	}
	slices.Sort(served)
	slices.Sort(documented)
	if !slices.Equal(served, documented) {
		t.Fatalf("routes %v\nopenapi %v", served, documented)
	}
}

func TestProducts_Filters(t *testing.T) {
	h := newHarness(t)
	if err := h.sync(t); err != nil {
		t.Fatal(err)
	}
	slugs := func(path string) []string {
		rec := h.get(path)
		var out struct {
			Items []struct {
				Slug string `json:"slug"`
			} `json:"items"`
			Total int `json:"total"`
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		var s []string
		for _, i := range out.Items {
			s = append(s, i.Slug)
		}
		return s
	}
	for path, want := range map[string][]string{
		"/v1/products":                   {"cama-anaia", "sofa-flavio"},
		"/v1/products?category=CAM":      {"cama-anaia"},
		"/v1/products?space=Sala":        {"sofa-flavio"},
		"/v1/products?q=SOFA":            {"sofa-flavio"},
		"/v1/products?q=habitacion":      nil,
		"/v1/products?q=sx-cam-0001":     {"cama-anaia"},
		"/v1/products?limit=1&offset=1":  {"sofa-flavio"},
		"/v1/products?offset=5":          nil,
		"/v1/products?q=cama&category=X": nil,
	} {
		if got := slugs(path); !slices.Equal(got, want) {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
	for _, bad := range []string{"limit=0", "limit=abc", "offset=-1", "q=" + strings.Repeat("a", 101)} {
		if rec := h.get("/v1/products?" + bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", bad, rec.Code)
		}
	}
}

func TestETag_NotModified(t *testing.T) {
	h := newHarness(t)
	if err := h.sync(t); err != nil {
		t.Fatal(err)
	}
	a := h.get("/v1/products").Header().Get("ETag")
	b := h.get("/v1/products?category=SOF").Header().Get("ETag")
	if a == "" || a == b {
		t.Fatalf("etags %q %q", a, b)
	}
	if rec := h.get("/v1/products", "If-None-Match", a); rec.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match: %d", rec.Code)
	}
}

func TestImages_OnlyFromSnapshot(t *testing.T) {
	h := newHarness(t)
	if err := h.sync(t); err != nil {
		t.Fatal(err)
	}
	// Stored in the ERP but not part of the snapshot.
	other := pngBytes(t, 99)
	h.erp.files[shaOf(other)] = other
	for _, p := range []string{"/v1/images/" + shaOf(other), "/v1/images/not-a-hash", "/v1/images/" + strings.Repeat("A", 64)} {
		if rec := h.get(p); rec.Code != http.StatusNotFound {
			t.Fatalf("%s: %d, want 404", p, rec.Code)
		}
	}
	if n := h.erp.fileCalls.Load(); n != 0 {
		t.Fatalf("upstream called %d times for images outside the snapshot", n)
	}
	sha := h.erp.snap.Products[1].Images[0].SHA256
	for range 3 {
		if rec := h.get("/v1/images/" + sha); rec.Code != http.StatusOK {
			t.Fatalf("image: %d", rec.Code)
		}
	}
	if n := h.erp.fileCalls.Load(); n != 1 {
		t.Fatalf("upstream called %d times, want 1 (then served from cache)", n)
	}
}

// A file whose bytes do not hash to the requested sha is not cached nor served.
func TestImages_IntegrityChecked(t *testing.T) {
	h := newHarness(t)
	if err := h.sync(t); err != nil {
		t.Fatal(err)
	}
	sha := h.erp.snap.Products[1].Images[0].SHA256
	h.erp.files[sha] = pngBytes(t, 200)
	if rec := h.get("/v1/images/" + sha); rec.Code != http.StatusBadGateway {
		t.Fatalf("tampered image: %d, want 502", rec.Code)
	}
}

func TestCORS_AllowedOriginsOnly(t *testing.T) {
	h := newHarness(t, "https://supellexhome.com")
	if err := h.sync(t); err != nil {
		t.Fatal(err)
	}
	rec := h.get("/v1/products", "Origin", "https://supellexhome.com")
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://supellexhome.com" || !strings.Contains(rec.Header().Get("Vary"), "Origin") {
		t.Fatalf("allowed origin headers: %v", rec.Header())
	}
	rec = h.get("/v1/products", "Origin", "https://evil.example")
	if v := rec.Header().Get("Access-Control-Allow-Origin"); v != "" {
		t.Fatalf("foreign origin got ACAO %q", v)
	}
	pre := httptest.NewRequest(http.MethodOptions, "/v1/products", nil)
	pre.Header.Set("Origin", "https://supellexhome.com")
	pre.Header.Set("Access-Control-Request-Method", "GET")
	out := httptest.NewRecorder()
	h.h.ServeHTTP(out, pre)
	if out.Code != http.StatusNoContent || !strings.Contains(out.Header().Get("Access-Control-Allow-Methods"), "GET") {
		t.Fatalf("preflight: %d %v", out.Code, out.Header())
	}
}

func TestMethods_ReadOnly(t *testing.T) {
	h := newHarness(t)
	if err := h.sync(t); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		rec := httptest.NewRecorder()
		h.h.ServeHTTP(rec, httptest.NewRequest(m, "/v1/products", strings.NewReader("{}")))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s: %d, want 405", m, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/v1/products", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("HEAD: %d", rec.Code)
	}
}

func TestRateLimited(t *testing.T) {
	h := newHarness(t)
	h.app.cfg.RatePerMin = 2
	h.h = h.app.handler()
	var last int
	for range 5 {
		last = h.get("/healthz").Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("after 5 requests at 2/min: %d, want 429", last)
	}
}

// The contract check must be able to fail: a price as a number, a leaked
// cost field or a quantity above 10 are rejected by openapi.json.
func TestOpenAPI_RejectsLeaks(t *testing.T) {
	doc := loadSpec(t)
	schema := doc.Paths.Value("/v1/products/{slug}").Get.Responses.Status(200).Value.Content.Get("application/json").Schema.Value
	good := `{"slug":"a","name":"A","description":"","category_code":"SOF","materials":"","dimensions":"","spaces":[],"collections":[],"item_type":"stock","lead_time_days":null,
		"variants":[{"sku":"SX-SOF-0001-01","attributes":{},"price":"10.00","currency":"COP","availability":[{"sede_code":"BAQ","in_stock":true,"quantity":10,"made_to_order":false}]}],"images":[]}`
	bad := map[string]string{
		"numeric price": strings.Replace(good, `"10.00"`, `10`, 1),
		"cost field":    strings.Replace(good, `"currency":"COP"`, `"currency":"COP","avg_cost":"1.00"`, 1),
		"quantity 37":   strings.Replace(good, `"quantity":10`, `"quantity":37`, 1),
		"servicio":      strings.Replace(good, `"item_type":"stock"`, `"item_type":"servicio"`, 1),
	}
	check := func(body string) error {
		var v any
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatal(err)
		}
		return doc.ValidateSchemaJSON(schema, v, openapi3.EnableJSONSchema2020())
	}
	if err := check(good); err != nil {
		t.Fatalf("valid product rejected: %v", err)
	}
	for name, body := range bad {
		if check(body) == nil {
			t.Errorf("%s accepted by openapi.json", name)
		}
	}
}
