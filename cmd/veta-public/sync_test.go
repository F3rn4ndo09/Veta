package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/f3rn4ndo09/veta/internal/storefront/pubapi"
)

const testToken = "vt_test"

func pngBytes(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Pix[0], img.Pix[3] = shade, 255
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func shaOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func lead(d int) *int { return &d }

// testSnapshot has a stock sofa with an image and a made-to-order bed.
func testSnapshot(img string) pubapi.Snapshot {
	parent := "SOF"
	return pubapi.Snapshot{
		GeneratedAt: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC),
		Categories: []pubapi.PubCategory{
			{Code: "SOF", Name: "Sofás", Position: 2},
			{Code: "SFC", Name: "Sofás cama", Position: 1, ParentCode: &parent},
			{Code: "CAM", Name: "Camas", Position: 10},
		},
		Products: []pubapi.PubProduct{
			{
				Slug: "cama-anaia", Name: "Cama Anaia", Description: "Cama.", CategoryCode: "CAM",
				Spaces: []string{"Habitación"}, Collections: []string{}, ItemType: "bajo_pedido", LeadTimeDays: lead(30),
				Variants: []pubapi.PubVariant{{SKU: "SX-CAM-0001-01", Attributes: map[string]string{"Medidas": "160x190"}, Price: "4290000.00", Currency: "COP",
					Availability: []pubapi.Availability{{SedeCode: "BAQ", MadeToOrder: true}, {SedeCode: "BOG", MadeToOrder: true}}}},
				Images: []pubapi.PubImage{},
			},
			{
				Slug: "sofa-flavio", Name: "Sofá Flavio", Description: "Uno.\n\nDos.", CategoryCode: "SOF",
				Materials: "Roble", Spaces: []string{"Sala", "Sala TV y estudio"}, Collections: []string{"wanderlust"}, ItemType: "stock",
				Variants: []pubapi.PubVariant{{SKU: "SX-SOF-0001-01", Attributes: map[string]string{"Medidas": "200 cm", "Color": "Arena"}, Price: "3190000.00", Currency: "COP",
					Availability: []pubapi.Availability{{SedeCode: "BAQ", InStock: true, Quantity: 10}, {SedeCode: "BOG"}}}},
				Images: []pubapi.PubImage{{SHA256: img, Width: 1, Height: 1, Alt: "Sofá Flavio"}},
			},
		},
	}
}

// fakeERP stands in for the ERP's internal routes and counts calls.
type fakeERP struct {
	mu        sync.Mutex
	snap      pubapi.Snapshot
	status    int // non-zero forces this status on /catalog
	files     map[string][]byte
	catalogs  atomic.Int32
	fileCalls atomic.Int32
}

func (f *fakeERP) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/internal/v1/catalog", func(w http.ResponseWriter, r *http.Request) {
		f.catalogs.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.mu.Lock()
		snap, status := f.snap, f.status
		f.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		etag, err := pubapi.ETag(snap)
		if err != nil {
			t.Error(err)
		}
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_ = json.NewEncoder(w).Encode(snap)
	})
	mux.HandleFunc("GET /api/internal/v1/files/{sha}", func(w http.ResponseWriter, r *http.Request) {
		f.fileCalls.Add(1)
		b, ok := f.files[r.PathValue("sha")]
		if !ok || r.Header.Get("Authorization") != "Bearer "+testToken {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(b)
	})
	return mux
}

func (f *fakeERP) set(snap pubapi.Snapshot, status int) {
	f.mu.Lock()
	f.snap, f.status = snap, status
	f.mu.Unlock()
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }

