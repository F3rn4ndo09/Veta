package telemetry

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func open(string) func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler { return h }
}

func TestClientErrors_RateLimitedPerUser(t *testing.T) {
	rec := NewRecorder(nil, 100)
	user := uuid.New()
	mux := http.NewServeMux()
	NewHandler(rec, func(*http.Request) (uuid.UUID, bool) { return user, true }).Register(mux, open)
	codes := map[int]int{}
	for range clientPerMin + 5 {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/v1/telemetry/client-errors", strings.NewReader(`{"message":"boom","stack":"at x","path":"/inicio"}`))
		mux.ServeHTTP(w, r)
		codes[w.Code]++
	}
	if codes[http.StatusAccepted] != clientPerMin || codes[http.StatusTooManyRequests] != 5 {
		t.Fatalf("codes = %v", codes)
	}
	if got := len(rec.events); got != clientPerMin {
		t.Fatalf("queued = %d, want %d", got, clientPerMin)
	}
}

func TestClientErrors_RejectsOversizedAndEmpty(t *testing.T) {
	rec := NewRecorder(nil, 10)
	mux := http.NewServeMux()
	NewHandler(rec, func(*http.Request) (uuid.UUID, bool) { return uuid.New(), true }).Register(mux, open)
	for body, want := range map[string]int{
		`{"message":"` + strings.Repeat("x", 9<<10) + `"}`: http.StatusBadRequest,
		`{"message":"  "}`: http.StatusUnprocessableEntity,
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/telemetry/client-errors", strings.NewReader(body)))
		if w.Code != want {
			t.Errorf("len %d: code = %d, want %d", len(body), w.Code, want)
		}
	}
}

func TestPerformance_RejectsUnknownPeriod(t *testing.T) {
	mux := http.NewServeMux()
	NewHandler(NewRecorder(nil, 1), nil).Register(mux, open)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/telemetry/performance?period=2y", nil))
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("code = %d", w.Code)
	}
}
