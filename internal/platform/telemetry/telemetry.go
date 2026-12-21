// Package telemetry records system errors (server panics and 5xx, browser
// errors, background job failures) grouped by fingerprint, and route
// performance aggregated per hour. Recording never blocks a request: errors
// go through a bounded channel (dropped when full) and performance is kept
// in memory until the worker flushes it.
package telemetry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
)

// ErrNotFound is returned for an unknown fingerprint.
var ErrNotFound = errors.New("telemetry: not found")

// SlowThreshold marks a request as slow.
const SlowThreshold = time.Second

// maxSlowPerDay bounds the stored slow requests.
const maxSlowPerDay = 500

// Event is an error to record.
type Event struct {
	Source    string // server, browser or worker
	Message   string
	Detail    string // stack trace
	Path      string // route pattern or browser path
	RequestID string
	UserID    *uuid.UUID
}

var (
	reUUID   = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	reHex    = regexp.MustCompile(`\b[0-9a-fA-F]{12,}\b`)
	reDigits = regexp.MustCompile(`\d+`)
)

func normalize(s string) string {
	s = reUUID.ReplaceAllString(s, "#")
	s = reHex.ReplaceAllString(s, "#")
	return reDigits.ReplaceAllString(s, "#")
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// Fingerprint groups errors of the same kind: ids and numbers are ignored.
func Fingerprint(source, msg, stackOrPath string) string {
	h := sha256.Sum256([]byte(source + "\x00" + normalize(msg) + "\x00" + normalize(firstLine(stackOrPath))))
	return hex.EncodeToString(h[:16])
}

func clip(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

type routeKey struct {
	hour            time.Time
	method, pattern string
}

type routeAgg struct {
	count, totalMs, maxMs, errors int64
	b                             [4]int64
}

type slowReq struct {
	at              time.Time
	method, pattern string
	ms              int64
	status          int
	requestID       string
}

// Recorder implements httpx.Observer and stores telemetry.
type Recorder struct {
	pool    *pgxpool.Pool
	events  chan Event
	dropped atomic.Int64

	mu       sync.Mutex
	routes   map[routeKey]*routeAgg
	slow     []slowReq
	slowDay  string
	slowSeen int
}

// NewRecorder returns a recorder with an error buffer of size buf.
func NewRecorder(pool *pgxpool.Pool, buf int) *Recorder {
	return &Recorder{pool: pool, events: make(chan Event, buf), routes: map[routeKey]*routeAgg{}}
}

// Run writes queued errors until ctx ends.
func (r *Recorder) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-r.events:
			if err := r.WriteError(ctx, ev); err != nil && ctx.Err() == nil {
				slog.Error("telemetry: write error failed", "err", err)
			}
		}
	}
}

// Dropped counts errors discarded because the buffer was full.
func (r *Recorder) Dropped() int64 { return r.dropped.Load() }

func (r *Recorder) enqueue(ev Event) {
	select {
	case r.events <- ev:
	default:
		if r.dropped.Add(1)%100 == 1 {
			slog.Warn("telemetry: error buffer full, dropping", "dropped", r.dropped.Load())
		}
	}
}

// Request aggregates one request; 5xx responses are also recorded as errors.
func (r *Recorder) Request(method, pattern string, status int, d time.Duration, requestID string) {
	ms := d.Milliseconds()
	now := time.Now().UTC()
	k := routeKey{hour: now.Truncate(time.Hour), method: method, pattern: pattern}
	r.mu.Lock()
	a := r.routes[k]
	if a == nil {
		a = &routeAgg{}
		r.routes[k] = a
	}
	a.count++
	a.totalMs += ms
	a.maxMs = max(a.maxMs, ms)
	if status >= 500 {
		a.errors++
	}
	switch {
	case ms <= 100:
		a.b[0]++
	case ms <= 300:
		a.b[1]++
	case ms <= 1000:
		a.b[2]++
	default:
		a.b[3]++
	}
	if d > SlowThreshold {
		day := now.Format(time.DateOnly)
		if day != r.slowDay {
			r.slowDay, r.slowSeen = day, 0
		}
		if r.slowSeen < maxSlowPerDay {
			r.slowSeen++
			r.slow = append(r.slow, slowReq{at: now, method: method, pattern: pattern, ms: ms, status: status, requestID: requestID})
		}
	}
	r.mu.Unlock()
	if status >= 500 {
		r.enqueue(Event{Source: "server", Message: fmt.Sprintf("HTTP %d en %s", status, pattern), Path: pattern, RequestID: requestID})
	}
}

