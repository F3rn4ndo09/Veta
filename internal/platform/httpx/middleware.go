package httpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

type ctxKey struct{}

const requestIDHeader = "X-Request-ID"

// RequestID keeps a client's X-Request-ID only when it is 1-64 characters of
// [A-Za-z0-9._-] and not the reserved "cli" (the CLI's audit marker, which no
// HTTP request may forge); otherwise it generates one. The ID is stored in
// the context and echoed in the response.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(requestIDHeader)
		if !validRequestID(id) {
			b := make([]byte, 16)
			_, _ = rand.Read(b)
			id = hex.EncodeToString(b)
		}
		w.Header().Set(requestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, id)))
	})
}

// reservedRequestID marks CLI actions in the audit log.
const reservedRequestID = "cli"

func validRequestID(id string) bool {
	if len(id) == 0 || len(id) > 64 || strings.EqualFold(id, reservedRequestID) {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// APIHeaders marks every /api/ response as not sniffable and not cacheable:
// they carry personal data (users, terceros) and must not linger in caches.
func APIHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// RequestIDFrom returns the request ID stored by RequestID, or "".
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(ctxKey{}).(string)
	return id
}

// ClientIP returns the caller's IP. X-Forwarded-For is honored only when
// RemoteAddr belongs to one of the trusted proxy networks. The result is
// always a valid IP: any unparsable hop makes the header untrustworthy and
// the peer address is returned instead.
func ClientIP(r *http.Request, trusted []*net.IPNet) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer := net.ParseIP(host)
	xff := r.Header.Get("X-Forwarded-For")
	if peer == nil || xff == "" || !isTrusted(peer, trusted) {
		return host
	}
	// Walk right to left, skipping trusted proxies; the first untrusted hop
	// is the client.
	parts := strings.Split(xff, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		ip := net.ParseIP(strings.TrimSpace(parts[i]))
		if ip == nil {
			return host
		}
		if !isTrusted(ip, trusted) {
			return ip.String()
		}
	}
	return host
}

func isTrusted(ip net.IP, trusted []*net.IPNet) bool {
	for _, n := range trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// accessLog logs one line per request and recovers from panics.
func accessLog(logger *slog.Logger, trusted []*net.IPNet, obs Observer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			r, pattern := withPatternHolder(r)
			defer func() {
				if rec := recover(); rec != nil {
					logger.Error("panic", "request_id", RequestIDFrom(r.Context()), "panic", rec)
					if obs != nil {
						obs.Panic(r.Method, *pattern, rec, debug.Stack(), RequestIDFrom(r.Context()))
					}
					sw.status = http.StatusInternalServerError
					WriteError(w, http.StatusInternalServerError, "internal", "internal error")
				}
				if obs != nil {
					obs.Request(r.Method, *pattern, sw.status, time.Since(start), RequestIDFrom(r.Context()))
				}
				logger.Info("request",
					"request_id", RequestIDFrom(r.Context()),
					"method", r.Method, "path", r.URL.Path,
					"status", sw.status, "duration_ms", time.Since(start).Milliseconds(),
					"ip", ClientIP(r, trusted))
			}()
			next.ServeHTTP(sw, r)
		})
	}
}
