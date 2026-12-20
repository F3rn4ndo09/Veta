package httpx

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const msgRateLimited = "Demasiados intentos. Espere un momento e intente de nuevo."

// RateLimiter is an in-memory token bucket per client IP (see ClientIP). The
// number of tracked IPs is bounded: idle (refilled) buckets are evicted
// first, then arbitrary ones. State is per process and lost on restart.
type RateLimiter struct {
	mu      sync.Mutex
	rate    float64 // tokens per second
	burst   float64
	max     int
	buckets map[string]*bucket
	trusted []*net.IPNet
	now     func() time.Time
	// OnReject, when set, is called for the first rejection of an IP after it
	// was last allowed, so a sustained flood is reported once, not per request.
	OnReject func(r *http.Request, ip string)
}

type bucket struct {
	tokens   float64
	last     time.Time
	reported bool
}

// NewRateLimiter allows perMinute requests per IP on average with bursts of
// up to burst, tracking at most maxIPs addresses. A nil clock means time.Now.
func NewRateLimiter(perMinute, burst, maxIPs int, trusted []*net.IPNet, clock func() time.Time) *RateLimiter {
	if clock == nil {
		clock = time.Now
	}
	return &RateLimiter{
		rate: float64(perMinute) / 60, burst: float64(max(burst, 1)), max: max(maxIPs, 1),
		buckets: map[string]*bucket{}, trusted: trusted, now: clock,
	}
}

// allow takes a token for ip. When none is left it returns the wait until the
// next one and whether this is the first rejection to report.
func (l *RateLimiter) allow(ip string) (ok bool, wait time.Duration, report bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.buckets[ip]
	if b == nil {
		l.evict(now)
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[ip] = b
	}
	if el := now.Sub(b.last).Seconds(); el > 0 {
		b.tokens = math.Min(l.burst, b.tokens+el*l.rate)
	}
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		b.reported = false
		return true, 0, false
	}
	wait = time.Duration((1 - b.tokens) / l.rate * float64(time.Second))
	report = !b.reported
	b.reported = true
	return false, wait, report
}

// evict makes room for one more bucket. Called with mu held.
func (l *RateLimiter) evict(now time.Time) {
	if len(l.buckets) < l.max {
		return
	}
	full := time.Duration(l.burst / l.rate * float64(time.Second))
	for ip, b := range l.buckets {
		if now.Sub(b.last) >= full {
			delete(l.buckets, ip)
		}
	}
	for ip := range l.buckets {
		if len(l.buckets) < l.max {
			break
		}
		delete(l.buckets, ip)
	}
}

// Limit applies the limiter to the requests for which match is true and
// answers the rest of them 429 rate_limited with a Retry-After header.
func (l *RateLimiter) Limit(match func(*http.Request) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !match(r) {
				next.ServeHTTP(w, r)
				return
			}
			ip := ClientIP(r, l.trusted)
			ok, wait, report := l.allow(ip)
			if ok {
				next.ServeHTTP(w, r)
				return
			}
			if report && l.OnReject != nil {
				l.OnReject(r, ip)
			}
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			WriteError(w, http.StatusTooManyRequests, "rate_limited", msgRateLimited)
		})
	}
}
