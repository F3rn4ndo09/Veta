// Package config loads and validates Veta's runtime configuration from
// environment variables.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// Config holds the validated runtime configuration.
type Config struct {
	DatabaseURL            string
	ListenAddr             string
	BaseURL                string
	EncryptionKey          []byte
	SessionIdleTimeout     time.Duration
	SessionAbsoluteTimeout time.Duration
	Env                    string
	TrustedProxies         []*net.IPNet
	// LoginRatePerMin and LoginRateBurst bound, per client IP, the requests
	// to login, the second factor and the password change.
	LoginRatePerMin int
	LoginRateBurst  int
	// FilesDir is where content-addressed uploads (product images) live.
	FilesDir string
}

// Load reads the configuration through getenv (usually os.Getenv).
func Load(getenv func(string) string) (Config, error) {
	var errs []error
	cfg := Config{
		DatabaseURL: getenv("VETA_DATABASE_URL"),
		ListenAddr:  orDefault(getenv("VETA_LISTEN_ADDR"), ":8080"),
		BaseURL:     getenv("VETA_BASE_URL"),
		Env:         orDefault(getenv("VETA_ENV"), "dev"),
		FilesDir:    orDefault(getenv("VETA_FILES_DIR"), "/var/lib/veta/files"),
	}
	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("VETA_DATABASE_URL is required"))
	}
	if cfg.Env != "dev" && cfg.Env != "prod" {
		errs = append(errs, fmt.Errorf("VETA_ENV must be dev or prod, got %q", cfg.Env))
	}

	if raw := getenv("VETA_ENCRYPTION_KEY"); raw == "" {
		errs = append(errs, errors.New("VETA_ENCRYPTION_KEY is required"))
	} else if key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw)); err != nil || len(key) != 32 {
		errs = append(errs, errors.New("VETA_ENCRYPTION_KEY must decode to 32 bytes"))
	} else {
		cfg.EncryptionKey = key
	}

	var err error
	if cfg.TrustedProxies, err = cidrs(getenv("VETA_TRUSTED_PROXIES")); err != nil {
		errs = append(errs, fmt.Errorf("VETA_TRUSTED_PROXIES: %w", err))
	}
	if cfg.SessionIdleTimeout, err = duration(getenv, "VETA_SESSION_IDLE", 30*time.Minute); err != nil {
		errs = append(errs, err)
	}
	if cfg.SessionAbsoluteTimeout, err = duration(getenv, "VETA_SESSION_ABSOLUTE", 12*time.Hour); err != nil {
		errs = append(errs, err)
	}

	if cfg.LoginRatePerMin, err = positiveInt(getenv, "VETA_LOGIN_RATE_PER_MIN", 10); err != nil {
		errs = append(errs, err)
	}
	if cfg.LoginRateBurst, err = positiveInt(getenv, "VETA_LOGIN_RATE_BURST", 10); err != nil {
		errs = append(errs, err)
	}

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return cfg, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func duration(getenv func(string) string, name string, def time.Duration) (time.Duration, error) {
	raw := getenv(name)
	if raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration, got %q", name, raw)
	}
	return d, nil
}

func positiveInt(getenv func(string) string, name string, def int) (int, error) {
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer, got %q", name, raw)
	}
	return n, nil
}

// cidrs parses a comma-separated CIDR list; empty input yields no entries.
func cidrs(raw string) ([]*net.IPNet, error) {
	var out []*net.IPNet
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		_, n, err := net.ParseCIDR(part)
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q", part)
		}
		out = append(out, n)
	}
	return out, nil
}
