package httpx

import (
	"context"
	"net/http"
	"time"
)

// Observer receives one call per request (with the matched route pattern,
// never the raw URL) and one per recovered panic. Implementations must not
// block: they run on the request path.
type Observer interface {
	Request(method, pattern string, status int, d time.Duration, requestID string)
	Panic(method, pattern string, v any, stack []byte, requestID string)
}

// Option configures NewServer.
type Option func(*serverOpts)

type serverOpts struct{ observer Observer }

// WithObserver reports requests and panics to o.
func WithObserver(o Observer) Option { return func(s *serverOpts) { s.observer = o } }

type patternKey struct{}

// unmatched is reported for requests no pattern claimed.
const unmatched = "unmatched"

// RecordPattern wraps a ServeMux so the pattern it matches for a request is
// visible to the access log (which runs outside it).
func RecordPattern(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := r.Context().Value(patternKey{}).(*string); ok {
			if _, pattern := mux.Handler(r); pattern != "" {
				*p = pattern
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func withPatternHolder(r *http.Request) (*http.Request, *string) {
	p := new(string)
	*p = unmatched
	return r.WithContext(context.WithValue(r.Context(), patternKey{}, p)), p
}
