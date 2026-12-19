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
}

func TestLoad_InvalidValues(t *testing.T) {
	base := map[string]string{"VETA_DATABASE_URL": "postgres://x", "VETA_ENCRYPTION_KEY": key(32)}
	for name, extra := range map[string]map[string]string{
		"bad env":      {"VETA_ENV": "staging"},
		"bad idle":     {"VETA_SESSION_IDLE": "soon"},
		"bad absolute": {"VETA_SESSION_ABSOLUTE": "-1h"},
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
