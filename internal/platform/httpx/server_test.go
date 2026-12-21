package httpx

import (
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/f3rn4ndo09/veta/internal/platform/config"
)

func TestHealthz(t *testing.T) {
	srv := NewServer(config.Config{ListenAddr: ":0"}, slog.New(slog.NewTextHandler(io.Discard, nil)), func(mux *http.ServeMux) {
		mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		})
	})
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if body := rec.Body.String(); body != `{"status":"ok"}` {
		t.Errorf("body = %q", body)
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Error("missing X-Request-ID")
	}
}

func TestRequestID_KeepsIncoming(t *testing.T) {
	var got string
	h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = RequestIDFrom(r.Context()) }))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Request-ID", "abc-123")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got != "abc-123" || rec.Header().Get("X-Request-ID") != "abc-123" {
		t.Errorf("got %q / %q", got, rec.Header().Get("X-Request-ID"))
	}
}

func TestWriteError(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, 422, "invalid", "bad input")
	if rec.Code != 422 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("code=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	var b struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || b.Error.Code != "invalid" || b.Error.Message != "bad input" {
		t.Errorf("body = %s (%v)", rec.Body, err)
	}
}

func TestPanicRecovered(t *testing.T) {
	srv := NewServer(config.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), func(mux *http.ServeMux) {
		mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("x") })
	})
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest("GET", "/boom", nil))
	if rec.Code != 500 {
		t.Errorf("status = %d", rec.Code)
	}
}

func mustCIDRs(t *testing.T, cidrs ...string) []*net.IPNet {
	t.Helper()
	var out []*net.IPNet
	for _, c := range cidrs {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

func TestClientIP(t *testing.T) {
	trusted := mustCIDRs(t, "10.0.0.0/8", "192.168.1.0/24")
	cases := []struct{ name, remote, xff, want string }{
		{"untrusted peer ignores xff", "203.0.113.9:1234", "1.2.3.4", "203.0.113.9"},
		{"trusted proxy, client first", "10.1.2.3:80", "198.51.100.7, 10.1.2.3", "198.51.100.7"},
		{"no xff", "10.1.2.3:80", "", "10.1.2.3"},
		{"second trusted range", "192.168.1.5:80", "198.51.100.8", "198.51.100.8"},
		{"forged leftmost entry", "10.1.2.3:80", "6.6.6.6, 198.51.100.7", "198.51.100.7"},
		{"multi-hop trusted chain", "10.1.2.3:80", "198.51.100.7, 10.9.9.9, 192.168.1.7", "198.51.100.7"},
		{"malformed xff falls back to peer", "10.1.2.3:80", "not-an-ip", "10.1.2.3"},
		{"malformed hop after valid client", "10.1.2.3:80", "198.51.100.7, garbage", "10.1.2.3"},
		{"all hops trusted", "10.1.2.3:80", "10.4.4.4", "10.1.2.3"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := ClientIP(r, trusted); got != c.want {
			t.Errorf("%s: ClientIP(%s, %q) = %q, want %q", c.name, c.remote, c.xff, got, c.want)
		}
	}
}

func TestClientIP_NoTrustedProxies(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.1.2.3:80"
	r.Header.Set("X-Forwarded-For", "6.6.6.6")
	if got := ClientIP(r, nil); got != "10.1.2.3" {
		t.Errorf("got %q", got)
	}
}
