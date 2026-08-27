package config

import (
	"os"
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	for _, k := range []string{"PORT", "DATABASE_URL", "STORAGE_DIR", "MAX_UPLOAD_MB", "RETENTION_INTERVAL"} {
		os.Unsetenv(k)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != 8080 {
		t.Errorf("default port = %d, want 8080", cfg.Port)
	}
	if cfg.MaxUploadMB != 64 {
		t.Errorf("default max upload = %d, want 64", cfg.MaxUploadMB)
	}
	if cfg.RetentionInterval != 24*time.Hour {
		t.Errorf("default retention = %v, want 24h", cfg.RetentionInterval)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("default config should be valid: %v", err)
	}
}

func TestLoadOverrides(t *testing.T) {
	os.Setenv("PORT", "9090")
	os.Setenv("MAX_UPLOAD_MB", "128")
	os.Setenv("RETENTION_INTERVAL", "1h")
	defer func() {
		os.Unsetenv("PORT")
		os.Unsetenv("MAX_UPLOAD_MB")
		os.Unsetenv("RETENTION_INTERVAL")
	}()
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != 9090 {
		t.Errorf("port = %d, want 9090", cfg.Port)
	}
	if cfg.MaxUploadMB != 128 {
		t.Errorf("max upload = %d, want 128", cfg.MaxUploadMB)
	}
	if cfg.RetentionInterval != time.Hour {
		t.Errorf("retention = %v, want 1h", cfg.RetentionInterval)
	}
}

func TestLoadInvalidPort(t *testing.T) {
	os.Setenv("PORT", "not-a-number")
	defer os.Unsetenv("PORT")
	if _, err := Load(); err == nil {
		t.Errorf("expected error for invalid PORT")
	}
}

func TestValidateRejectsEmptyDB(t *testing.T) {
	cfg := Config{Port: 8080, StorageDir: "./data", MaxUploadMB: 64}
	if err := cfg.Validate(); err == nil {
		t.Errorf("expected error for empty DBURL")
	}
}