func (c *clock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

type harness struct {
	erp   *fakeERP
	clock *clock
	app   *app
	h     http.Handler
}

func newHarness(t *testing.T, origins ...string) harness {
	t.Helper()
	img := pngBytes(t, 7)
	erp := &fakeERP{snap: testSnapshot(shaOf(img)), files: map[string][]byte{shaOf(img): img}}
	srv := httptest.NewServer(erp.handler(t))
	t.Cleanup(srv.Close)
	c := &clock{t: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	a, err := newApp(appConfig{
		Upstream: srv.URL, Token: testToken, CacheDir: t.TempDir(), AllowedOrigins: origins,
		RatePerMin: 10_000, Client: srv.Client(), Now: c.now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return harness{erp: erp, clock: c, app: a, h: a.handler()}
}

func (h harness) get(path string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

func (h harness) sync(t *testing.T) error {
	t.Helper()
	return h.app.syncOnce(context.Background())
}

type health struct {
	Status      string `json:"status"`
	HasSnapshot bool   `json:"has_snapshot"`
	Stale       bool   `json:"stale"`
	Products    int    `json:"products"`
}

func (h harness) health(t *testing.T) health {
	t.Helper()
	rec := h.get("/healthz")
	var out health
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("healthz: %d %s", rec.Code, rec.Body)
	}
	return out
}

func TestSync_ServesStaleWhenUpstreamDown(t *testing.T) {
	h := newHarness(t)
	if err := h.sync(t); err != nil {
		t.Fatal(err)
	}
	if rec := h.get("/v1/products"); rec.Code != http.StatusOK {
		t.Fatalf("products: %d", rec.Code)
	}
	// Unchanged upstream: a 304 renews freshness without a new body.
	if err := h.sync(t); err != nil {
		t.Fatal(err)
	}
	h.erp.set(h.erp.snap, http.StatusInternalServerError)
	h.clock.add(10 * time.Minute)
	if err := h.sync(t); err == nil {
		t.Fatal("sync against a failing upstream reported no error")
	}
	if rec := h.get("/v1/products"); rec.Code != http.StatusOK {
		t.Fatalf("products while upstream down: %d", rec.Code)
	}
	if hl := h.health(t); hl.Stale || !hl.HasSnapshot {
		t.Fatalf("after 10 min: %+v, want fresh", hl)
	}
	h.clock.add(6 * time.Minute)
	if hl := h.health(t); !hl.Stale || hl.Status != "degraded" || hl.Products != 2 {
		t.Fatalf("after 16 min: %+v, want stale", hl)
	}
	if rec := h.get("/v1/products/sofa-flavio"); rec.Code != http.StatusOK {
		t.Fatalf("stale product: %d", rec.Code)
	}
}

func TestSync_NoSnapshot503(t *testing.T) {
	h := newHarness(t)
	h.erp.set(h.erp.snap, http.StatusBadGateway)
	_ = h.sync(t)
	for _, p := range []string{"/v1/categories", "/v1/products", "/v1/products/sofa-flavio"} {
		rec := h.get(p)
		if rec.Code != http.StatusServiceUnavailable || !bytes.Contains(rec.Body.Bytes(), []byte(`"catalog_unavailable"`)) {
			t.Fatalf("%s: %d %s", p, rec.Code, rec.Body)
		}
	}
	if hl := h.health(t); hl.HasSnapshot || hl.Status != "degraded" {
		t.Fatalf("health = %+v", hl)
	}
}

// A restart without the ERP serves the snapshot saved on disk.
func TestSync_RestartUsesDiskCache(t *testing.T) {
	h := newHarness(t)
	if err := h.sync(t); err != nil {
		t.Fatal(err)
	}
	h.erp.set(h.erp.snap, http.StatusInternalServerError)
	again, err := newApp(appConfig{
		Upstream: h.app.cfg.Upstream, Token: testToken, CacheDir: h.app.cfg.CacheDir,
		RatePerMin: 10_000, Client: h.app.cfg.Client, Now: h.clock.now,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	again.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/products/cama-anaia", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("after restart: %d", rec.Code)
	}
}

func TestUnpublishedDisappears(t *testing.T) {
	h := newHarness(t)
	if err := h.sync(t); err != nil {
		t.Fatal(err)
	}
	sha := h.erp.snap.Products[1].Images[0].SHA256
	if rec := h.get("/v1/images/" + sha); rec.Code != http.StatusOK {
		t.Fatalf("image before: %d", rec.Code)
	}
	next := testSnapshot(sha)
	next.Products = next.Products[:1] // sofa-flavio unpublished
	h.erp.set(next, 0)
	if err := h.sync(t); err != nil {
		t.Fatal(err)
	}
	if rec := h.get("/v1/products/sofa-flavio"); rec.Code != http.StatusNotFound {
		t.Fatalf("unpublished product: %d, want 404", rec.Code)
	}
	if rec := h.get("/v1/products"); bytes.Contains(rec.Body.Bytes(), []byte("sofa-flavio")) {
		t.Fatalf("unpublished product listed: %s", rec.Body)
	}
	// Its image is still on disk, but no longer served.
	if rec := h.get("/v1/images/" + sha); rec.Code != http.StatusNotFound {
		t.Fatalf("image of an unpublished product: %d, want 404", rec.Code)
	}
}