// Panic records a recovered panic.
func (r *Recorder) Panic(method, pattern string, v any, stack []byte, requestID string) {
	r.enqueue(Event{Source: "server", Message: fmt.Sprintf("panic: %v", v), Detail: string(stack), Path: pattern, RequestID: requestID})
}

// ClientError records a browser error reported by a signed-in user.
func (r *Recorder) ClientError(user uuid.UUID, msg, stack, path string) {
	r.enqueue(Event{Source: "browser", Message: msg, Detail: stack, Path: path, UserID: &user})
}

// Report records a background job failure (worker report function).
func (r *Recorder) Report(job string, err error) {
	slog.Error("background job failed", "job", job, "err", err)
	r.enqueue(Event{Source: "worker", Message: job + ": " + firstLine(err.Error()), Detail: err.Error(), Path: job})
}

// WriteError upserts ev: a known fingerprint counts up and reopens if it
// was resolved.
func (r *Recorder) WriteError(ctx context.Context, ev Event) error {
	msg := clip(strings.TrimSpace(ev.Message), 500)
	if msg == "" {
		msg = "(sin mensaje)"
	}
	key := ev.Detail
	if ev.Source != "browser" || key == "" {
		key = ev.Path
	}
	fp := Fingerprint(ev.Source, msg, key)
	_, err := r.pool.Exec(ctx, `
		INSERT INTO system_errors (fingerprint, source, message, detail, path, last_request_id, last_user_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (fingerprint) DO UPDATE SET
			count = system_errors.count + 1, last_seen = now(), message = EXCLUDED.message,
			detail = EXCLUDED.detail, path = EXCLUDED.path, last_request_id = EXCLUDED.last_request_id,
			last_user_id = EXCLUDED.last_user_id, resolved_at = NULL, resolved_by = NULL`,
		fp, ev.Source, msg, clip(ev.Detail, 4000), clip(ev.Path, 300), clip(ev.RequestID, 64), ev.UserID)
	if err != nil {
		return fmt.Errorf("telemetry: upsert error: %w", err)
	}
	return nil
}

// ErrorItem is a grouped error.
type ErrorItem struct {
	Fingerprint   string     `json:"fingerprint"`
	Source        string     `json:"source"`
	Message       string     `json:"message"`
	Detail        string     `json:"detail"`
	Path          string     `json:"path"`
	FirstSeen     time.Time  `json:"first_seen"`
	LastSeen      time.Time  `json:"last_seen"`
	Count         int64      `json:"count"`
	LastRequestID string     `json:"last_request_id"`
	ResolvedAt    *time.Time `json:"resolved_at"`
}

// Errors lists errors by status ("open" or "resolved") and optional source,
// with the number of open errors.
func (r *Recorder) Errors(ctx context.Context, status, source string) ([]ErrorItem, int, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT fingerprint, source, message, detail, path, first_seen, last_seen, count, last_request_id, resolved_at
		FROM system_errors
		WHERE ((resolved_at IS NULL) = ($1 <> 'resolved')) AND ($2 = '' OR source = $2)
		ORDER BY last_seen DESC LIMIT 200`, status, source)
	if err != nil {
		return nil, 0, fmt.Errorf("telemetry: errors: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ErrorItem, error) {
		var e ErrorItem
		return e, row.Scan(&e.Fingerprint, &e.Source, &e.Message, &e.Detail, &e.Path, &e.FirstSeen, &e.LastSeen, &e.Count, &e.LastRequestID, &e.ResolvedAt)
	})
	if err != nil {
		return nil, 0, fmt.Errorf("telemetry: errors scan: %w", err)
	}
	var open int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM system_errors WHERE resolved_at IS NULL`).Scan(&open); err != nil {
		return nil, 0, fmt.Errorf("telemetry: open count: %w", err)
	}
	if items == nil {
		items = []ErrorItem{}
	}
	return items, open, nil
}

