package main

import "testing"

func TestLoadConfig(t *testing.T) {
	env := map[string]string{
		"VETA_PUBLIC_UPSTREAM":        "https://veta.supellex.lan/",
		"VETA_PUBLIC_TOKEN":           "vt_abc",
		"VETA_PUBLIC_ALLOWED_ORIGINS": "https://supellexhome.com, https://www.supellexhome.com/",
		"VETA_PUBLIC_TRUSTED_PROXIES": "172.30.0.0/16",
	}
	get := func(k string) string { return env[k] }
	cfg, err := loadConfig(get)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Upstream != "https://veta.supellex.lan" || cfg.Listen != ":8090" || cfg.RatePerMin != 120 ||
		len(cfg.AllowedOrigins) != 2 || cfg.AllowedOrigins[1] != "https://www.supellexhome.com" || len(cfg.TrustedProxies) != 1 {
		t.Fatalf("cfg = %+v", cfg)
	}
	for k, v := range map[string]string{
		"VETA_PUBLIC_UPSTREAM":        "http://veta.supellex.lan",
		"VETA_PUBLIC_TOKEN":           "secret",
		"VETA_PUBLIC_RATE_PER_MIN":    "0",
		"VETA_PUBLIC_ALLOWED_ORIGINS": "*",
		"VETA_PUBLIC_TRUSTED_PROXIES": "nope",
		"VETA_PUBLIC_CA_FILE":         "/nonexistent.pem",
	} {
		old := env[k]
		env[k] = v
		if _, err := loadConfig(get); err == nil {
			t.Errorf("%s=%q accepted", k, v)
		}
		env[k] = old
	}
}
