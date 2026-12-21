package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

func TestRunWorker_RecoversPanicAndReports(t *testing.T) {
	pool := testdb.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var ok, reported atomic.Int32
	jobs := []job{
		{name: "panics", every: time.Hour, run: func(context.Context) error { panic("boom") }},
		{name: "fails", every: time.Hour, run: func(context.Context) error { return errors.New("x") }},
		{name: "works", every: time.Hour, run: func(context.Context) error { ok.Add(1); return nil }},
	}
	done := make(chan struct{})
	go func() {
		runWorker(ctx, pool, jobs, 10*time.Millisecond, func(name string, err error) { reported.Add(1) })
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for ok.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done
	if ok.Load() != 1 { // every hour: runs once on the first tick only
		t.Fatalf("works ran %d times", ok.Load())
	}
	if reported.Load() != 2 {
		t.Fatalf("reported %d failures", reported.Load())
	}
}