// Resolve marks an error as resolved, auditing it.
func (r *Recorder) Resolve(ctx context.Context, fingerprint string) error {
	return db.InTx(ctx, r.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE system_errors SET resolved_at = now(), resolved_by = $2 WHERE fingerprint = $1 AND resolved_at IS NULL`,
			fingerprint, audit.ActorFrom(ctx).UserID)
		if err != nil {
			return fmt.Errorf("telemetry: resolve: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "telemetry.error_resolved", Entity: "system_error", EntityID: fingerprint})
	})
}

// Flush writes the in-memory aggregates and slow requests.
func (r *Recorder) Flush(ctx context.Context) error {
	r.mu.Lock()
	routes, slow := r.routes, r.slow
	r.routes, r.slow = map[routeKey]*routeAgg{}, nil
	r.mu.Unlock()
	if len(routes) == 0 && len(slow) == 0 {
		return nil
	}
	err := db.InTx(ctx, r.pool, func(tx pgx.Tx) error {
		for k, a := range routes {
			if _, err := tx.Exec(ctx, `
				INSERT INTO perf_route_hourly (hour, method, pattern, count, total_ms, max_ms, errors, b100, b300, b1000, bslow)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
				ON CONFLICT (hour, method, pattern) DO UPDATE SET
					count = perf_route_hourly.count + EXCLUDED.count, total_ms = perf_route_hourly.total_ms + EXCLUDED.total_ms,
					max_ms = greatest(perf_route_hourly.max_ms, EXCLUDED.max_ms), errors = perf_route_hourly.errors + EXCLUDED.errors,
					b100 = perf_route_hourly.b100 + EXCLUDED.b100, b300 = perf_route_hourly.b300 + EXCLUDED.b300,
					b1000 = perf_route_hourly.b1000 + EXCLUDED.b1000, bslow = perf_route_hourly.bslow + EXCLUDED.bslow`,
				k.hour, k.method, clip(k.pattern, 300), a.count, a.totalMs, a.maxMs, a.errors, a.b[0], a.b[1], a.b[2], a.b[3]); err != nil {
				return fmt.Errorf("telemetry: flush route: %w", err)
			}
		}
		for _, s := range slow {
			if _, err := tx.Exec(ctx, `INSERT INTO perf_slow_requests (at, method, pattern, ms, status, request_id) VALUES ($1, $2, $3, $4, $5, $6)`,
				s.at, s.method, clip(s.pattern, 300), s.ms, s.status, clip(s.requestID, 64)); err != nil {
				return fmt.Errorf("telemetry: flush slow: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		// Put the data back so the next flush retries it.
		r.mu.Lock()
		for k, a := range routes {
			if cur := r.routes[k]; cur != nil {
				cur.count += a.count
				cur.totalMs += a.totalMs
				cur.maxMs = max(cur.maxMs, a.maxMs)
				cur.errors += a.errors
				for i := range cur.b {
					cur.b[i] += a.b[i]
				}
			} else {
				r.routes[k] = a
			}
		}
		r.slow = append(slow, r.slow...)
		r.mu.Unlock()
	}
	return err
}

// Purge deletes performance data older than before.
func (r *Recorder) Purge(ctx context.Context, before time.Time) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM perf_route_hourly WHERE hour < $1`, before); err != nil {
		return fmt.Errorf("telemetry: purge routes: %w", err)
	}
	if _, err := r.pool.Exec(ctx, `DELETE FROM perf_slow_requests WHERE at < $1`, before); err != nil {
		return fmt.Errorf("telemetry: purge slow: %w", err)
	}
	return nil
}

// P95 estimates the 95th percentile from the ≤100/≤300/≤1000/>1000 ms
// histogram: the upper bound of the bucket holding it (max for the last).
func P95(b [4]int64, maxMs int64) int64 {
	total := b[0] + b[1] + b[2] + b[3]
	if total == 0 {
		return 0
	}
	need := (total*95 + 99) / 100
	bounds := [3]int64{100, 300, 1000}
	var cum int64
	for i, n := range b {
		cum += n
		if cum >= need {
			if i < 3 {
				return bounds[i]
			}
			return maxMs
		}
	}
	return maxMs
}

