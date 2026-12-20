package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/f3rn4ndo09/veta/internal/storefront/pubapi"
)

const (
	// staleAfter is how old the last good contact with the ERP may be before
	// /healthz reports the snapshot as stale.
	staleAfter = 15 * time.Minute
	// maxSnapshotBytes bounds what is read from the ERP.
	maxSnapshotBytes = 64 << 20
	snapshotFile     = "snapshot.json"
)

// appConfig is the service configuration (see loadConfig).
type appConfig struct {
	Upstream       string
	Token          string
	CacheDir       string
	Listen         string
	AllowedOrigins []string
	TrustedProxies []*net.IPNet
	RatePerMin     int
	Client         *http.Client
	Now            func() time.Time
}

// catalogState is one snapshot with its indexes.
type catalogState struct {
	snap   pubapi.Snapshot
	etag   string
	bySlug map[string]*pubapi.PubProduct
	images map[string]bool
}

func newState(snap pubapi.Snapshot, etag string) *catalogState {
	st := &catalogState{snap: snap, etag: etag, bySlug: map[string]*pubapi.PubProduct{}, images: map[string]bool{}}
	for i := range snap.Products {
		p := &st.snap.Products[i]
		st.bySlug[p.Slug] = p
		for _, im := range p.Images {
			st.images[im.SHA256] = true
		}
	}
	return st
}

// app holds the current snapshot and serves it.
type app struct {
	cfg appConfig

	mu       sync.RWMutex
	state    *catalogState
	lastSync time.Time // last time the ERP confirmed the snapshot (200 or 304)

	images *imageCache
}

// cachedSnapshot is what is saved on disk.
type cachedSnapshot struct {
	ETag     string          `json:"etag"`
	SyncedAt time.Time       `json:"synced_at"`
	Snapshot pubapi.Snapshot `json:"snapshot"`
}

func newApp(cfg appConfig) (*app, error) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 30 * time.Second}
	}
	if err := os.MkdirAll(cfg.CacheDir, 0o750); err != nil {
		return nil, fmt.Errorf("cache dir: %w", err)
	}
	a := &app{cfg: cfg}
	a.images = &imageCache{dir: filepath.Join(cfg.CacheDir, "images"), fetch: a.fetchFile}
	if err := a.loadDisk(); err != nil {
		slog.Warn("cached snapshot ignored", "err", err)
	}
	return a, nil
}

func (a *app) current() (*catalogState, time.Time) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.state, a.lastSync
}

func (a *app) loadDisk() error {
	b, err := os.ReadFile(filepath.Join(a.cfg.CacheDir, snapshotFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var c cachedSnapshot
	if err := json.Unmarshal(b, &c); err != nil {
		return err
	}
	if c.ETag == "" {
		return errors.New("cached snapshot has no etag")
	}
	a.mu.Lock()
	a.state, a.lastSync = newState(c.Snapshot, c.ETag), c.SyncedAt
	a.mu.Unlock()
	return nil
}

func (a *app) saveDisk(st *catalogState, at time.Time) error {
	b, err := json.Marshal(cachedSnapshot{ETag: st.etag, SyncedAt: at, Snapshot: st.snap})
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(a.cfg.CacheDir, snapshotFile), b)
}

// writeAtomic writes through a temporary file in the same directory.
func writeAtomic(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (a *app) upstreamRequest(ctx context.Context, path string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.cfg.Upstream+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+a.cfg.Token)
	req.Header.Set("User-Agent", "veta-public/"+version)
	return req, nil
}

// syncOnce asks the ERP for the snapshot with If-None-Match. On any failure
// the last good snapshot stays in place.
func (a *app) syncOnce(ctx context.Context) error {
	cur, _ := a.current()
	req, err := a.upstreamRequest(ctx, "/api/internal/v1/catalog")
	if err != nil {
		return err
	}
	if cur != nil {
		req.Header.Set("If-None-Match", cur.etag)
	}
	resp, err := a.cfg.Client.Do(req)
	if err != nil {
		return fmt.Errorf("sync: %w", err)
	}
	defer resp.Body.Close()
	now := a.cfg.Now()
	switch resp.StatusCode {
	case http.StatusNotModified:
		if cur == nil {
			return errors.New("sync: 304 without a snapshot")
		}
		a.mu.Lock()
		a.lastSync = now
		a.mu.Unlock()
		return nil
	case http.StatusOK:
	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		return fmt.Errorf("sync: upstream answered %d", resp.StatusCode)
	}
	etag := resp.Header.Get("ETag")
	if !strings.HasPrefix(etag, `"`) {
		return errors.New("sync: upstream sent no ETag")
	}
	var snap pubapi.Snapshot
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxSnapshotBytes))
	if err := dec.Decode(&snap); err != nil {
		return fmt.Errorf("sync: decode: %w", err)
	}
	if err := check(snap); err != nil {
		return fmt.Errorf("sync: %w", err)
	}
	st := newState(snap, etag)
	a.mu.Lock()
	a.state, a.lastSync = st, now
	a.mu.Unlock()
	if err := a.saveDisk(st, now); err != nil {
		slog.Warn("snapshot not saved to disk", "err", err)
	}
	slog.Info("snapshot updated", "etag", etag, "products", len(snap.Products))
	return nil
}

// check rejects a snapshot veta-public could not serve safely.
func check(s pubapi.Snapshot) error {
	seen := map[string]bool{}
	for _, p := range s.Products {
		if !slugRe.MatchString(p.Slug) || seen[p.Slug] {
			return fmt.Errorf("invalid or repeated slug %q", p.Slug)
		}
		seen[p.Slug] = true
		for _, im := range p.Images {
			if !shaRe.MatchString(im.SHA256) {
				return fmt.Errorf("invalid image hash in %s", p.Slug)
			}
		}
	}
	return nil
}

// syncLoop syncs now and then every interval until ctx ends.
func (a *app) syncLoop(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := a.syncOnce(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("catalog sync failed; serving the last snapshot", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
