// Command veta-public serves the published catalog to the website, read
// only. It pulls a snapshot from the ERP's internal route every minute
// (over Tailscale, with a catalog:read service token) and answers /v1 from
// memory, so the internet never reaches the ERP except for the first
// request of each image.
//
// Usage: veta-public [serve|healthcheck]
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const (
	syncEvery     = time.Minute
	shutdownGrace = 10 * time.Second
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "serve":
		return serve()
	case "healthcheck":
		return healthcheck(os.Getenv("VETA_PUBLIC_LISTEN"))
	default:
		fmt.Fprintln(os.Stderr, "usage: veta-public [serve|healthcheck]")
		return 2
	}
}

// loadConfig reads the VETA_PUBLIC_* environment.
func loadConfig(getenv func(string) string) (appConfig, error) {
	cfg := appConfig{
		Upstream:   strings.TrimRight(getenv("VETA_PUBLIC_UPSTREAM"), "/"),
		Token:      getenv("VETA_PUBLIC_TOKEN"),
		CacheDir:   getenv("VETA_PUBLIC_CACHE_DIR"),
		Listen:     getenv("VETA_PUBLIC_LISTEN"),
		RatePerMin: 120,
	}
	if !strings.HasPrefix(cfg.Upstream, "https://") {
		return cfg, errors.New("VETA_PUBLIC_UPSTREAM must be an https:// URL")
	}
	if !strings.HasPrefix(cfg.Token, "vt_") {
		return cfg, errors.New("VETA_PUBLIC_TOKEN must be a catalog:read service token (vt_…)")
	}
	if cfg.CacheDir == "" {
		cfg.CacheDir = "/var/cache/veta-public"
	}
	if cfg.Listen == "" {
		cfg.Listen = ":8090"
	}
	if v := getenv("VETA_PUBLIC_RATE_PER_MIN"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return cfg, errors.New("VETA_PUBLIC_RATE_PER_MIN must be a positive integer")
		}
		cfg.RatePerMin = n
	}
	for _, o := range strings.Split(getenv("VETA_PUBLIC_ALLOWED_ORIGINS"), ",") {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			if !strings.HasPrefix(o, "https://") && !strings.HasPrefix(o, "http://localhost") {
				return cfg, fmt.Errorf("VETA_PUBLIC_ALLOWED_ORIGINS: %q is not an https origin", o)
			}
			cfg.AllowedOrigins = append(cfg.AllowedOrigins, o)
		}
	}
	for _, c := range strings.Split(getenv("VETA_PUBLIC_TRUSTED_PROXIES"), ",") {
		if c = strings.TrimSpace(c); c != "" {
			_, n, err := net.ParseCIDR(c)
			if err != nil {
				return cfg, fmt.Errorf("VETA_PUBLIC_TRUSTED_PROXIES: %w", err)
			}
			cfg.TrustedProxies = append(cfg.TrustedProxies, n)
		}
	}
	client, err := upstreamClient(getenv("VETA_PUBLIC_CA_FILE"))
	if err != nil {
		return cfg, err
	}
	cfg.Client = client
	return cfg, nil
}

// upstreamClient trusts the ERP's internal CA (Caddy's local CA) when
// caFile is set, and the system roots otherwise.
func upstreamClient(caFile string) (*http.Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("VETA_PUBLIC_CA_FILE: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("VETA_PUBLIC_CA_FILE holds no PEM certificate")
		}
		tr.TLSClientConfig.RootCAs = pool
	}
	return &http.Client{Transport: tr, Timeout: 30 * time.Second}, nil
}

func serve() int {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		return 1
	}
	a, err := newApp(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "startup error:", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go a.syncLoop(ctx, syncEvery)

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           a.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", cfg.Listen, "version", version, "upstream", cfg.Upstream)
		errCh <- srv.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "err", err)
			return 1
		}
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			logger.Error("shutdown failed", "err", err)
			return 1
		}
	}
	return 0
}

// healthcheck is the container's HEALTHCHECK (distroless has no curl).
func healthcheck(listen string) int {
	if listen == "" {
		listen = ":8090"
	}
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck: status", resp.StatusCode)
		return 1
	}
	return 0
}
