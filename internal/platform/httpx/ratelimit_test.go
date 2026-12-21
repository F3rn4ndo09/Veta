package httpx

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) Now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *testClock) Add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

func limitedReq(h http.Handler, path, remote, xff string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", path, nil)
	r.RemoteAddr = remote
	if xff != "" {
		r.Header.Set("X-Forwarded-For", xff)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func TestRateLimiter_PerIPBucket(t *testing.T) {
	clk := &testClock{t: time.Unix(1_000_000, 0)}
	_, proxy, _ := net.ParseCIDR("10.0.0.2/32")
	l := NewRateLimiter(10, 3, 100, []*net.IPNet{proxy}, clk.Now)
	var reports []string
	l.OnReject = func(r *http.Request, ip string) { reports = append(reports, ip) }
	h := l.Limit(func(r *http.Request) bool { return strings.HasPrefix(r.URL.Path, "/login") })(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))

	for i := 0; i < 3; i++ {
		if rec := limitedReq(h, "/login", "192.0.2.1:1", ""); rec.Code != 204 {
			t.Fatalf("burst request %d: %d", i, rec.Code)
		}
	}
	for i := 0; i < 3; i++ {
		rec := limitedReq(h, "/login", "192.0.2.1:1", "")
		if rec.Code != 429 || !strings.Contains(rec.Body.String(), `"rate_limited"`) || rec.Header().Get("Retry-After") != "6" {
			t.Fatalf("over the limit: %d %q %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
		}
	}
	if len(reports) != 1 || reports[0] != "192.0.2.1" {
		t.Fatalf("reports = %v, want one", reports)
	}
	// Unmatched paths and other IPs are not affected.
	if rec := limitedReq(h, "/other", "192.0.2.1:1", ""); rec.Code != 204 {
		t.Fatalf("unmatched path: %d", rec.Code)
	}
	if rec := limitedReq(h, "/login", "192.0.2.2:1", ""); rec.Code != 204 {
		t.Fatalf("other ip: %d", rec.Code)
	}
	// Behind the trusted proxy, the forwarded client is the key.
	for i := 0; i < 3; i++ {
		if rec := limitedReq(h, "/login", "10.0.0.2:1", "198.51.100.7"); rec.Code != 204 {
			t.Fatalf("forwarded client %d: %d", i, rec.Code)
		}
	}
	if rec := limitedReq(h, "/login", "10.0.0.2:1", "198.51.100.7"); rec.Code != 429 {
		t.Fatalf("forwarded client over the limit: %d", rec.Code)
	}
	if rec := limitedReq(h, "/login", "10.0.0.2:1", "198.51.100.8"); rec.Code != 204 {
		t.Fatalf("another client behind the same proxy has its own bucket: %d", rec.Code)
	}
	// Refill: 10/min = one token per 6 s; a new episode is reported again.
	clk.Add(6 * time.Second)
	if rec := limitedReq(h, "/login", "192.0.2.1:1", ""); rec.Code != 204 {
		t.Fatalf("after refill: %d", rec.Code)
	}
	if rec := limitedReq(h, "/login", "192.0.2.1:1", ""); rec.Code != 429 {
		t.Fatalf("refill gives one token: %d", rec.Code)
	}
	if len(reports) != 3 || reports[2] != "192.0.2.1" {
		t.Fatalf("reports = %v, want a second episode for 192.0.2.1", reports)
	}
}

func TestRateLimiter_BoundedMemory(t *testing.T) {
	clk := &testClock{t: time.Unix(1_000_000, 0)}
	l := NewRateLimiter(10, 2, 50, nil, clk.Now)
	h := l.Limit(func(*http.Request) bool { return true })(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for i := 0; i < 500; i++ {
		limitedReq(h, "/", fmt.Sprintf("10.1.%d.%d:1", i/250, i%250), "")
	}
	if n := len(l.buckets); n > 50 {
		t.Fatalf("tracked %d IPs, cap 50", n)
	}
}
