package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestID_RejectsUnsafeOrReservedIDs(t *testing.T) {
	for _, in := range []string{
		"cli", "CLI", "Cli",
		strings.Repeat("a", 65),
		"con espacio", "a/b", "x;y", "<script>", "ñandú",
	} {
		var got string
		h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = RequestIDFrom(r.Context()) }))
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Request-ID", in)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got == in || len(got) != 32 || rec.Header().Get("X-Request-ID") != got {
			t.Errorf("incoming %q: got %q", in, got)
		}
	}
	for _, ok := range []string{"a", "abc-123", "A.b_c-9", strings.Repeat("z", 64), "clinic"} {
		var got string
		h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = RequestIDFrom(r.Context()) }))
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Request-ID", ok)
		h.ServeHTTP(httptest.NewRecorder(), req)
		if got != ok {
			t.Errorf("valid %q replaced by %q", ok, got)
		}
	}
}