// RouteStat is the performance of one route over a period.
type RouteStat struct {
	Method  string `json:"method"`
	Pattern string `json:"pattern"`
	Count   int64  `json:"count"`
	AvgMs   int64  `json:"avg_ms"`
	P95Ms   int64  `json:"p95_ms"`
	MaxMs   int64  `json:"max_ms"`
	Errors  int64  `json:"errors"`
	Slow    int64  `json:"slow"`
}

// SlowRequest is one slow request.
type SlowRequest struct {
	At        time.Time `json:"at"`
	Method    string    `json:"method"`
	Pattern   string    `json:"pattern"`
	Ms        int64     `json:"ms"`
	Status    int       `json:"status"`
	RequestID string    `json:"request_id"`
}

// Report is the performance of a period.
type Report struct {
	Period string `json:"period"`
	Totals struct {
		Count  int64 `json:"count"`
		AvgMs  int64 `json:"avg_ms"`
		Slow   int64 `json:"slow"`
		Errors int64 `json:"errors"`
	} `json:"totals"`
	Routes []RouteStat   `json:"routes"`
	Slow   []SlowRequest `json:"slow"`
}

// Periods maps the accepted period names to their length.
var Periods = map[string]time.Duration{"1d": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}

// Performance reports a period ("1d", "7d" or "30d").
func (r *Recorder) Performance(ctx context.Context, period string) (Report, error) {
	rep := Report{Period: period, Routes: []RouteStat{}, Slow: []SlowRequest{}}
	d, ok := Periods[period]
	if !ok {
		return rep, fmt.Errorf("telemetry: unknown period %q", period)
	}
	since := time.Now().UTC().Add(-d).Truncate(time.Hour)
	rows, err := r.pool.Query(ctx, `
		SELECT method, pattern, sum(count), sum(total_ms), max(max_ms), sum(errors), sum(b100), sum(b300), sum(b1000), sum(bslow)
		FROM perf_route_hourly WHERE hour >= $1 GROUP BY method, pattern ORDER BY sum(total_ms) DESC LIMIT 200`, since)
	if err != nil {
		return rep, fmt.Errorf("telemetry: performance: %w", err)
	}
	var totalMs int64
	for rows.Next() {
		var s RouteStat
		var total int64
		var b [4]int64
		if err := rows.Scan(&s.Method, &s.Pattern, &s.Count, &total, &s.MaxMs, &s.Errors, &b[0], &b[1], &b[2], &b[3]); err != nil {
			return rep, fmt.Errorf("telemetry: performance scan: %w", err)
		}
		if s.Count > 0 {
			s.AvgMs = total / s.Count
		}
		s.P95Ms, s.Slow = P95(b, s.MaxMs), b[3]
		rep.Routes = append(rep.Routes, s)
		rep.Totals.Count += s.Count
		rep.Totals.Errors += s.Errors
		rep.Totals.Slow += s.Slow
		totalMs += total
	}
	if err := rows.Err(); err != nil {
		return rep, err
	}
	if rep.Totals.Count > 0 {
		rep.Totals.AvgMs = totalMs / rep.Totals.Count
	}
	rows, err = r.pool.Query(ctx, `SELECT at, method, pattern, ms, status, request_id FROM perf_slow_requests
		WHERE at >= $1 ORDER BY at DESC LIMIT 50`, since)
	if err != nil {
		return rep, fmt.Errorf("telemetry: slow: %w", err)
	}
	slow, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (SlowRequest, error) {
		var s SlowRequest
		return s, row.Scan(&s.At, &s.Method, &s.Pattern, &s.Ms, &s.Status, &s.RequestID)
	})
	if err != nil {
		return rep, fmt.Errorf("telemetry: slow scan: %w", err)
	}
	if slow != nil {
		rep.Slow = slow
	}
	return rep, nil
}
