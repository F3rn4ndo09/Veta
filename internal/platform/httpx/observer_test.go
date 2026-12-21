package httpx

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/f3rn4ndo09/veta/internal/platform/config"
)

type fakeObserver struct {
	mu       sync.Mutex
	patterns []string
	statuses []int
	panics   int
}

func (f *fakeObserver) Request(method, pattern string, status int, d time.Duration, requestID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.patterns = append(f.patterns, pattern)
	f.statuses = append(f.statuses, status)
}

func (f *fakeObserver) Panic(method, pattern string, v any, stack []byte, requestID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.panics++
}

func TestAccessLog_ReportsPatternAndPanic(t *testing.T) {
	obs := &fakeObserver{}
	inner := http.NewServeMux()
	inner.HandleFunc("GET /api/v1/things/{id}", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	inner.HandleFunc("GET /boom", func(w http.ResponseWriter, r *http.Request) { panic("boom") })
	srv := NewServer(config.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), func(mux *http.ServeMux) {
		mux.Handle("/", RecordPattern(inner))
	}, WithObserver(obs))
	for _, p := range []string{"/api/v1/things/42", "/boom", "/nope"} {
		srv.Handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", p, nil))
	}
	want := []string{"GET /api/v1/things/{id}", "GET /boom", "unmatched"}
	for i, w := range want {
		if obs.patterns[i] != w {
			t.Errorf("pattern %d = %q, want %q", i, obs.patterns[i], w)
		}
	}
	if obs.statuses[0] != http.StatusTeapot || obs.statuses[1] != 500 || obs.panics != 1 {
		t.Fatalf("statuses %v panics %d", obs.statuses, obs.panics)
	}
}
