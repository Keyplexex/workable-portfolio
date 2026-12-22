package config

import "testing"

func TestConfigDefaults(t *testing.T) {
	cfg, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GRPC.Port == "" || cfg.Telegram.BaseURL == "" || cfg.PG.Host == "" {
		t.Fatalf("expected defaults to be populated: %+v", cfg)
	}
}

func TestConfigEnvOverride(t *testing.T) {
	t.Setenv("GRPC_PORT", "60000")
	t.Setenv("POSTGRES_HOST", "db.example")
	cfg, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GRPC.Port != "60000" || cfg.PG.Host != "db.example" {
		t.Fatalf("env override failed: %+v", cfg)
	}
}
