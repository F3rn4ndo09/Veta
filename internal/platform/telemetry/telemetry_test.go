package telemetry_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/telemetry"
)

func TestFingerprint_NormalizesIDs(t *testing.T) {
	a := telemetry.Fingerprint("browser", "Cannot read id 4f1c2a9e-0000-4000-8000-000000000001 at row 12", "at Foo (app.js:10:5)")
	b := telemetry.Fingerprint("browser", "Cannot read id 7aa2c2ff-1111-4000-8000-000000000002 at row 99", "at Foo (app.js:10:5)")
	c := telemetry.Fingerprint("server", "Cannot read id 4f1c2a9e-0000-4000-8000-000000000001 at row 12", "at Foo (app.js:10:5)")
	if a != b || a == c || len(a) != 32 {
		t.Fatalf("a=%s b=%s c=%s", a, b, c)
	}
}

func TestErrors_UpsertCountsAndReopens(t *testing.T) {
	pool := testdb.New(t)
	rec := telemetry.NewRecorder(pool, 16)
	ctx := context.Background()
	ev := telemetry.Event{Source: "server", Message: "HTTP 500 GET /api/v1/x", Path: "GET /api/v1/x", RequestID: "r1"}
	for range 3 {
		if err := rec.WriteError(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	items, open, err := rec.Errors(ctx, "open", "")
	if err != nil || len(items) != 1 || items[0].Count != 3 || open != 1 {
		t.Fatalf("items = %+v open %d %v", items, open, err)
	}
	if err := rec.Resolve(ctx, items[0].Fingerprint); err != nil {
		t.Fatal(err)
	}
	if err := rec.Resolve(ctx, "nope"); !errors.Is(err, telemetry.ErrNotFound) {
		t.Fatalf("resolve unknown = %v", err)
	}
	if _, open, _ := rec.Errors(ctx, "open", ""); open != 0 {
		t.Fatalf("open after resolve = %d", open)
	}
	_ = rec.WriteError(ctx, ev)
	items, open, _ = rec.Errors(ctx, "open", "")
	if open != 1 || items[0].Count != 4 || items[0].ResolvedAt != nil {
		t.Fatalf("not reopened: %+v", items)
	}
}

func TestRecorder_FullBufferDoesNotBlock(t *testing.T) {
	rec := telemetry.NewRecorder(testdb.New(t), 1)
	start := time.Now()
	for range 100 {
		rec.Panic("GET", "GET /x", "boom", []byte("stack"), "r")
		rec.ClientError(uuid.New(), "TypeError", "stack", "/x")
	}
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Fatalf("took %s", d)
	}
	if rec.Dropped() < 190 {
		t.Fatalf("dropped = %d", rec.Dropped())
	}
}

func TestPerf_FlushAggregatesHourly(t *testing.T) {
	pool := testdb.New(t)
	rec := telemetry.NewRecorder(pool, 16)
	ctx := context.Background()
	rec.Request("GET", "GET /api/v1/x", 200, 50*time.Millisecond, "a")
	rec.Request("GET", "GET /api/v1/x", 200, 250*time.Millisecond, "b")
	rec.Request("GET", "GET /api/v1/x", 503, 1500*time.Millisecond, "c")
	if err := rec.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	rec.Request("GET", "GET /api/v1/x", 200, 10*time.Millisecond, "d")
	if err := rec.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	rep, err := rec.Performance(ctx, "1d")
	if err != nil || len(rep.Routes) != 1 {
		t.Fatalf("report = %+v %v", rep, err)
	}
	r := rep.Routes[0]
	if r.Count != 4 || r.Errors != 1 || r.MaxMs != 1500 || r.AvgMs != (50+250+1500+10)/4 || r.P95Ms != 1500 {
		t.Fatalf("route = %+v", r)
	}
	if len(rep.Slow) != 1 || rep.Slow[0].RequestID != "c" {
		t.Fatalf("slow = %+v", rep.Slow)
	}
	if rep.Totals.Count != 4 || rep.Totals.Slow != 1 {
		t.Fatalf("totals = %+v", rep.Totals)
	}
}

func TestP95FromHistogram(t *testing.T) {
	for _, c := range []struct {
		b    [4]int64
		max  int64
		want int64
	}{
		{[4]int64{100, 0, 0, 0}, 80, 100},
		{[4]int64{90, 10, 0, 0}, 290, 300},
		{[4]int64{50, 30, 15, 5}, 4000, 1000},
		{[4]int64{50, 30, 10, 10}, 4000, 4000},
		{[4]int64{}, 0, 0},
	} {
		if got := telemetry.P95(c.b, c.max); got != c.want {
			t.Errorf("P95(%v, %d) = %d, want %d", c.b, c.max, got, c.want)
		}
	}
}
