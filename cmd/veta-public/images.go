package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// maxImageBytes matches the ERP's upload limit.
const maxImageBytes = 10 << 20

var (
	errImageNotFound = errors.New("image not found upstream")
	errIntegrity     = errors.New("image bytes do not match their hash")
)

// imageCache keeps on disk, by hash, the images veta-public has served.
// Bytes are content-addressed, so a cached file never changes; whether it
// may be served is decided by the current snapshot, not by the cache.
type imageCache struct {
	dir   string
	fetch func(ctx context.Context, sha string) ([]byte, error)

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func (c *imageCache) path(sha string) string { return filepath.Join(c.dir, sha[:2], sha) }

// lock serializes downloads of one hash, so a burst of first requests makes
// a single upstream call.
func (c *imageCache) lock(sha string) func() {
	c.mu.Lock()
	if c.locks == nil {
		c.locks = map[string]*sync.Mutex{}
	}
	l, ok := c.locks[sha]
	if !ok {
		l = &sync.Mutex{}
		c.locks[sha] = l
	}
	c.mu.Unlock()
	l.Lock()
	return func() {
		l.Unlock()
		c.mu.Lock()
		delete(c.locks, sha)
		c.mu.Unlock()
	}
}

// open returns the cached file of sha, downloading and verifying it first
// when it is not cached yet.
func (c *imageCache) open(ctx context.Context, sha string) (*os.File, error) {
	if f, err := os.Open(c.path(sha)); err == nil {
		return f, nil
	}
	unlock := c.lock(sha)
	defer unlock()
	if f, err := os.Open(c.path(sha)); err == nil {
		return f, nil
	}
	b, err := c.fetch(ctx, sha)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != sha {
		return nil, errIntegrity
	}
	if err := os.MkdirAll(filepath.Dir(c.path(sha)), 0o750); err != nil {
		return nil, err
	}
	if err := writeAtomic(c.path(sha), b); err != nil {
		return nil, err
	}
	return os.Open(c.path(sha))
}

// fetchFile downloads an image from the ERP's internal files route.
func (a *app) fetchFile(ctx context.Context, sha string) ([]byte, error) {
	req, err := a.upstreamRequest(ctx, "/api/internal/v1/files/"+sha)
	if err != nil {
		return nil, err
	}
	resp, err := a.cfg.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("image %s: %w", sha, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, errImageNotFound
	default:
		return nil, fmt.Errorf("image %s: upstream answered %d", sha, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("image %s: %w", sha, err)
	}
	if len(b) > maxImageBytes {
		return nil, fmt.Errorf("image %s: larger than %d bytes", sha, maxImageBytes)
	}
	return b, nil
}

// imageType sniffs a cached image; only the formats the ERP accepts pass.
func imageType(f *os.File) (string, error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	switch ct := http.DetectContentType(head[:n]); ct {
	case "image/jpeg", "image/png", "image/webp":
		return ct, nil
	default:
		return "", fmt.Errorf("unexpected content type %s", ct)
	}
}
