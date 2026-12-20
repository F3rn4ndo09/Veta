package config

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func key(n int) string { return base64.StdEncoding.EncodeToString(make([]byte, n)) }

func TestLoad_RequiresDatabaseURLAndKey(t *testing.T) {
	_, err := Load(env(nil))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, name := range []string{"VETA_DATABASE_URL", "VETA_ENCRYPTION_KEY"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not mention %s", err, name)
		}
	}
}

func TestLoad_RejectsShortKey(t *testing.T) {
	_, err := Load(env(map[string]string{"VETA_DATABASE_URL": "postgres://x", "VETA_ENCRYPTION_KEY": key(16)}))
	if err == nil || !strings.Contains(err.Error(), "VETA_ENCRYPTION_KEY must decode to 32 bytes") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoad_Defaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{"VETA_DATABASE_URL": "postgres://x", "VETA_ENCRYPTION_KEY": key(32)}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != ":8080" {
		t.Errorf("ListenAddr = %q", cfg.ListenAddr)
	}
	if cfg.SessionIdleTimeout != 30*time.Minute || cfg.SessionAbsoluteTimeout != 12*time.Hour {
		t.Errorf("timeouts = %v %v", cfg.SessionIdleTimeout, cfg.SessionAbsoluteTimeout)
	}
	if len(cfg.EncryptionKey) != 32 {
		t.Errorf("key len = %d", len(cfg.EncryptionKey))
	}
	if cfg.Env != "dev" {
		t.Errorf("Env = %q", cfg.Env)
	}
	if cfg.LoginRatePerMin != 10 || cfg.LoginRateBurst != 10 {
		t.Errorf("login rate = %d/min burst %d", cfg.LoginRatePerMin, cfg.LoginRateBurst)
	}
	if cfg.FilesDir != "/var/lib/veta/files" {
		t.Errorf("FilesDir = %q", cfg.FilesDir)
	}
}

func TestLoad_FilesDir(t *testing.T) {
	cfg, err := Load(env(map[string]string{"VETA_DATABASE_URL": "postgres://x", "VETA_ENCRYPTION_KEY": key(32), "VETA_FILES_DIR": "/data/files"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.FilesDir != "/data/files" {
		t.Errorf("FilesDir = %q", cfg.FilesDir)
	}
}

func TestLoad_LoginRate(t *testing.T) {
	cfg, err := Load(env(map[string]string{"VETA_DATABASE_URL": "postgres://x", "VETA_ENCRYPTION_KEY": key(32),
		"VETA_LOGIN_RATE_PER_MIN": "20", "VETA_LOGIN_RATE_BURST": "5"}))
	if err != nil || cfg.LoginRatePerMin != 20 || cfg.LoginRateBurst != 5 {
		t.Fatalf("%+v %v", cfg, err)
	}
}

func TestLoad_InvalidValues(t *testing.T) {
	base := map[string]string{"VETA_DATABASE_URL": "postgres://x", "VETA_ENCRYPTION_KEY": key(32)}
	for name, extra := range map[string]map[string]string{
		"bad env":      {"VETA_ENV": "staging"},
		"bad idle":     {"VETA_SESSION_IDLE": "soon"},
		"bad absolute": {"VETA_SESSION_ABSOLUTE": "-1h"},
		"bad rate":     {"VETA_LOGIN_RATE_PER_MIN": "0"},
		"bad burst":    {"VETA_LOGIN_RATE_BURST": "diez"},
	} {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		if _, err := Load(env(m)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestLoad_TrustedProxies(t *testing.T) {
	base := map[string]string{"VETA_DATABASE_URL": "postgres://x", "VETA_ENCRYPTION_KEY": key(32)}
	with := func(v string) map[string]string {
		m := map[string]string{"VETA_TRUSTED_PROXIES": v}
		for k, x := range base {
			m[k] = x
		}
		return m
	}
	cfg, err := Load(env(with("10.0.0.0/8, 192.168.1.0/24")))
	if err != nil || len(cfg.TrustedProxies) != 2 || cfg.TrustedProxies[0].String() != "10.0.0.0/8" {
		t.Fatalf("got %v, %v", cfg.TrustedProxies, err)
	}
	if cfg, err = Load(env(with(""))); err != nil || len(cfg.TrustedProxies) != 0 {
		t.Fatalf("empty: %v, %v", cfg.TrustedProxies, err)
	}
	_, err = Load(env(with("10.0.0.0/8,nope")))
	if err == nil || !strings.Contains(err.Error(), "VETA_TRUSTED_PROXIES") {
		t.Fatalf("err = %v", err)
	}
}
