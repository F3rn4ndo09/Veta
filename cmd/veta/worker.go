package main

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// workerLockKey is the advisory lock that keeps a single worker active if
// several veta processes ever share the database.
const workerLockKey = 7240401

// job is a periodic background task.
type job struct {
	name  string
	every time.Duration
	run   func(context.Context) error
}

// runWorker runs each job on the first tick and then every job.every,
// checking every tick, until ctx ends. A failing or panicking job is
// reported and does not stop the others.
func runWorker(ctx context.Context, pool *pgxpool.Pool, jobs []job, tick time.Duration, report func(name string, err error)) {
	last := make([]time.Time, len(jobs))
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		conn, err := pool.Acquire(ctx)
		if err != nil {
			if ctx.Err() == nil {
				report("worker", fmt.Errorf("acquire: %w", err))
			}
			continue
		}
		var locked bool
		if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, workerLockKey).Scan(&locked); err != nil || !locked {
			conn.Release()
			continue
		}
		now := time.Now()
		for i, j := range jobs {
			if !last[i].IsZero() && now.Sub(last[i]) < j.every {
				continue
			}
			last[i] = now
			if err := runJob(ctx, j); err != nil && ctx.Err() == nil {
				report(j.name, err)
			}
		}
		_, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, workerLockKey)
		conn.Release()
	}
}

func runJob(ctx context.Context, j job) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v\n%s", r, debug.Stack())
		}
	}()
	return j.run(ctx)
}

// logReport is the default failure reporter.
func logReport(name string, err error) {
	slog.Error("background job failed", "job", name, "err", err)
}
